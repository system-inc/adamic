package darwin

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// The door's pieces run go through the GoList they are handed, so these tests hand one that answers as the real go
// answered over the same trees, its words copied from DarwinVet's recordings (testdata/tool_runs, J-htr7txs), and
// never start go. Each stand-in also holds the door to its build: a run asked without `GOPROXY=off`, or in another
// build, fails the test.

// doorVetArguments are the arguments the door's vet hands go over a darwin tree whose leg builds compiler/thing.
var doorVetArguments = []string{"vet", "-json", "./go/internal/apple/...", "./compiler/thing"}

// standInGo is a GoList that checks each run is asked in the door's build and answers it with answer, and runs, how
// many runs it has answered.
func standInGo(
	test *testing.T,
	answer func(arguments []string) (string, int, string, error),
) (list GoList, runs func() int) {
	answered := 0
	list = func(arguments []string, variables map[string]string) (string, int, string, error) {
		answered++
		for name, value := range map[string]string{
			"GOOS": "darwin", "GOARCH": "arm64", "CGO_ENABLED": "0", "GOPROXY": "off",
		} {
			if variables[name] != value {
				test.Errorf("go %s ran with %s=%q, want %q", strings.Join(arguments, " "), name, variables[name], value)
			}
		}
		return answer(arguments)
	}
	return list, func() int { return answered }
}

// answeredVet is a stand-in go vet that checks it was asked doorVetArguments and answers with what go said.
func answeredVet(test *testing.T, exitCode int, said string) func([]string) (string, int, string, error) {
	return func(arguments []string) (string, int, string, error) {
		if !slices.Equal(arguments, doorVetArguments) {
			test.Errorf("go was asked %q, want %q", arguments, doorVetArguments)
		}
		return "{}\n", exitCode, said, nil
	}
}

// The door's vet of a darwin-only test calling a function that no longer exists names the call where it is, the
// line DarwinVet's Failure says, and is no error: the vet judged the change. Mutants: `GOPROXY=off` left out of the
// door's build, and the stand-in refuses the run; the vet: lines dropped from vetDiagnostics, and the door reads a
// vet that judged as one that couldn't.
func TestTheDoorsVetNamesADarwinOnlyCallToNothing(test *testing.T) {
	test.Parallel()
	made := darwinTree(test, map[string]string{witnessPath: undefinedCall("apple")})
	// What go said in TestADarwinOnlyTestCallingAnUndefinedFunctionIsRed's recording.
	said := "# example.com/standin/internal/apple\n# [example.com/standin/internal/apple]\n" +
		"vet: go/internal/apple/witness_test.go:5:18: undefined: missingOptions\n"
	list, runs := standInGo(test, answeredVet(test, 1, said))
	problems, vetError := FastCheckVet(made.Root, "HEAD", list)
	if vetError != nil {
		test.Fatal(vetError)
	}
	want := []string{witnessPath + ":5:18: undefined: missingOptions"}
	if !slices.Equal(problems, want) || runs() != 1 {
		test.Errorf("the door's vet found %q in %d runs, want %q in 1", problems, runs(), want)
	}
}

// A module this machine's cache doesn't hold is go's own setup failure: the door's vet judged nothing, so it is an
// error naming the build, never a problem of the change's. Mutant: a failure with no diagnostic read as passing, and
// no error comes back.
func TestTheDoorsVetCouldntJudgeAModuleTheCacheLacks(test *testing.T) {
	test.Parallel()
	made := moduleTree(test)
	// What go said in TestAModuleTheCacheLacksIsRefusedInEitherFlavor's recording.
	said := "go: downloading example.invalid/missing v1.0.0\ncompiler/thing/thing.go:3:8: mkdir " +
		"/opt/adamic-block/gomodcache/cache/download/example.invalid: read-only file system\n"
	list, _ := standInGo(test, answeredVet(test, 1, said))
	problems, vetError := FastCheckVet(made.Root, "HEAD", list)
	if vetError == nil || len(problems) != 0 {
		test.Fatalf("the door's vet found %q with error %v, want nothing and an error", problems, vetError)
	}
	for _, words := range []string{
		"(GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 GOPROXY=off) exited 1",
		"failed before it judged the change",
		"example.invalid/missing",
	} {
		if !strings.Contains(vetError.Error(), words) {
			test.Errorf("the error says %q, want it to say %q", vetError, words)
		}
	}
}

// A vet that passes finds nothing, and one whose go can't be run, or whose checkout is at another commit than the one
// it was asked about, is an error, the latter before go is asked anything, since go vet reads the checkout's files.
// Mutant: the checkout's commit left unread, and the vet runs over another commit's files.
func TestTheDoorsVetJudgesOnlyTheCommitItsCheckoutHolds(test *testing.T) {
	test.Parallel()
	made := darwinTree(test, nil)
	first := made.Git("rev-parse", "HEAD")
	clean, cleanRuns := standInGo(test, answeredVet(test, 0, ""))
	problems, vetError := FastCheckVet(made.Root, first, clean)
	if vetError != nil || len(problems) != 0 || cleanRuns() != 1 {
		test.Errorf("a clean vet found %q with error %v in %d runs, want nothing in 1", problems, vetError,
			cleanRuns())
	}
	absent, _ := standInGo(test, func([]string) (string, int, string, error) {
		return "", -1, "", errors.New("go isn't on the path")
	})
	_, vetError = FastCheckVet(made.Root, first, absent)
	if vetError == nil || !strings.Contains(vetError.Error(), "didn't run: go isn't on the path") {
		test.Errorf("a go that can't be run answered %v, want an error saying so", vetError)
	}
	made.Commit(map[string]string{"go/internal/apple/apple.go": "package apple\n\nconst moved = 1\n"})
	elsewhere, elsewhereRuns := standInGo(test, answeredVet(test, 0, ""))
	_, vetError = FastCheckVet(made.Root, first, elsewhere)
	if vetError == nil || !strings.Contains(vetError.Error(), "is checked out at") || elsewhereRuns() != 0 {
		test.Errorf("a checkout at another commit answered %v after %d runs, want an error before any", vetError,
			elsewhereRuns())
	}
}

// The darwin vet's inputs are met by a path at or below a directory of the darwin build's closure, by a darwin-only
// file outside it, by a root module file, and by a path the change deletes, and never by a path outside all of them;
// a closure that can't be listed meets every change, so a listing's failure never waives the vet. Mutants: the
// darwin-only files dropped, and go/performance/apple's file reads as unmet; the base side of a change dropped, and a
// deleted leg file reads as unmet; a failed listing read as meeting nothing.
func TestTheDarwinVetsInputsAreMetOnlyByWhatTheDarwinBuildReads(test *testing.T) {
	test.Parallel()
	made := darwinTree(test, map[string]string{
		"go/performance/apple/run_darwin.go": "package apple\n",
		"docs/guide.md":                      "a guide\n",
		"other/other.go":                     "package other\n",
	})
	candidate := made.Git("rev-parse", "HEAD")
	change := gate.Change{Base: candidate, Candidate: candidate, Repository: made.Root}
	listed, _ := standInGo(test, func(arguments []string) (string, int, string, error) {
		want := []string{"list", "-deps", "-test", "-f", "{{.Dir}}", "./go/internal/apple/...", "./compiler/thing",
			"./go/performance/apple"}
		if !slices.Equal(arguments, want) {
			test.Errorf("go was asked %q, want %q", arguments, want)
		}
		return filepath.Join(made.Root, "go", "internal", "apple") +
			"\n" +
			filepath.Join(made.Root, "compiler", "thing") +
			"\n/usr/local/go/src/fmt\n", 0, "", nil
	})
	for _, example := range []struct {
		changed gate.ChangedPath
		met     bool
	}{
		{changed: gate.ChangedPath{CandidatePath: "go/internal/apple/apple.go"}, met: true},
		{changed: gate.ChangedPath{CandidatePath: "compiler/thing/thing.go"}, met: true},
		{changed: gate.ChangedPath{CandidatePath: "go/performance/apple/run_darwin.go"}, met: true},
		{changed: gate.ChangedPath{CandidatePath: "go.sum"}, met: true},
		{changed: gate.ChangedPath{BasePath: "go/internal/apple/gone.go"}, met: true},
		{changed: gate.ChangedPath{CandidatePath: "docs/guide.md"}, met: false},
		{changed: gate.ChangedPath{CandidatePath: "other/other.go"}, met: false},
		{changed: gate.ChangedPath{CandidatePath: "internal/applesauce/sauce.go"}, met: false},
	} {
		if met := VetInputsMet(made.Root, change, []gate.ChangedPath{example.changed}, listed); met != example.met {
			test.Errorf("%+v: met %t, want %t", example.changed, met, example.met)
		}
	}
	failing, _ := standInGo(test, func([]string) (string, int, string, error) {
		return "", 1, "go: example.invalid/missing@v1.0.0: module lookup disabled by GOPROXY=off\n", nil
	})
	if !VetInputsMet(made.Root, change, []gate.ChangedPath{{CandidatePath: "docs/guide.md"}}, failing) {
		test.Errorf("a closure that couldn't be listed met nothing, want it to meet every change")
	}
}
