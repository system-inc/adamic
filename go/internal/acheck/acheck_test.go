package acheck

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/internal/apple_imports"
	"github.com/system-inc/adamic/go/internal/platform"
)

// repository is the module's root, where the gate ran adamic c from, each program named relative to it.
const repository = "../../.."

// knownFile lists the programs outside a package that broke their first line's promise when this test came (#7xsbxbk,
// 53 on Oct 18), one a line as "<path>: <how it broke>", so a listed program that starts breaking another way is named
// rather than sheltered (Node's must on 23a97e701c). It only shrinks (Node's ruling): a listed program that keeps its
// promise again is named and must come off, and none is added. Each is its owner's to settle: its header updated, its
// directory exempted as evidence, or the compiler's regression fixed.
const knownFile = "known.txt"

// evidenceDirectories hold dated evidence of what the compiler did on a given day, not live fixtures, so their programs
// are exempt by directory (@system_adamic's ruling on #7xsbxbk); a live fixture of the same behavior belongs in
// go/tests/oracle/testdata, which stays checked. TestTheEvidenceExemptionIsThoseThreeDirectories keeps it from
// spreading.
var evidenceDirectories = []string{"notes", "go/tests/admission/review"}

// TestProduct_Adamic declares the stage 0 compiler this package's test runs, so its unit is handed it;
// go/compiler/native's TestProduct_WasiCompiler builds it (build_cache.AdamicOwner), and this one finds it.
func TestProduct_Adamic(test *testing.T) {
	test.Parallel()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	build_cache.AdamicBuiltElsewhere(test)
}

// Every .a program outside a Go package keeps the promise its first line makes, through stage 0's front end (adamic c:
// the checker's proven types, then the refusal pass, stopping before C): a clean result or a "can't lower ... yet" stop
// passes, since nothing was refused, and a program whose first line is "// a-check: refused <rule>" or "// a-check:
// type error <code>" must fail exactly that way instead. A program inside a package is that package's to test. This was
// the gate's a-check phase, which checked only the programs a change touched, so a compiler change that broke one it
// didn't touch was never seen; here every program is checked whenever one of them or the compiler moves. The programs
// that broke their promise when it came are known.txt's, which only shrinks; the evidence directories' are exempt. A
// darwin program (darwin, below) stops at load on this box before anything checks it, so it is named and left to the
// gate's a-check phase, which holds it to the darwin leg's record for the same tip and stays red when the record
// carries no adamic c run for it.
func TestEveryProgramOutsideAPackageKeepsItsPromise(test *testing.T) {
	test.Parallel()
	adamic := build_cache.Adamic(test)
	// Every .a program outside a Go package is checked, with the .a and TypeScript files it imports (program region's
	// parser workload among them); which directories hold a package is read from where the .go files are.
	// Reads: *.a
	// Reads: go/tests/oracle/testdata/program_region/parser/*
	// Reads: go/tests/oracle/testdata/program_region/scanner/*
	// Reads paths: *.go
	programs, programsOutsidePackagesError := programsOutsidePackages(repository)
	if programsOutsidePackagesError != nil {
		test.Fatal(programsOutsidePackagesError)
	}
	programs = slices.DeleteFunc(programs, evidence)
	if len(programs) == 0 {
		test.Fatal("no .a program outside a package was found, so nothing was checked")
	}
	broken := map[string]string{}
	var darwinPrograms []string
	var mutex sync.Mutex
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	work := make(chan string)
	var workers sync.WaitGroup
	for range 8 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for program := range work {
				why, isDarwin := checked(test, adamic, program)
				mutex.Lock()
				switch {
				case isDarwin:
					darwinPrograms = append(darwinPrograms, program)
				case why != "":
					broken[program] = stable(why, root)
				}
				mutex.Unlock()
			}
		}()
	}
	for _, program := range programs {
		work <- program
	}
	close(work)
	workers.Wait()
	// A darwin program stopped at load here, before the checker ran, so nothing on this box checked it: the gate's
	// a-check phase holds it to the darwin leg's record for the same tip, which must carry its adamic c run.
	slices.Sort(darwinPrograms)
	for _, program := range darwinPrograms {
		test.Logf(
			"%s is darwin's: its imports reach apple/ and adamic c stopped with the platform missing; the darwin leg's record judges it",
			program,
		)
	}
	known, readKnownError := readKnown(knownFile)
	if readKnownError != nil {
		test.Fatal(readKnownError)
	}
	for _, problem := range compare(programs, broken, known) {
		test.Error(problem)
	}
}

// The evidence exemption is exactly notes and review, and a program is exempt only under one of them, never a
// directory whose name merely starts the same: what @system_adamic ruled, so it can't spread. Mutants that each fail
// it: a third directory exempted; a prefix taken as a directory.
func TestTheEvidenceExemptionIsThoseTwoDirectories(test *testing.T) {
	test.Parallel()
	if want := []string{
		"notes",
		"go/tests/admission/review",
	}; !slices.Equal(evidenceDirectories, want) {
		test.Fatalf("exempt %q, want %q", evidenceDirectories, want)
	}
	for program, exempt := range map[string]bool{
		"notes/devirtualize/constructor_refused.a": true,
		"go/tests/admission/review/oct6/a.a":       true,
		"notes2/a.a":                               false,
		"documentation/other/a.a":                  false,
		"reviewer/a.a":                             false,
		"go/progress/drivers/notes/a.a":            false,
	} {
		if evidence(program) != exempt {
			test.Errorf("%s exempt %v, want %v", program, evidence(program), exempt)
		}
	}
}

// A program is darwin's only when both keys agree: adamic c stopped with platform.MissingExitCode, and its own parsed
// import graph reaches apple/, directly or through a relative import of another file. Mutants that each fail it: the
// import key dropped, so a platform stop in a program that never imports apple/ passes unchecked; the exit key dropped,
// so an apple/ program that fails some other way passes unchecked; the walk cut to the program's own imports, so one
// reaching apple/ through a helper file is judged broken; an import written inside a comment or a string taken as one.
func TestADarwinProgramIsKnownByBothKeys(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for file, content := range map[string]string{
		"examples/apple/app.a":    "import { Window } from 'apple/appkit/window';\nconst window = new Window();\n",
		"examples/apple/helper.a": "export { Window } from 'apple/appkit/window';\n",
		"examples/apple/via.a":    "import { Window } from './helper.a';\nconst window = new Window();\n",
		"examples/plain.a":        "// imports 'apple/appkit/window' only in a comment\nconst text = \"import 'apple/x'\";\n",
	} {
		full := filepath.Join(root, file)
		if createDirectoryError := os.MkdirAll(filepath.Dir(full), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(full, []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for _, judged := range []struct {
		name, program string
		code          int
		darwin        bool
	}{
		{"an apple/ import and the platform stop", "examples/apple/app.a", platform.MissingExitCode, true},
		{"apple/ reached through a relative import", "examples/apple/via.a", platform.MissingExitCode, true},
		{"the platform stop without an apple/ import", "examples/plain.a", platform.MissingExitCode, false},
		{"an apple/ import and another failure", "examples/apple/app.a", 1, false},
		{"an apple/ import and a clean check", "examples/apple/app.a", 0, false},
	} {
		got, darwinError := darwin(root, judged.program, judged.code)
		if darwinError != nil {
			test.Fatalf("%s: %v", judged.name, darwinError)
		}
		if got != judged.darwin {
			test.Errorf("%s: darwin %v, want %v", judged.name, got, judged.darwin)
		}
	}
}

// evidence says whether a program sits under one of evidenceDirectories.
func evidence(program string) bool {
	return slices.ContainsFunc(
		evidenceDirectories,
		func(directory string) bool { return strings.HasPrefix(program, directory+"/") },
	)
}

// The test finds the programs it must and judges them as the gate did: a planted repository's programs outside a
// package are found, a Go file under testdata making no package, and those in a package, its testdata, a submodule or
// node_modules are not; each outcome is held to its first line; and known.txt only shrinks, naming a broken program it
// doesn't list, a listed one that breaks another way than listed, a listed one that keeps its promise again, and a
// listed one that's gone; and how a program broke is the same on every box, its absolute path taken off. Mutants that
// each fail it: a Go file under testdata taken as a package; a program in a package's subdirectory taken as outside it;
// a submodule or node_modules walked; a "can't lower" stop judged a failure; a refusal or a type error judged by its
// kind alone, without its rule or code; a listed program compared by its path alone; a listed program that keeps its
// promise passing; a gone listed path passing; the absolute path kept in how a program broke.
func TestTheCheckFindsAndJudgesAsTheGateDid(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	plant := func(path, content string) {
		full := filepath.Join(root, path)
		if createDirectoryError := os.MkdirAll(filepath.Dir(full), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(full, []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	plant("go.mod", "module example.com/a\n")
	plant("go/progress/drivers/a.a", "let a = 1;\n")
	plant("notes/deep/b.a", "// a-check: refused capture\n")
	plant("pkg/p.go", "package p\n")
	plant("pkg/testdata/owned.a", "owned\n")
	plant("pkg/sub/owned.a", "owned\n")
	plant("tests/only/only_test.go", "package only\n")
	plant("tests/only/owned.a", "owned\n")
	plant("cohere/.git", "gitdir: elsewhere\n")
	plant("cohere/x.a", "a submodule's\n")
	plant("stage3/node_modules/y.a", "an install's\n")
	plant("notes/testdata/fixture.go", "package fixture\n")
	plant("notes/testdata/c.a", "no package holds it\n")
	programs, programsOutsidePackagesError := programsOutsidePackages(root)
	if programsOutsidePackagesError != nil {
		test.Fatal(programsOutsidePackagesError)
	}
	if want := []string{
		"go/progress/drivers/a.a",
		"notes/deep/b.a",
		"notes/testdata/c.a",
	}; !slices.Equal(programs, want) {
		test.Fatalf("found %q, want %q", programs, want)
	}
	for _, judged := range []struct {
		name, expect, stderr string
		code                 int
		broken               bool
	}{
		{"a clean check", "", "", 0, false},
		{"a stop before C", "", "adamic: x.a:1:1: stage 0 can't lower node:process.Process.nextTick yet", 1, false},
		{"a refusal unpromised", "", "adamic: x.a:1:1: Adamic 0.1 refuses 'callback', a variable", 1, true},
		{
			"the refusal promised",
			"refused 'callback'",
			"adamic: x.a:1:1: Adamic 0.1 refuses 'callback', a variable",
			1,
			false,
		},
		{
			"another refusal than promised",
			"refused 'other'",
			"adamic: x.a:1:1: Adamic 0.1 refuses 'callback', a variable",
			1,
			true,
		},
		{"the type error promised", "type error TS2591", "x.a(1,1): error TS2591: Cannot find name", 1, false},
		{"a type error promised and a clean check", "type error TS2591", "", 0, true},
		{"another type error than promised", "type error TS2591", "x.a(1,1): error TS2304: Cannot find name", 1, true},
		{"a failure", "", "adamic: panic", 2, true},
	} {
		if why := judge(judged.expect, judged.code, judged.stderr); (why != "") != judged.broken {
			test.Errorf("%s: %q, want broken %v", judged.name, why, judged.broken)
		}
	}
	if why := stable(
		"refused (adamic: "+root+"/stage3/a.a:1:28: Adamic 0.1 refuses 'callback')",
		root,
	); why != "refused (adamic: stage3/a.a:1:28: Adamic 0.1 refuses 'callback')" {
		test.Errorf("stable: %q, want the repository's path off it", why)
	}
	programs = []string{"a.a", "b.a", "c.a", "d.a"}
	problems := compare(programs, map[string]string{"a.a": "refused", "b.a": "refused", "d.a": "type error"},
		map[string]string{"b.a": "refused", "c.a": "refused", "d.a": "refused", "gone.a": "refused"})
	want := []string{
		"a.a breaks its first line's promise: refused",
		"c.a keeps its promise now: take it off go/internal/acheck/known.txt",
		"d.a breaks differently now: refused -> type error",
		"gone.a is on go/internal/acheck/known.txt and isn't a program outside a package: take it off",
	}
	if !slices.Equal(problems, want) {
		test.Fatalf("named:\n%s\nwant:\n%s", strings.Join(problems, "\n"), strings.Join(want, "\n"))
	}
}

// programsOutsidePackages is every .a program under root that no Go package holds, sorted, relative to root: none in a
// package's directory or under it (its testdata, its subdirectories), as the gate's ownership has it, nor in a
// submodule (a directory holding its own .git) or node_modules, which aren't the module's.
func programsOutsidePackages(root string) ([]string, error) {
	packages, programs := map[string]bool{}, []string{}
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		if entry.IsDir() {
			switch {
			case entry.Name() == ".git" || entry.Name() == "node_modules":
				return filepath.SkipDir
			case relative != ".":
				if _, statError := os.Lstat(filepath.Join(path, ".git")); statError == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		switch filepath.Ext(entry.Name()) {
		case ".go":
			if !slices.Contains(strings.Split(filepath.ToSlash(relative), "/"), "testdata") {
				packages[filepath.ToSlash(filepath.Dir(relative))] = true
			}
		case ".a":
			programs = append(programs, filepath.ToSlash(relative))
		}
		return nil
	})
	if walkError != nil {
		return nil, walkError
	}
	outside := []string{}
	for _, program := range programs {
		owned := false
		for directory := filepath.ToSlash(
			filepath.Dir(program),
		); ; directory = filepath.ToSlash(filepath.Dir(directory)) {
			if packages[directory] {
				owned = true
				break
			}
			if directory == "." {
				break
			}
		}
		if !owned {
			outside = append(outside, program)
		}
	}
	slices.Sort(outside)
	return outside, nil
}

// checked runs adamic c on program from the repository's root, as the gate did, and says how it broke its first
// line's promise, "" when it kept it, or that it is darwin's, which this box can't check.
func checked(test *testing.T, adamic, program string) (string, bool) {
	test.Helper()
	content, readError := os.ReadFile(filepath.Join(repository, program))
	if readError != nil {
		return readError.Error(), false
	}
	header, _, _ := strings.Cut(string(content), "\n")
	expect := ""
	if rest, promised := strings.CutPrefix(strings.TrimSpace(header), "// a-check:"); promised {
		expect = strings.TrimSpace(rest)
	}
	command := exec.Command(adamic, "c", program)
	command.Dir = repository
	var stderr bytes.Buffer
	command.Stderr = &stderr
	code := 0
	if runError := command.Run(); runError != nil {
		var exit *exec.ExitError
		if !errors.As(runError, &exit) {
			return "running adamic c: " + runError.Error(), false
		}
		code = exit.ExitCode()
	}
	isDarwin, darwinError := darwin(repository, program, code)
	if darwinError != nil {
		return "reading its imports: " + darwinError.Error(), false
	}
	if isDarwin {
		return "", true
	}
	return judge(expect, code, stderr.String()), false
}

// darwin says whether program is darwin's, by the two keys the admission delta's darwin class reads (Language's rules
// 5 and 6 on #an8zcp1, and Adamic's ruling on #w16eq99): adamic c stopped with platform.MissingExitCode, and the
// program's own import graph, parsed from the tree under root, reaches an apple/ module. Neither key alone is enough,
// and a diagnostic's words are never one.
func darwin(root, program string, code int) (bool, error) {
	if code != platform.MissingExitCode {
		return false, nil
	}
	graph := apple_imports.New(func(file string) bool {
		info, statError := os.Stat(filepath.Join(root, filepath.FromSlash(file)))
		return statError == nil && info.Mode().IsRegular()
	}, func(file string) (string, error) {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		return string(content), readError
	})
	return graph.Reaches(program)
}

func judge(expect string, code int, stderr string) string {
	outcome := "failed"
	switch {
	case code == 0 || strings.Contains(stderr, "can't lower") && strings.Contains(stderr, " yet"):
		outcome = "checked"
	case strings.Contains(stderr, "Adamic 0.1 refuses"):
		outcome = "refused"
	case strings.Contains(stderr, " error TS"):
		outcome = "type error"
	}
	kept := false
	switch {
	case strings.HasPrefix(expect, "refused"):
		kept = outcome == "refused" &&
			strings.Contains(stderr, strings.TrimSpace(strings.TrimPrefix(expect, "refused")))
	case strings.HasPrefix(expect, "type error"):
		code := strings.TrimSpace(strings.TrimPrefix(expect, "type error"))
		kept = outcome == "type error" && (code == "" || strings.Contains(stderr, "error "+code))
	default:
		kept = outcome == "checked"
	}
	if kept {
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n")
	why := outcome
	if expect != "" {
		why += ", and its first line promises " + expect
	}
	if first != "" {
		why += " (" + first + ")"
	}
	return why
}

// stable is how a program broke as known.txt holds it: the same on every box, the repository's absolute path, which
// adamic names in its first line, taken off.
func stable(why, root string) string {
	trimmed := why
	for _, prefix := range []string{root + string(filepath.Separator), resolved(root) + string(filepath.Separator)} {
		trimmed = strings.ReplaceAll(trimmed, prefix, "")
	}
	return trimmed
}

// resolved is a path with every link on it followed, or the path itself when it can't be.
func resolved(path string) string {
	if real, resolveSymlinksError := filepath.EvalSymlinks(path); resolveSymlinksError == nil {
		return real
	}
	return path
}

// readKnown reads known.txt, "<path>: <how it broke>" a line; blank lines and # comments are skipped.
func readKnown(path string) (map[string]string, error) {
	file, openError := os.Open(path)
	if openError != nil {
		return nil, openError
	}
	// Ignored: the file is only read, and the scanner's error says whether the read was whole, so a failed close
	// changes nothing this returns.
	defer file.Close()
	known := map[string]string{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		program, why, found := strings.Cut(line, ": ")
		if !found || why == "" {
			return nil, fmt.Errorf("%s: %q isn't \"<path>: <how it broke>\"", path, line)
		}
		known[program] = why
	}
	return known, scanner.Err()
}

// compare names, sorted, each program that broke its promise and isn't on known.txt, each listed program that broke
// another way than listed, each listed program that kept it, and each listed path that isn't a program outside a
// package any more.
func compare(programs []string, broken, known map[string]string) []string {
	problems := []string{}
	for _, program := range programs {
		why, breaks := broken[program]
		listed, isListed := known[program]
		switch {
		case breaks && !isListed:
			problems = append(problems, program+" breaks its first line's promise: "+why)
		case breaks && why != listed:
			problems = append(problems, program+" breaks differently now: "+listed+" -> "+why)
		case !breaks && isListed:
			problems = append(problems, program+" keeps its promise now: take it off go/internal/acheck/"+knownFile)
		}
	}
	for path := range known {
		if !slices.Contains(programs, path) {
			problems = append(
				problems,
				path+" is on go/internal/acheck/"+knownFile+" and isn't a program outside a package: take it off",
			)
		}
	}
	slices.Sort(problems)
	return problems
}
