// Package media_query holds the test of stage 1's second slice: cohere's port of
// postcss-media-query-parser, ported again to Adamic (the .ts files beside this one), compiled natively
// by stage 0 and run on Node, parsing the same params cohere's own tests parse into the same trees, byte
// for byte, that Go cohere builds.
package media_query

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/media_query/oracles"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// repository is the repository's root, from this package's directory.
const repository = "../../.."

// portFiles are the port and its driver.
var portFiles = []string{"whitespace.ts", "nodes.ts", "parsers.ts", "index.ts", "main.ts"}

// generatedSeed fixes the generated params, so a failure names params anyone can make again. Setting
// COHERE_MEDIAQUERY_SEED asks for others, and COHERE_MEDIAQUERY_GENERATED for more or fewer of them.
const generatedSeed = 20261005

// run is one execution's observable behavior.
type run struct {
	stdout   []byte
	stderr   []byte
	exitCode int
}

// mutant is one change to one port file.
type mutant struct {
	name, file, from, to string
}

var mutants = []mutant{
	// The colon's value starts one unit early: every value node's sourceIndex is off by one.
	{
		name: "a feature value's sourceIndex not counting the colon",
		file: "parsers.ts",
		from: "mediaFeatureValueBefore.length + characterIndex + 1 + indexLocal,",
		to:   "mediaFeatureValueBefore.length + characterIndex + indexLocal,",
	},
	// A quote escaped with a backslash closes the string anyway, so the colon inside it splits the
	// feature.
	{
		name: "an escaped quote closing a string",
		file: "parsers.ts",
		from: "(characterIndex === 0 || stringNormalized[characterIndex - 1] !== '\\\\')",
		to:   "(characterIndex === 0 || stringNormalized[characterIndex - 1] !== '\\\\' || true)",
	},
	// Reviewer R's round six: a closing quote ends a string whatever quote opened it, so in
	// ({'a"b'}:x) the double quote closes the single-quoted string and the colon after it splits nothing.
	{
		name: "any closing quote ending a string",
		file: "parsers.ts",
		from: "current.mode === 'string' &&\n                current.character === character &&",
		to:   "current.mode === 'string' &&",
	},
	// What follows an expression is typed a media type, where the library says only `and` can.
	{
		name: "the word after an expression typed as a media type",
		file: "parsers.ts",
		from: "if(previous.type === 'media-feature-expression') {\n                    current.type = 'keyword';",
		to:   "if(previous.type === 'media-feature-expression') {\n                    current.type = 'media-type';",
	},
	// A byte order mark is no longer whitespace, which JavaScript's \s says it is (and Go's
	// unicode.IsSpace says it isn't).
	{
		name: "U+FEFF not whitespace",
		file: "whitespace.ts",
		from: "        case 0xfeff:\n",
		to:   "",
	},
	// U+2029, the paragraph separator, is no longer whitespace. Reviewer R2 found it survived while the
	// generated pieces held U+2028 but not U+2029.
	{
		name: "U+2029 not whitespace",
		file: "whitespace.ts",
		from: "        case 0x2029:\n",
		to:   "",
	},
	// U+2000, the en quad, is no longer whitespace: the range starts one late. It survived while the
	// pieces held only U+2003 and U+200A of the range.
	{
		name: "U+2000 not whitespace",
		file: "whitespace.ts",
		from: "return unit >= 0x2000 && unit <= 0x200a;",
		to:   "return unit >= 0x2001 && unit <= 0x200a;",
	},
	// The driver writes DEL as itself, where Go cohere's side escapes it. It survived while no piece
	// held DEL.
	{
		name: "DEL written unescaped",
		file: "main.ts",
		from: "if(unit < 0x20 || unit === 0x7f) {",
		to:   "if(unit < 0x20) {",
	},
	// The driver writes U+001F as itself, the last control character, where Go cohere's side escapes
	// it. It survived while no piece held U+001F.
	{
		name: "U+001F written unescaped",
		file: "main.ts",
		from: "if(unit < 0x20 || unit === 0x7f) {",
		to:   "if(unit < 0x1f || unit === 0x7f) {",
	},
	// trim keeps trailing whitespace.
	{
		name: "trim as trimStart",
		file: "whitespace.ts",
		from: "return text.trim();",
		to:   "return text.trimStart();",
	},
}

// The port parses every params string cohere's tests parse, and thousands generated from the pieces
// media queries are made of, into the trees Go cohere builds, byte for byte, natively, on Node and
// through the JavaScript backend; and the native port leaks nothing.
func TestThePortParsesAsGoCohereDoes(test *testing.T) {
	test.Parallel()
	casesPath, goAnswers := askedCases(test)
	portSource := portDirectory(test, nil)
	program := lowered(test, filepath.Join(portSource, "main.ts"))

	test.Run("natively and on Node, as Go cohere", func(test *testing.T) {
		test.Parallel()
		nodeRun := onNode(test, filepath.Join(portSource, "main.ts"), casesPath)
		sanitized := filepath.Join(portSanitized(test, nil), "port")
		nativeRun := sanitizedRun(test, sanitized, casesPath)
		backendRun := onJavaScriptBackend(test, program, casesPath)
		for _, side := range []struct {
			name string
			run  run
		}{{"Node", nodeRun}, {"native", nativeRun}, {"the JavaScript backend", backendRun}} {
			if side.run.exitCode != 0 || len(side.run.stderr) > 0 {
				test.Fatalf("%s: exit %d, stderr %q", side.name, side.run.exitCode, side.run.stderr)
			}
			if difference := firstDifference(string(side.run.stdout), goAnswers); difference != "" {
				test.Errorf("%s and Go cohere differ: %s", side.name, difference)
			}
		}
		agreed := !test.Failed()
		if leaked := leaks(test, program, sanitized, casesPath); leaked != "" {
			test.Errorf("leaks:\n%s", leaked)
		}

		// Cases that parse the same whatever the parser does would agree without testing it.
		parsed, refused, undecided := strings.Count(
			goAnswers,
			"\nmedia-query-list ",
		), strings.Count(goAnswers, "\nerror "), strings.Count(goAnswers, "<undefined>")
		if parsed == 0 || refused == 0 || undecided == 0 {
			test.Errorf(
				"the cases ask too little: %d parsed, %d refused, %d nodes of undecided type",
				parsed,
				refused,
				undecided,
			)
		}
		if agreed {
			test.Logf(
				"%d cases (%d parsed, %d refused; %d nodes left of undecided type): every tree the same from Go cohere, the port natively, on Node and through the JavaScript backend",
				strings.Count(goAnswers, "case "),
				parsed,
				refused,
				undecided,
			)
		}
	})

	// The library both were written from, when there's a copy of it to run: the port must answer as
	// postcss-media-query-parser 0.2.3 itself does, which holds the fix to Go cohere too.
	test.Run("as postcss-media-query-parser", func(test *testing.T) {
		test.Parallel()
		library := os.Getenv("ADAMIC_MEDIA_QUERY_LIBRARY")
		if library == "" {
			test.Skip(
				"set ADAMIC_MEDIA_QUERY_LIBRARY to a directory where `npm install postcss-media-query-parser@0.2.3` ran, to compare with the library itself",
			)
		}
		script, absolutePathError := filepath.Abs(filepath.Join("testdata", "library.mjs"))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		libraryRun := execute(test, nil, "node", script, library, casesPath)
		if libraryRun.exitCode != 0 || len(libraryRun.stderr) > 0 {
			test.Fatalf("the library: exit %d, stderr %q", libraryRun.exitCode, libraryRun.stderr)
		}
		portRun := onNode(test, filepath.Join(portSource, "main.ts"), casesPath)
		if difference := firstDifference(string(portRun.stdout), string(libraryRun.stdout)); difference != "" {
			test.Errorf(
				"the port and the library differ: %s",
				strings.Replace(difference, "Go cohere", "the library", 1),
			)
		}
	})

	// The comparison has to be able to fail. Each mutant changes the port where only its answers can
	// show it, and the port must then disagree with Go cohere: natively, since that is the program this
	// test is about (the mutant's sanitized product, built ahead), and on Node, which shows the fault is the
	// port's and not stage 0's.
	for _, mutant := range mutants {
		test.Run("catches "+mutant.name, func(test *testing.T) {
			test.Parallel()
			mutated := portDirectory(test, &mutant)
			sanitized := filepath.Join(portSanitized(test, &mutant), "port")
			for _, side := range []struct {
				name string
				run  run
			}{
				{"natively", sanitizedRun(test, sanitized, casesPath)},
				{"on Node", onNode(test, filepath.Join(mutated, "main.ts"), casesPath)},
			} {
				if side.run.exitCode != 0 {
					test.Errorf(
						"%s the mutant exits %d (stderr %q); it must be caught by its answers, not by failing",
						side.name,
						side.run.exitCode,
						side.run.stderr,
					)
					continue
				}
				difference := firstDifference(string(side.run.stdout), goAnswers)
				if difference == "" {
					test.Errorf("%s the mutant agrees with Go cohere: the comparison cannot see it", side.name)
					continue
				}
				test.Logf("%s, caught: %s", side.name, difference)
			}
		})
	}
}

// askedCases has cohere's side write every case and Go cohere's answer to each.
// cohere 61ed9f4a fixed non-ASCII feature names, so no source fix is overlaid.
func askedCases(test *testing.T) (string, string) {
	test.Helper()
	seed := int64(generatedSeed)
	var parseError error
	if value := os.Getenv("COHERE_MEDIAQUERY_SEED"); value != "" {
		if seed, parseError = strconv.ParseInt(value, 10, 64); parseError != nil {
			test.Fatal(parseError)
		}
	}
	generated := 4000
	if value := os.Getenv("COHERE_MEDIAQUERY_GENERATED"); value != "" {
		if generated, parseError = strconv.Atoi(value); parseError != nil {
			test.Fatal(parseError)
		}
	}
	fixtures, absolutePathError := filepath.Abs(filepath.Join("testdata", "media_query_fixtures.json"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := test.TempDir()
	casesPath := filepath.Join(directory, "cases.txt")
	answersPath := filepath.Join(directory, "answers.txt")
	cohereSide(test, cohereSideRequest{
		Seed:      seed,
		Generated: generated,
		Fixtures:  fixtures,
		Cases:     casesPath,
		Answers:   answersPath,
	})
	answers, readError := os.ReadFile(answersPath)
	if readError != nil {
		test.Fatal(readError)
	}
	cases, readError := os.ReadFile(casesPath)
	if readError != nil {
		test.Fatal(readError)
	}
	if keep := os.Getenv("ADAMIC_MEDIAQUERY_KEEP"); keep != "" {
		if writeError := os.WriteFile(keep, cases, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	test.Logf("seed %d, %d generated params", seed, generated)
	return casesPath, string(answers)
}

// cohereSideRequest is what cohere's side reads, as testdata/cohere_side_test.go's adamicRequest decodes it: the seed
// and count of the generated params, the fixtures file it reads cohere's inline fixtures from, and the paths it writes
// the cases and Go cohere's answers to.
type cohereSideRequest struct {
	Seed      int64  `json:"seed"`
	Generated int    `json:"generated"`
	Fixtures  string `json:"fixtures"`
	Cases     string `json:"cases"`
	Answers   string `json:"answers"`
}

// cohereSide runs testdata/cohere_side_test.go inside cohere's mediaquery package,
// by overlay, with a request. Cohere's parser source is used unchanged.
func cohereSide(test *testing.T, request cohereSideRequest) {
	test.Helper()
	directory := test.TempDir()
	requestPath := filepath.Join(directory, "request.json")
	encoded, encodeError := json.Marshal(request)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(requestPath, encoded, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	// cohere's side is cohere's own mediaquery package with testdata/cohere_side_test.go laid over it, built from the
	// cohere checkout and run in it.
	// Reads: cohere
	// The child guard owns hang detection.
	binary, packageDirectory := cohereSideOracle(test)
	command := bounded(test, binary, "-test.timeout=0", "-test.run=^TestAdamicPortCases$")
	command.Dir = packageDirectory
	command.Env = append(os.Environ(), "ADAMIC_PORT_REQUEST="+requestPath)
	if output, combinedOutputError := child_guard.CombinedOutput(
		command,
		child_guard.Options{},
	); combinedOutputError != nil {
		test.Fatalf("cohere's side: %v\n%s", combinedOutputError, output)
	}
}

// portDirectory copies the port into a directory of its own, with a mutant applied when there is one.
func portDirectory(test *testing.T, applied *mutant) string {
	test.Helper()
	directory := test.TempDir()
	for _, name := range portFiles {
		contents, readError := os.ReadFile(name)
		if readError != nil {
			test.Fatal(readError)
		}
		source := string(contents)
		if applied != nil && applied.file == name {
			if strings.Count(source, applied.from) != 1 {
				test.Fatalf("the mutant %q must change exactly one place in %s", applied.name, name)
			}
			source = strings.Replace(source, applied.from, applied.to, 1)
		}
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return directory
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

// bounded configures a child command; Run and CombinedOutput below guard its output progress.
// Silent builds and buffered children use child_guard's 30-minute FirstOutput window;
// after output starts, the default two-minute Stall allows over 3x the measured loaded gaps.
func bounded(test *testing.T, name string, arguments ...string) *exec.Cmd {
	test.Helper()
	command := exec.Command(name, arguments...)
	test.Cleanup(func() {
		if command.Process != nil && command.ProcessState == nil {
			// A group already gone answers `ESRCH`, which leaves nothing running.
			killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
			if killError != nil && !errors.Is(killError, syscall.ESRCH) {
				test.Errorf("%s was left running and couldn't be killed: %v", name, killError)
			}
		}
	})
	return command
}

func execute(test *testing.T, environment []string, name string, arguments ...string) run {
	test.Helper()
	command := bounded(test, name, arguments...)
	if environment != nil {
		command.Env = append(os.Environ(), environment...)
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

// cohereSideOracle is the test binary go test would build with testdata/cohere_side_test.go laid over cohere's code, a
// product (build_cache.GoTest) built ahead, and the directory go test would run it in.
func cohereSideOracle(test testing.TB) (string, string) { return oracles.Parser(test) }

func TestProduct_MediaQueryFindsGoOracle(test *testing.T) {
	test.Parallel()
	cohereSideOracle(test)
}
