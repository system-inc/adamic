package plan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
	"github.com/system-inc/adamic/go/tests/helpers/lean_census"
)

// launchersMessage is what the launchers check's Failure says.
const launchersMessage = "a declared launcher launches what the census can't read, or names what its declaration " +
	"or the base's allow-launch lines don't: name a literal its runs list, or land the allow-launch line first"

// toolchainImport is go/compiler/toolchain, whose launchers are launch roads, read where they're called as os/exec's
// are.
const toolchainImport = lean_census.ModulePath + "/go/compiler/toolchain"

// launchArguments are the functions that launch, by the import path they're called through, each with the argument,
// counting from 1, that names the executable.
var launchArguments = map[string]map[string]int{
	"os/exec":               {"Command": 1, "CommandContext": 2},
	toolchainImport:         {"Command": 1, "CommandIn": 2, "CommandContextIn": 3},
	"os":                    {"StartProcess": 1},
	"syscall":               {"Exec": 1, "ForkExec": 1, "StartProcess": 1},
	"golang.org/x/sys/unix": {"Exec": 1},
}

// launchFixed are the functions that launch one executable whatever they're handed, by their import path.
var launchFixed = map[string]map[string]string{
	toolchainImport: {"GitCommand": "git", "GitCommandIn": "git", "GitReadIn": "git"},
}

// rawSystemCalls are the calls whose launch, if any, can't be read from their arguments, by their import path.
var rawSystemCalls = map[string][]string{
	"syscall": {"Syscall", "Syscall6", "Syscall9", "RawSyscall", "RawSyscall6"},
	"golang.org/x/sys/unix": {
		"Syscall", "Syscall6", "RawSyscall", "RawSyscall6", "RawSyscallNoError", "ForkExec",
	},
}

// isLaunchRoad says importPath holds a launch road or a raw system call.
func isLaunchRoad(importPath string) bool {
	_, launches := launchArguments[importPath]
	_, fixed := launchFixed[importPath]
	_, raw := rawSystemCalls[importPath]
	return launches || fixed || raw
}

// isLaunchMember says member of importPath launches or makes a raw system call.
func isLaunchMember(importPath string, member string) bool {
	_, launches := launchArguments[importPath][member]
	_, fixed := launchFixed[importPath][member]
	return launches || fixed || slices.Contains(rawSystemCalls[importPath], member)
}

// launchAllowLine is an allow-launch line of executors.txt, and launchAllowFields its words after "allow-launch:", as
// run.py's launchAllowLine and launchAllowFields read them: a launcher, a package and one exported function of it, no
// glob among them, then a colon and the why, which names the trace job of that function's run.
var (
	launchAllowLine   = regexp.MustCompile(`^\s*#\s*allow-launch:(.*)`)
	launchAllowFields = regexp.MustCompile(`^([\w./-]+)\s+([\w./-]+)\.([A-Z]\w*):\s+(\S.*)$`)
	launchAllowJob    = regexp.MustCompile(`\bJ-[0-9a-z]{7}\b`)
)

// readLaunchAllows is each allow-launch line of an executors.txt's content, the line each function is named on by
// what it allows, and each line that can't stand, with why: one that isn't a launcher, a package and an exported
// function with a why naming a trace job, or one naming a function its launcher and package were named with before.
func readLaunchAllows(content []byte) (map[launchAllowed]map[string]uint64, []numberedLine) {
	allows := map[launchAllowed]map[string]uint64{}
	var problems []numberedLine
	number := uint64(0)
	for line := range strings.Lines(string(content)) {
		number++
		written := launchAllowLine.FindStringSubmatch(line)
		if written == nil {
			continue
		}
		fields := launchAllowFields.FindStringSubmatch(strings.TrimSpace(written[1]))
		if fields == nil || !launchAllowJob.MatchString(fields[4]) {
			problems = append(problems, numberedLine{
				number: number,
				text: "isn't `# allow-launch: <launcher> <package>.<Function>: <why, naming the trace job of that " +
					"call's run>`, one launcher, package and function, no glob",
			})
			continue
		}
		allowed := launchAllowed{launcher: fields[1], imported: fields[2]}
		if allows[allowed] == nil {
			allows[allowed] = map[string]uint64{}
		}
		if earlier, named := allows[allowed][fields[3]]; named {
			problems = append(problems, numberedLine{
				number: number,
				text: fmt.Sprintf(
					"names %s.%s for %s again, after line %d", fields[2], fields[3], fields[1], earlier,
				),
			})
			continue
		}
		allows[allowed][fields[3]] = number
	}
	return allows, problems
}

// checkLaunchers reads every Go file of each launcher the candidate declares (compiler_census.DeclarationsPath), a
// package that launches processes and asserts none is the compiler, so the compiler map keys it on nothing of the
// compiler's, and holds each launch to what it can read, as run.py's compiler census does (launcherRefusal): the
// census is a cheap early refusal, and the proof is the exec check over every traced run. A launcher file is red
// where it references the compiler, uses cgo, imports a package that launches unnamed or with a dot, launches an
// executable that isn't a constant string its declaration's runs list, names a launch road without calling it,
// builds an exec.Cmd by hand, writes a Path field, makes a raw system call, or imports a house package that launches,
// read through the house packages it imports, naming a function, a variable or a type with methods of it that no
// allow-launch line of the base's executors.txt names for that launcher. A declaration is red where it can't stand
// (readLaunchDeclaration), and an allow-launch line of the base's that no file of its launcher uses is red where the
// candidate still holds it.
//
// Each is the change's only where the change touched it: a launcher file the change adds or changes, a launcher whose
// declaration the change writes, and for an allow-launch line, a launcher the change touched any path of. Otherwise
// it is a note, the base's, so one launcher's standing reading reds no other change. The allow-launch lines are read
// at the base, since an allow is policy a change can't write for itself; a base line that can't stand is the check
// not running. The candidate's own lines must stand too, a red each, since they are the next change's base.
func checkLaunchers(judged judged) (outcome, error) {
	candidateTree, candidateTreeError := treeAt(judged.git, judged.candidate)
	if candidateTreeError != nil {
		return outcome{}, candidateTreeError
	}
	baseTree, baseTreeError := treeAt(judged.git, judged.base)
	if baseTreeError != nil {
		return outcome{}, baseTreeError
	}
	baseExecutors, baseExecutorsError := executorsIn(judged.git, baseTree)
	if baseExecutorsError != nil {
		return outcome{}, baseExecutorsError
	}
	allows, baseProblems := readLaunchAllows(baseExecutors)
	if len(baseProblems) > 0 {
		return outcome{}, fmt.Errorf("the base's %s, line %d: an allow-launch line %s", reads_lines.ExecutorsPath,
			baseProblems[0].number, baseProblems[0].text)
	}
	candidateExecutors, candidateExecutorsError := executorsIn(judged.git, candidateTree)
	if candidateExecutorsError != nil {
		return outcome{}, candidateExecutorsError
	}
	candidateAllows, candidateProblems := readLaunchAllows(candidateExecutors)
	found := outcome{message: launchersMessage}
	for _, problem := range candidateProblems {
		found.reds = append(found.reds, report.Finding{
			File:    new(reads_lines.ExecutorsPath),
			Line:    new(problem.number),
			Rule:    "LaunchAllowUnreadable",
			Message: "an allow-launch line " + problem.text + "; the next change's base reads it, and would be refused",
		})
	}
	candidateDeclarations, candidateDeclarationsError := launchBlobAt(judged.git, candidateTree,
		compiler_census.DeclarationsPath)
	if candidateDeclarationsError != nil {
		return outcome{}, candidateDeclarationsError
	}
	launchers, edges, declarationsError := readLaunchers(candidateDeclarations)
	if declarationsError != nil {
		found.reds = append(found.reds, report.Finding{
			File:    new(compiler_census.DeclarationsPath),
			Rule:    "LauncherDeclarationsUnreadable",
			Message: "its launchers can't be read: " + declarationsError.Error(),
		})
		return found, nil
	}
	baseDeclarations, baseDeclarationsError := launchBlobAt(judged.git, baseTree, compiler_census.DeclarationsPath)
	if baseDeclarationsError != nil {
		return outcome{}, baseDeclarationsError
	}
	// Ignored: the base's launchers are read only to tell which declarations the change writes, and base
	// declarations that can't be read leave every candidate declaration written.
	baseLaunchers, _, _ := readLaunchers(baseDeclarations)
	packages, packagesError := packagesIn(judged.git, candidateTree)
	if packagesError != nil {
		return outcome{}, fmt.Errorf("listing the candidate's packages: %w", packagesError)
	}
	changedFiles := map[string]bool{}
	touched := map[string]bool{}
	for _, changed := range judged.changes {
		changedFiles[changed.CandidatePath] = true
		for _, changedPath := range []string{changed.BasePath, changed.CandidatePath} {
			if changedPath == "" {
				continue
			}
			// A launcher owns the files of its directories, never one it only embeds, so no embedded paths are
			// handed in.
			if owner, owned := packageOwner(packages, nil, changedPath); owned {
				touched[owner] = true
			}
		}
	}
	house := newLaunchHouse(judged.git, candidateTree)
	launcherFiles := map[string][]treeEntry{}
	for _, entries := range house.directories {
		for _, entry := range entries {
			if owner, owned := packageOwner(packages, nil, entry.path); owned && launchers[owner] != nil {
				launcherFiles[owner] = append(launcherFiles[owner], entry)
			}
		}
	}
	references := map[launchAllowed]map[string]bool{}
	for _, launcher := range slices.Sorted(maps.Keys(launchers)) {
		// A launcher an edge declares a compiler consumer is keyed on the compiler, so its launches need no reading.
		if slices.ContainsFunc(edges[launcher], func(dependency string) bool {
			return slices.Contains(compiler_census.Compiler, dependency)
		}) {
			continue
		}
		written := !launchSameJson(launchers[launcher], baseLaunchers[launcher])
		touched[launcher] = touched[launcher] || written
		declaration, problems, readable := readLaunchDeclaration(launchers[launcher])
		for _, problem := range problems {
			finding := report.Finding{
				File:    new(compiler_census.DeclarationsPath),
				Rule:    "LauncherDeclaration",
				Message: "the launcher " + launcher + " " + problem,
			}
			if line, held := launcherLine(string(candidateDeclarations), launcher); held {
				finding.Line = new(line)
			}
			found = found.withLaunchFinding(finding, written)
		}
		if !readable {
			continue
		}
		files := launcherFiles[launcher]
		slices.SortFunc(files, func(first treeEntry, second treeEntry) int {
			return strings.Compare(first.path, second.path)
		})
		sources, readError := house.read(files)
		if readError != nil {
			return outcome{}, readError
		}
		for _, source := range sources {
			findings, named, readFileError := launcherFindings(house, launcher, declaration.Runs, allows, source)
			if readFileError != nil {
				return outcome{}, readFileError
			}
			for _, finding := range findings {
				found = found.withLaunchFinding(finding, written || changedFiles[source.path])
			}
			for allowed, functions := range named {
				if references[allowed] == nil {
					references[allowed] = map[string]bool{}
				}
				maps.Copy(references[allowed], functions)
			}
		}
	}
	return deadLaunchAllows(found, allows, candidateAllows, references, launchers, touched, candidateTree), nil
}

// deadLaunchAllows is earlier with each allow-launch line of the base's that allows nothing: its launcher isn't
// declared, or no file of it names that function of that package. One naming a package the candidate holds no path
// under allows nothing and is passed by, since a package's lines stand under its old and its new name while a rename
// of it is in flight (#fb3707e). A line the candidate no longer holds is passed by too, since dropping it is the fix,
// and one is red only when the change touched its launcher, named on its line of the candidate's executors.txt.
func deadLaunchAllows(
	earlier outcome,
	allows map[launchAllowed]map[string]uint64,
	candidateAllows map[launchAllowed]map[string]uint64,
	references map[launchAllowed]map[string]bool,
	launchers map[string]json.RawMessage,
	touched map[string]bool,
	candidateTree []treeEntry,
) outcome {
	found := earlier
	for _, allowed := range slices.SortedFunc(maps.Keys(allows), func(first launchAllowed, second launchAllowed) int {
		return strings.Compare(first.launcher+" "+first.imported, second.launcher+" "+second.imported)
	}) {
		if !slices.ContainsFunc(candidateTree, func(entry treeEntry) bool {
			return strings.HasPrefix(entry.path, allowed.imported+"/")
		}) {
			continue
		}
		for _, function := range slices.Sorted(maps.Keys(allows[allowed])) {
			line, kept := candidateAllows[allowed][function]
			if references[allowed][function] || !kept {
				continue
			}
			why := "no file of " + allowed.launcher + " names it"
			if launchers[allowed.launcher] == nil {
				why = allowed.launcher + " isn't a declared launcher"
			}
			found = found.withLaunchFinding(report.Finding{
				File: new(reads_lines.ExecutorsPath),
				Line: new(line),
				Rule: "LaunchAllowDead",
				Message: fmt.Sprintf(
					"`allow-launch: %s %s.%s` allows nothing, since %s: delete it",
					allowed.launcher,
					allowed.imported,
					function,
					why,
				),
			}, touched[allowed.launcher])
		}
	}
	return found
}

// readLaunchers is each launcher a declarations file's content declares, as written, and each directory's declared
// edges, none for no content.
func readLaunchers(content []byte) (map[string]json.RawMessage, map[string][]string, error) {
	launchers := map[string]json.RawMessage{}
	edges := map[string][]string{}
	if content == nil {
		return launchers, edges, nil
	}
	var fields map[string]json.RawMessage
	if decodeError := json.Unmarshal(content, &fields); decodeError != nil {
		return nil, nil, decodeError
	}
	if launchersField, held := fields["launchers"]; held {
		if decodeError := json.Unmarshal(launchersField, &launchers); decodeError != nil {
			return nil, nil, fmt.Errorf("launchers: %w", decodeError)
		}
	}
	var edgeFields map[string]map[string]json.RawMessage
	if edgesField, held := fields["edges"]; held {
		if decodeError := json.Unmarshal(edgesField, &edgeFields); decodeError != nil {
			return nil, nil, fmt.Errorf("edges: %w", decodeError)
		}
	}
	for directory, edge := range edgeFields {
		var dependencies []string
		// Ignored: an edge that doesn't read declares no compiler here, so its launcher is read in full, and the
		// compiler map's check refuses the declarations it can't read.
		_ = json.Unmarshal(edge["dependencies"], &dependencies)
		edges[directory] = dependencies
	}
	return launchers, edges, nil
}

// launchSameJson says two JSON values are the same once compacted, and false when either is missing or doesn't compact.
func launchSameJson(first json.RawMessage, second json.RawMessage) bool {
	var firstCompact bytes.Buffer
	var secondCompact bytes.Buffer
	if first == nil || second == nil ||
		json.Compact(&firstCompact, first) != nil || json.Compact(&secondCompact, second) != nil {
		return false
	}
	return bytes.Equal(firstCompact.Bytes(), secondCompact.Bytes())
}

// launcherLine is the line of a declarations file's text that opens launcher's entry under "launchers", counting from
// 1, when the text holds one.
func launcherLine(text string, launcher string) (uint64, bool) {
	sectionLine, holdsSection := lineOf(text, `"launchers":`, 1)
	if !holdsSection {
		return 0, false
	}
	return lineOf(text, strconv.Quote(launcher)+":", sectionLine)
}

// launchBlobAt is the bytes of the file at filePath in a tree's entries, nil when they hold none.
func launchBlobAt(git renames.Git, entries []treeEntry, filePath string) ([]byte, error) {
	index := slices.IndexFunc(entries, func(entry treeEntry) bool { return entry.path == filePath && entry.isBlob() })
	if index < 0 {
		return nil, nil
	}
	contents, readError := gate.ReadBlobs(git, []string{entries[index].object})
	if readError != nil {
		return nil, readError
	}
	return contents[entries[index].object], nil
}
