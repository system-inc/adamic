// Package gitignore holds the test of stage 1's first slice: cohere's gitignore matcher, ported to
// Adamic (the .ts files beside this one), compiled natively by stage 0 and run on Node, answering the
// same questions cohere's own tests ask with the same bytes Go cohere and git answer with.
package gitignore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/toolchain"
)

// repository is the repository's root, from this package's directory.
const repository = "../../.."

// portFiles are the port and its driver.
var portFiles = []string{
	"path.ts",
	"position_set.ts",
	"glob.ts",
	"strings.ts",
	"sha.ts",
	"source.ts",
	"rule.ts",
	"gitignore.ts",
	"tracked_index.ts",
	"matcher.ts",
	"patterns.ts",
	"case.ts",
	"main.ts",
}

// generatedSeed fixes the generated trees, so a failure names trees anyone can make again. Setting
// COHERE_GITIGNORE_SEED, as for cohere's own differential, asks for others.
const generatedSeed = 20261005

// cases is everything the port is asked, as cohere_side_test.go describes it.
type cases struct {
	Trees    []tree     `json:"trees"`
	Patterns []patterns `json:"patterns"`
	Globs    []glob     `json:"globs"`
	Digests  []digest   `json:"digests"`
}

// digest is one message for sha.ts to sum, as the index reader sums an index's body: Format is "sha1" or
// "sha256".
type digest struct {
	Format string `json:"format"`
	Text   string `json:"text"`
}

type patterns struct {
	Name    string   `json:"name"`
	Lines   []string `json:"lines"`
	Queries []query  `json:"queries"`
}

type tree struct {
	Name     string   `json:"name"`
	Disk     string   `json:"disk"`
	Root     string   `json:"root"`
	Entries  []entry  `json:"entries"`
	Queries  []query  `json:"queries"`
	Git      string   `json:"git"`
	Expected []string `json:"expected"`
}

// asksGit says whether git check-ignore is run on a tree: "run" with its index, as cohere reads it, and
// "no-index" without, for an index cohere falls back from.
func asksGit(tree tree) bool {
	return tree.Git == "run" || tree.Git == "no-index"
}

type entry struct {
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Contents string `json:"contents"`
	Target   string `json:"target"`
}

type query struct {
	Path        string `json:"path"`
	IsDirectory bool   `json:"isDirectory"`
}

type glob struct {
	Pattern  string `json:"pattern"`
	Text     string `json:"text"`
	Path     bool   `json:"path"`
	Expected string `json:"expected"`
}

// run is one execution's observable behavior.
type run struct {
	stdout   []byte
	stderr   []byte
	exitCode int
}

// The port answers every question cohere's tests ask, byte for byte as Go cohere does, natively and on
// Node; and where git has an answer, git check-ignore run on the tree or git's own test script, the
// port's is git's.
//
// The questions: cohere's documented semantics, its refusals, generated trees from cohere's own
// generator (COHERE_GITIGNORE_GENERATED of them, 40 by default), this repository and cohere's checkout
// as real trees, each asked path by path and again as cohere's walk asks it, pattern lists, and, when
// COHERE_GIT_SOURCE names a git source checkout as it does for cohere, git's t0008 check-ignore corpus
// and t3070 wildmatch corpus.
func TestThePortAnswersAsGoCohereAndGitDoUnion(test *testing.T) {
	test.Parallel()
	checkPortAnswerUnion(test)
}

// agreement is how the port's answers stand against git's.
type agreement struct {
	compared, ignored, reincluded, scripted, globs int
	differences                                    []string
}

// againstGit holds the port's output to git's answers: git check-ignore's, run on each tree that
// gitAnswers holds, the answers git's t0008 states for its fixture, and the answers t3070 and cohere's
// documented rules state for globs.
func againstGit(asked cases, gitAnswers map[string][]string, output string) agreement {
	var result agreement
	port := answersByTree(output)
	for _, tree := range asked.Trees {
		var gits []string
		switch tree.Git {
		case "run", "no-index":
			gits = gitAnswers[tree.Name]
		case "script":
			gits = tree.Expected
			result.scripted += len(gits)
		default:
			continue
		}
		ours := port[tree.Name]
		if len(ours) != len(gits) {
			result.differences = append(
				result.differences,
				fmt.Sprintf("%s: the port answered %d paths, git %d", tree.Name, len(ours), len(gits)),
			)
			continue
		}
		for index := range ours {
			result.compared++
			if strings.HasPrefix(ours[index], "1 ") {
				result.ignored++
			} else if !strings.HasPrefix(ours[index], "0 ::") {
				result.reincluded++
			}
			if ours[index] != gits[index] {
				result.differences = append(
					result.differences,
					fmt.Sprintf("%s: the port says %q, git %q", tree.Name, ours[index], gits[index]),
				)
			}
		}
	}
	globAnswers := port["globs"]
	for index, glob := range asked.Globs {
		if glob.Expected == "" {
			continue
		}
		result.globs++
		want := fmt.Sprintf("glob %d %s", index, glob.Expected)
		if index >= len(globAnswers) || globAnswers[index] != want {
			result.differences = append(result.differences, fmt.Sprintf(
				"glob %q against %q (path %v): git expects %s",
				glob.Pattern,
				glob.Text,
				glob.Path,
				glob.Expected,
			))
		}
	}
	return result
}

// mutant is one change to one port file.
type mutant struct {
	name, file, from, to string

	// seenByGit says whether git has a word on what the mutant breaks, which it does for trees and not
	// for a pattern list's refusal.
	seenByGit bool

	// needsLargest is a mutant only the 100 MiB ignore file can show, asked about only when
	// ADAMIC_GITIGNORE_LARGEST is set (largest).
	needsLargest bool
}

var mutants = []mutant{
	// `**/` stops after one directory: the token is no longer inside once it has handed on at a `/`, so
	// `a/**/b` matches a/x/b but no longer a/x/y/b. One segment too few.
	{
		name: "** matching one segment too few",
		file: "glob.ts",
		from: "                        nextInside.add(position);\n",
		to:   "                        if (character !== 0x2f) {\n                            nextInside.add(position);\n                        }\n",

		seenByGit: true,
	},
	// Entering from a matcher below the root keeps only the root's ignore file, forgetting those read
	// on the way down to it. From the root there is nothing else to forget, so only a walk sees it.
	{
		name: "entering from below the root forgetting the files above",
		file: "matcher.ts",
		from: "            this.#files.slice(),\n",
		to:   "            this.#files.slice(0, 1),\n",
	},
	// The deepest ignore file no longer goes first: the root's decides before a subdirectory's.
	{
		name: "precedence read from the root down",
		file: "matcher.ts",
		from: "for(let fileIndex = fileCount - 1; fileIndex >= 0; fileIndex--) {",
		to:   "for(let fileIndex = 0; fileIndex < fileCount; fileIndex++) {",

		seenByGit: true,
	},
	// A linked info/exclude is refused as a linked .gitignore is, though git follows it.
	{
		name: "a linked exclude file refused",
		file: "gitignore.ts",
		from: "if(!follow) {",
		to:   "if(follow || !follow) {",

		seenByGit: true,
	},
	// A refusal quotes its line with uppercase hexadecimal, where Go's %q writes lowercase.
	{
		name: "%q in uppercase hexadecimal",
		file: "gitignore.ts",
		from: "'0123456789abcdef'",
		to:   "'0123456789ABCDEF'",
	},
	// Reviewer R2's six wrong ports (review/r2/gitignore on claude/review-afternoon-merges-8la3q9), each
	// of which this test once let through.
	{
		name: "R2 [[:upper:]] one letter short",
		file: "glob.ts",
		from: "inClass = (character) => character >= 0x41 && character <= 0x5a;",
		to:   "inClass = (character) => character >= 0x41 && character <= 0x59;",
	},
	{
		name: "R2 [[:xdigit:]] taking G",
		file: "glob.ts",
		from: "(character | 0x20) <= 0x66)",
		to:   "(character | 0x20) <= 0x67)",
	},
	{
		name: "R2 an escaped range end read as the backslash",
		file: "glob.ts",
		from: "                upper = utf8At(pattern, index);\n",
		to:   "                upper = 0x5c;\n",
	},
	{
		name: "R2 a trailing tab trimmed as a space",
		file: "gitignore.ts",
		from: "            case ' ':\n                if(spacesStart < 0) {",
		to:   "            case ' ':\n\t\t\tcase '\\t':\n                if(spacesStart < 0) {",

		seenByGit: true,
	},
	{
		name: "R2 a path never cleaned",
		file: "gitignore.ts",
		from: "const cleaned = clean(relative);",
		to:   "const cleaned = relative;",
	},
	{
		name: "R2 the size limit one byte lower",
		file: "gitignore.ts",
		from: "if(utf8Length(info.contents) > maximumFileSize) {",
		to:   "if(utf8Length(info.contents) >= maximumFileSize) {",

		needsLargest: true,
	},
	// A worktree's git directory taken for the common directory, as though it had no `commondir`: the
	// exclude file its main checkout shares is looked for in the worktree's own git directory, where it
	// isn't, so what it excludes reads not ignored.
	{
		name: "a worktree's commondir ignored",
		file: "tracked_index.ts",
		from: "const pointer = readTextFile(join(gitDirectory, 'commondir'));",
		to:   "const pointer = readTextFile(join(gitDirectory, 'no-commondir'));",

		seenByGit: true,
	},
	// A tracked path answered by the rules alone, as before the index was read: a file `git add -f` tracked
	// under a pattern reads ignored, and a directory a rule excludes is pruned though it holds tracked files.
	{
		name: "the tracked check dropped",
		file: "matcher.ts",
		from: "if(this.#index !== undefined && this.#index.tracks(relativePath)) {",
		to:   "if(this.#index !== undefined && this.#index.tracks(relativePath) && false) {",

		seenByGit: true,
	},
	// Version 4's paths rebuilt without the prefix each shares with the one before: a path is only its
	// suffix, the length its flags give no longer matches, and the index is refused as one git never wrote.
	{
		name: "version 4's prefix dropped",
		file: "tracked_index.ts",
		from: "name = previous.slice(0, previous.length - removed);",
		to:   "name = previous.slice(0, 0);",

		seenByGit: true,
	},
	// A SHA-256 round constant one bit off: the short messages' sums differ from Go's crypto/sha256 at once,
	// and every SHA-256 index fails its checksum and falls back, so what it tracks reads ignored.
	{
		name: "a SHA-256 round constant one bit off",
		file: "sha.ts",
		from: "0x428a2f98, 0x71374491,",
		to:   "0x428a2f99, 0x71374491,",

		seenByGit: true,
	},
	// An index read whatever its checksum says, so one cut short is taken for what it tracks.
	{
		name: "the checksum unchecked",
		file: "tracked_index.ts",
		from: "if(!checksumMatches(contents, body, hashSize)) {",
		to:   "if(false && !checksumMatches(contents, body, hashSize)) {",

		seenByGit: true,
	},
}

// largest says whether to ask about an ignore file of exactly 100 MiB, which makes every cases file
// over 100 MB: too much for every gate's parallel runs, so it's asked for with ADAMIC_GITIGNORE_LARGEST.
func largest() bool {
	return os.Getenv("ADAMIC_GITIGNORE_LARGEST") != ""
}

// gitSource is the git checkout git's corpora are read from, as cohere's tests read them, or "".
func gitSource() string {
	return os.Getenv("COHERE_GIT_SOURCE")
}

// casesFile writes asked into directory as the cases file main.ts reads (case.ts says the format), and
// returns its path. ADAMIC_GITIGNORE_KEEP names a path to keep a copy at, to run the port on by hand.
func casesFile(test *testing.T, directory string, asked cases) string {
	test.Helper()
	escape := strings.NewReplacer("\\", "\\\\", "\t", "\\t", "\n", "\\n", "\r", "\\r")
	var text strings.Builder
	record := func(fields ...string) {
		for index, field := range fields {
			if !utf8.ValidString(field) {
				test.Fatalf("%q is not UTF-8, which the port reads its cases as", field)
			}
			if index > 0 {
				text.WriteByte('\t')
			}
			text.WriteString(escape.Replace(field))
		}
		text.WriteByte('\n')
	}
	bit := func(value bool) string {
		if value {
			return "1"
		}
		return "0"
	}
	for _, tree := range asked.Trees {
		record("tree", tree.Name, tree.Root, tree.Disk)
		for _, entry := range tree.Entries {
			switch entry.Kind {
			case "File":
				record("entry", entry.Path, entry.Kind, entry.Contents)
			case "SymbolicLink":
				record("entry", entry.Path, entry.Kind, entry.Target)
			case "Directory", "Other":
				record("entry", entry.Path, entry.Kind)
			default:
				test.Fatalf("an entry of kind %q", entry.Kind)
			}
		}
		for _, query := range tree.Queries {
			record("query", query.Path, bit(query.IsDirectory))
		}
	}
	for _, list := range asked.Patterns {
		record("patterns", list.Name)
		for _, line := range list.Lines {
			record("line", line)
		}
		for _, query := range list.Queries {
			record("query", query.Path, bit(query.IsDirectory))
		}
	}
	for _, glob := range asked.Globs {
		record("glob", glob.Pattern, glob.Text, bit(glob.Path))
	}
	for _, digest := range asked.Digests {
		record("digest", digest.Format, digest.Text)
	}
	path := filepath.Join(directory, "cases.txt")
	if writeError := os.WriteFile(path, []byte(text.String()), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if keep := os.Getenv("ADAMIC_GITIGNORE_KEEP"); keep != "" {
		if writeError := os.WriteFile(keep, []byte(text.String()), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return path
}

// answersByTree splits main.ts's output into each tree's answer lines, and the glob lines under
// "globs". A tree's index line is no answer to a path, so git has none to hold it to.
func answersByTree(output string) map[string][]string {
	answers := map[string][]string{}
	current := ""
	for _, line := range strings.Split(strings.TrimSuffix(output, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "tree "):
			current = strings.TrimPrefix(line, "tree ")
		case strings.HasPrefix(line, "patterns "), strings.HasPrefix(line, "walk "):
			current = line
		case strings.HasPrefix(line, "glob "):
			answers["globs"] = append(answers["globs"], line)
		case strings.HasPrefix(line, "index\t"):
			continue
		case strings.HasPrefix(line, "digest "):
			answers["digests"] = append(answers["digests"], line)
		default:
			answers[current] = append(answers[current], line)
		}
	}
	return answers
}

// firstDifference says where two outputs first differ, line by line, or "" when they don't.
func firstDifference(got string, want string) string {
	if got == want {
		return ""
	}
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
	for index := 0; index < len(gotLines) || index < len(wantLines); index++ {
		var gotLine string
		var wantLine string
		if index < len(gotLines) {
			gotLine = gotLines[index]
		}
		if index < len(wantLines) {
			wantLine = wantLines[index]
		}
		if gotLine != wantLine {
			return fmt.Sprintf("line %d: %q, Go cohere %q", index+1, gotLine, wantLine)
		}
	}
	return "the same lines, not the same bytes"
}

// lowered checks and lowers a program, failing the test with stage 0's refusal if it can't.
func lowered(test *testing.T, path string) *ir.Program {
	test.Helper()
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	result, lowerError := lower.Lower(context.Background(), program)
	if lowerError != nil {
		test.Fatalf("Lower: %v", lowerError)
	}
	return result
}

// bounded prepares a child; execute runs it with progress-based guards.
func bounded(test *testing.T, name string, arguments ...string) *exec.Cmd {
	test.Helper()
	// The child guard owns hang detection, including for Go test children.
	childArguments := arguments
	if name == "go" && len(arguments) > 0 && arguments[0] == "test" {
		childArguments = append([]string{"test", "-timeout=0"}, arguments[1:]...)
	}
	if !strings.ContainsRune(name, filepath.Separator) {
		// A bare name (node, leaks) is a tool: the one internal/toolchain resolves, with a tool's environment, not
		// PATH's. A program a test built (the port) runs as named, with this process's environment.
		return toolchain.Command(name, childArguments...)
	}
	return exec.Command(name, childArguments...)
}

func execute(test *testing.T, environment []string, name string, arguments ...string) run {
	test.Helper()
	command := bounded(test, name, arguments...)
	if environment != nil {
		// On top of the environment the command already runs with: a tool's is toolchain's, not this process's.
		command.Env = append(command.Environ(), environment...)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	runError := child_guard.Run(command, child_guard.Options{})
	var exitError *exec.ExitError
	if runError != nil && !errors.As(runError, &exitError) {
		test.Fatalf("running %s: %v", name, runError)
	}
	return run{stdout: stdout.Bytes(), stderr: stderr.Bytes(), exitCode: command.ProcessState.ExitCode()}
}

// onNode runs a program's source on Node, through the oracle's runner, with its arguments.
func onNode(test *testing.T, path string, arguments ...string) run {
	test.Helper()
	// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs.
	// Reads: oracle/node.mjs
	// Reads: oracle/adamic.mjs
	// Reads: oracle/json_decode.mjs
	// Reads: oracle/json_encode.mjs
	runner, absolutePathError := filepath.Abs(filepath.Join(repository, "oracle", "node.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return execute(
		test,
		nil,
		"node",
		append([]string{"--disable-warning=ExperimentalWarning", runner, path}, arguments...)...,
	)
}

// onJavaScriptBackend runs the lowered port through the JavaScript backend, on Node.
func onJavaScriptBackend(test *testing.T, program *ir.Program, arguments ...string) run {
	test.Helper()
	path := filepath.Join(test.TempDir(), "program.mjs")
	if writeError := os.WriteFile(path, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return onNode(test, path, arguments...)
}

// leaks returns a report of everything the finished port never let go of, or "": macOS's leaks tool on
// an unsanitized build, or LeakSanitizer on Linux running the sanitized binary again, as the oracle
// checks every fixture.
func leaks(test *testing.T, program *ir.Program, sanitized string, arguments ...string) string {
	test.Helper()
	switch runtime.GOOS {
	case "darwin":
		binary := filepath.Join(test.TempDir(), "port")
		if buildError := native.Build(native.C(program), binary, native_runtime.Options{}); buildError != nil {
			test.Fatal(buildError)
		}
		report := execute(test, nil, "leaks", append([]string{"--atExit", "--", binary}, arguments...)...)
		if report.exitCode == 0 {
			return ""
		}
		return string(report.stdout)
	case "linux":
		report := execute(test, []string{"ASAN_OPTIONS=detect_leaks=1"}, sanitized, arguments...)
		if report.exitCode == 0 {
			return ""
		}
		return fmt.Sprintf("exit %d\n%s", report.exitCode, report.stderr)
	}
	test.Fatalf("no leak check for %s", runtime.GOOS)
	return ""
}
