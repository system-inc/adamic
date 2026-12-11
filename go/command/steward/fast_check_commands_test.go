package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/darwin"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// The door's commands are run as main runs them (runCommand), over a repository of the test's own. Plan's checks run
// for real, the compiler map's census among them, which asks go list only; the darwin closure and the darwin vet go
// through a stand-in go (doorTools) that answers as the real go answered over the same trees, its words copied from
// DarwinVet's recordings (go/command/steward/darwin/testdata/tool_runs, J-htr7txs), so no test starts go vet.

// doorTree is a base the door checks a change against: a module of its own, the compiler map's declarations, the
// leg's package and a package outside every darwin closure. doorBase commits it with the compiler map the census
// derives there.
var doorTree = map[string]string{
	"go.mod":                         "module example.com/standin\n\ngo 1.21\n",
	compiler_census.DeclarationsPath: "{\"version\": 1, \"edges\": {}, \"launchers\": {}}\n",
	"go/internal/apple/apple.go":     "package apple\n",
	"clean/clean.go":                 "package clean\n",
}

// doorBase commits doorTree with files laid over it, then the compiler map the census derives, and is the
// repository and the base.
func doorBase(test *testing.T, files map[string]string) (gate_fixture.Repository, string) {
	test.Helper()
	repository := gate_fixture.NewRepository(test)
	tree := maps.Clone(doorTree)
	maps.Copy(tree, files)
	repository.Commit(tree)
	derived, mapError := compiler_census.Map(repository.Root)
	if mapError != nil {
		test.Fatal(mapError)
	}
	encoded, encodeError := derived.Encoded()
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	return repository, repository.Commit(map[string]string{compiler_census.MapPath: string(encoded)})
}

// doorTools are the project commands' tools with a stand-in go: go list of the darwin closure names the leg's
// directory alone, listFails makes it fail, and go vet answers exit vetExit with vetSaid.
func doorTools(listFails bool, vetExit int, vetSaid string) projectCommandTools {
	return projectCommandTools{darwinGoList: func(root string) darwin.GoList {
		return func(arguments []string, _ map[string]string) (string, int, string, error) {
			switch {
			case arguments[0] == "vet":
				return "{}\n", vetExit, vetSaid, nil
			case listFails:
				return "", 1, "go: example.invalid/missing@v1.0.0: module lookup disabled by GOPROXY=off\n", nil
			}
			return filepath.Join(root, "go", "internal", "apple") + "\n", 0, "", nil
		}
	}}
}

// readVerdict is the verdict file at path, decoded as Loom's census decodes it: strictly, version 1.
func readVerdict(test *testing.T, path string) fastCheckVerdict {
	test.Helper()
	content, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	var verdict fastCheckVerdict
	if decodeError := decoder.Decode(&verdict); decodeError != nil || decoder.More() || verdict.Version != 1 ||
		!strings.HasSuffix(string(content), "}\n") {
		test.Fatalf("the verdict %q isn't one version 1 object on a line of its own: %v", content, decodeError)
	}
	return verdict
}

// A change holding a path no package and no rule covers is the change's own red: exit 3, one `refused: ` line naming
// the path in Plan's words, as Loom's census reads run.py's refusal, and a verdict still written, saying which checks
// ran, gofmt not among them. Mutant: the reds left unsaid, and the change passes the door.
func TestFastCheckCommandRefusesAnUncoveredPath(test *testing.T) {
	test.Parallel()
	repository, base := doorBase(test, nil)
	repository.Commit(map[string]string{"stray.txt": "stray\n"})
	verdictPath := filepath.Join(test.TempDir(), "verdict.json")
	ran := runCommand(repository.Root, map[string]string{}, doorTools(false, 0, ""),
		fastCheckCommand, "--verdict", verdictPath, "--base", base)
	if !ran.isProjectCommand || ran.exitCode != 3 || ran.standardOutput != "" ||
		!regexp.MustCompile(`\Arefused: coverage: stray\.txt: [^\n]*\(Uncovered\)\n\z`).MatchString(ran.standardError) {
		test.Fatalf("fast-check: project command %t, exit %d, printed %q, said %q, want exit 3 refusing stray.txt",
			ran.isProjectCommand, ran.exitCode, ran.standardOutput, ran.standardError)
	}
	verdict := readVerdict(test, verdictPath)
	for _, name := range []string{"coverage", "tools", "reads", darwinVetInputsSeconds} {
		if _, timed := verdict.Seconds[name]; !timed {
			test.Errorf("the verdict's seconds %v don't name %s", verdict.Seconds, name)
		}
	}
	if _, timed := verdict.Seconds["gofmt"]; timed || verdict.DarwinVet != "unneeded" {
		test.Errorf("the verdict %+v times gofmt or asks for the darwin vet, want neither", verdict)
	}
}

// A base whose executors.txt doesn't parse keeps the checks that read it from judging: exit 2, one `fast check
// couldn't run: ` line in Plan's words, never the change's refusal. Mutant: a check that couldn't run dropped, and the
// door passes a change it judged only in part.
func TestFastCheckCommandCouldntRunOnABasePolicyThatDoesntParse(test *testing.T) {
	test.Parallel()
	repository, base := doorBase(test, map[string]string{reads_lines.ExecutorsPath: "mode sideways\n"})
	repository.Commit(map[string]string{"clean/clean.go": "package clean\n\n// Clean is clean.\nconst Clean = 1\n"})
	verdictPath := filepath.Join(test.TempDir(), "verdict.json")
	ran := runCommand(repository.Root, map[string]string{"STEWARD_BASE": base}, doorTools(false, 0, ""),
		fastCheckCommand, "--verdict", verdictPath)
	if ran.exitCode != 2 || strings.Count(ran.standardError, "\n") != 1 || !strings.HasPrefix(ran.standardError,
		"fast check couldn't run: Plan judged the change only in part: ") ||
		!strings.Contains(ran.standardError, "the coverage check couldn't run: ") {
		test.Fatalf("fast-check exited %d, said %q, want exit 2 with one line naming the coverage check",
			ran.exitCode, ran.standardError)
	}
	readVerdict(test, verdictPath)
}

// The verdict asks for the darwin vet exactly when the change touches what the darwin build reads: a leg file is
// needed, a file outside every darwin closure unneeded, and a closure that can't be listed needed, so a listing's
// failure never waives the vet. Each change passes, exit 0, saying nothing. Mutant: VetInputsMet's answer ignored, and
// the verdict says needed for every change.
func TestFastCheckCommandAsksForTheDarwinVetExactlyWhenADarwinPathChanged(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		changed   string
		listFails bool
		want      string
	}{
		{changed: "go/internal/apple/apple.go", want: "needed"},
		{changed: "clean/clean.go", want: "unneeded"},
		{changed: "clean/clean.go", listFails: true, want: "needed"},
	} {
		repository, base := doorBase(test, nil)
		packageName := filepath.Base(filepath.Dir(example.changed))
		candidate := repository.Commit(map[string]string{
			example.changed: "package " + packageName + "\n\n// Moved says it moved.\nconst Moved = 1\n",
		})
		verdictPath := filepath.Join(test.TempDir(), "verdict.json")
		ran := runCommand(repository.Root, map[string]string{}, doorTools(example.listFails, 0, ""),
			fastCheckCommand, "--verdict", verdictPath, "--base", base, "--sha", candidate)
		if ran.exitCode != 0 || ran.standardOutput != "" || ran.standardError != "" {
			test.Errorf("%s: fast-check exited %d, printed %q, said %q, want 0 and nothing", example.changed,
				ran.exitCode, ran.standardOutput, ran.standardError)
			continue
		}
		if verdict := readVerdict(test, verdictPath); verdict.DarwinVet != example.want {
			test.Errorf("%s (listing fails %t): darwinVet %q, want %q", example.changed, example.listFails,
				verdict.DarwinVet, example.want)
		}
	}
}

// An argument that doesn't read is refused as every project command refuses one, exit 2 with no couldn't-run line,
// which Loom reads as its own error; a checkout at another commit than --sha is a check that couldn't run, with the
// verdict still written, asking for the darwin vet. Mutant: the checkout's commit left unread, and the door judges
// another commit's files.
func TestFastCheckCommandRefusesWhatItCantRead(test *testing.T) {
	test.Parallel()
	repository, base := doorBase(test, nil)
	repository.Commit(map[string]string{"clean/clean.go": "package clean\n\nconst Moved = 1\n"})
	missing := runCommand(repository.Root, map[string]string{}, doorTools(false, 0, ""), fastCheckCommand,
		"--base", base)
	if missing.exitCode != 2 || !strings.HasPrefix(missing.standardError, "steward fast-check: refused: no --verdict") {
		test.Errorf("fast-check with no --verdict exited %d, said %q, want 2 refusing it", missing.exitCode,
			missing.standardError)
	}
	verdictPath := filepath.Join(test.TempDir(), "verdict.json")
	elsewhere := runCommand(repository.Root, map[string]string{}, doorTools(false, 0, ""), fastCheckCommand,
		"--verdict", verdictPath, "--base", base, "--sha", base)
	if elsewhere.exitCode != 2 || !strings.HasPrefix(elsewhere.standardError, "fast check couldn't run: ") ||
		!strings.Contains(elsewhere.standardError, "is checked out at") {
		test.Errorf("fast-check at another commit exited %d, said %q, want 2 saying the checkout is elsewhere",
			elsewhere.exitCode, elsewhere.standardError)
	}
	if verdict := readVerdict(test, verdictPath); verdict.DarwinVet != "needed" {
		test.Errorf("a check that never finished wrote darwinVet %q, want needed", verdict.DarwinVet)
	}
}

// secondsLine is the darwin vet command's standard output on every exit: its seconds, as run.py printed them.
var secondsLine = regexp.MustCompile(`\A\{"seconds": [0-9]+\.[0-9]\}\n\z`)

// A darwin-only test of the leg calling a function that no longer exists is the change's red at the door: exit 3,
// `refused: darwin-vet: ` and the call's place, as Loom's census reads run.py's darwin vet. Mutant: the vet's
// problems left unsaid, and the change passes.
func TestFastCheckDarwinVetCommandRefusesAnUndefinedCall(test *testing.T) {
	test.Parallel()
	repository, _ := doorBase(test, map[string]string{
		"go/internal/apple/witness_test.go": "//go:build darwin\n\npackage apple\n\nfunc witness() { missingOptions() }\n",
	})
	// What go said in TestADarwinOnlyTestCallingAnUndefinedFunctionIsRed's recording, over the same file.
	said := "# example.com/standin/internal/apple\n# [example.com/standin/internal/apple]\n" +
		"vet: go/internal/apple/witness_test.go:5:18: undefined: missingOptions\n"
	ran := runCommand(repository.Root, map[string]string{}, doorTools(false, 1, said), fastCheckDarwinVetCommand)
	want := "refused: darwin-vet: go/internal/apple/witness_test.go:5:18: undefined: missingOptions\n"
	if !ran.isProjectCommand || ran.exitCode != 3 || ran.standardError != want ||
		!secondsLine.MatchString(ran.standardOutput) {
		test.Errorf("fast-check-darwin-vet exited %d, printed %q, said %q, want 3, its seconds and %q", ran.exitCode,
			ran.standardOutput, ran.standardError, want)
	}
}

// A module this machine's cache doesn't hold is go's own setup failure, so the darwin vet judged nothing: exit 2, one
// `fast check couldn't run: ` line naming the offline build, never the change's refusal; and a vet that passes exits
// 0, saying nothing. Mutant: a vet that failed with no diagnostic read as passing, and exit 0.
func TestFastCheckDarwinVetCommandCouldntRunOnAModuleTheCacheLacks(test *testing.T) {
	test.Parallel()
	repository, _ := doorBase(test, nil)
	// What go said in TestAModuleTheCacheLacksIsRefusedInEitherFlavor's recording.
	said := "go: downloading example.invalid/missing v1.0.0\ncompiler/thing/thing.go:3:8: mkdir " +
		"/opt/adamic-block/gomodcache/cache/download/example.invalid: read-only file system\n"
	ran := runCommand(repository.Root, map[string]string{}, doorTools(false, 1, said), fastCheckDarwinVetCommand,
		"--sha", "HEAD")
	if ran.exitCode != 2 || strings.Count(ran.standardError, "\n") != 1 ||
		!strings.HasPrefix(ran.standardError, "fast check couldn't run: go vet of the darwin build (GOOS=darwin "+
			"GOARCH=arm64 CGO_ENABLED=0 GOPROXY=off) exited 1 with no diagnostic") ||
		!secondsLine.MatchString(ran.standardOutput) {
		test.Errorf("fast-check-darwin-vet exited %d, printed %q, said %q, want 2 with its seconds and one line",
			ran.exitCode, ran.standardOutput, ran.standardError)
	}
	clean := runCommand(repository.Root, map[string]string{}, doorTools(false, 0, ""), fastCheckDarwinVetCommand)
	if clean.exitCode != 0 || clean.standardError != "" || !secondsLine.MatchString(clean.standardOutput) {
		test.Errorf("a clean vet exited %d, printed %q, said %q, want 0 with its seconds alone", clean.exitCode,
			clean.standardOutput, clean.standardError)
	}
}
