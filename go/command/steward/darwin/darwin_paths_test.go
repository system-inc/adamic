package darwin

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/executors"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// These tests read darwinPaths through a GoList that stands in for go, answering what go list would name for the
// fixture's packages, so the digest's lines are checked against git's own objects with no go run. The real go's
// answer is the step's tests' (record_test.go), replayed from its recording.

// standInList is a GoList that answers each of directories, relative to root, as go list's line for it, the
// absolute ones as they are, and the list of what it was asked, which it fills as it is asked.
func standInList(root string, directories []string) (GoList, *[]askedList) {
	asked := &[]askedList{}
	return func(arguments []string, variables map[string]string) (string, int, string, error) {
		*asked = append(*asked, askedList{arguments: arguments, variables: variables})
		var listed strings.Builder
		for _, directory := range directories {
			if !filepath.IsAbs(directory) {
				directory = filepath.Join(root, filepath.FromSlash(directory))
			}
			listed.WriteString(directory + "\n")
		}
		return listed.String(), 0, "", nil
	}, asked
}

// listOnly is a standInList's GoList, for a test that doesn't read what it was asked.
func listOnly(list GoList, _ *[]askedList) GoList {
	return list
}

// digestOfLines is the sha256 of lines, sorted and joined, as darwinPaths is.
func digestOfLines(lines []string) string {
	sorted := slices.Sorted(slices.Values(lines))
	sum := sha256.Sum256([]byte(strings.Join(sorted, "")))
	return hex.EncodeToString(sum[:])
}

// darwinPaths names each input by its object, in run.py's lines, so a record either writes matches the other: "dir"
// and the tree object of each directory go list names inside the checkout, a gitlink's commit for one inside a
// submodule, "file" and the blob of each module file, and each darwin entry's mode, object and path. A directory
// outside the checkout, such as the standard library's, drops out. go list is asked for the leg and the compilers the
// map names for it, in the Mac's build. Mutants: the module files left out; the gitlink's directory read as a tree,
// and the digest is refused.
func TestTheDarwinPathsDigestNamesEachInputByItsObject(test *testing.T) {
	test.Parallel()
	made, base := recordsBase(test, map[string]string{
		"go.sum":                  "example.invalid/x v1.0.0 h1:x=\n",
		"examples/apple/window.a": "const window = 1;\n",
		"tools/other/other.go":    "package other\n",
	})
	// A gitlink whose submodule isn't checked out, an empty directory, as a laid tree holds one.
	link := made.Git("rev-parse", "HEAD")
	if makeError := os.MkdirAll(filepath.Join(made.Root, "libraries", "kit"), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	made.Git("update-index", "--add", "--cacheinfo", "160000,"+link+",libraries/kit")
	made.Git("commit", "--quiet", "--message", "a submodule")
	candidate := made.Commit(appleEdit)
	list, asked := standInList(made.Root, []string{
		"go/internal/apple",
		"compiler/thing",
		"libraries/kit/source",
		filepath.Join(test.TempDir(), "go", "src", "fmt"),
	})
	change := gate.Change{Base: base, Candidate: candidate, Repository: made.Root}
	got, digestError := ReadPathsDigest(change, made.Root, list)
	if digestError != nil {
		test.Fatal(digestError)
	}
	blob := func(name string) string { return made.Git("rev-parse", candidate+":"+name) }
	want := digestOfLines([]string{
		"dir compiler/thing " + made.Git("rev-parse", candidate+":compiler/thing") + "\n",
		"dir go/internal/apple " + made.Git("rev-parse", candidate+":go/internal/apple") + "\n",
		"dir libraries/kit " + link + "\n",
		"file go.mod " + blob("go.mod") + "\n",
		"file go.sum " + blob("go.sum") + "\n",
		"100644 " + blob("examples/apple/window.a") + " examples/apple/window.a\n",
		"100644 " + blob("go/internal/apple/apple.go") + " go/internal/apple/apple.go\n",
	})
	if got != want {
		test.Errorf("darwinPaths = %s, want %s", got, want)
	}
	wantArguments := []string{"list", "-deps", "-test", "-f", "{{.Dir}}", legPattern, "./compiler/thing"}
	if len(*asked) != 1 || !slices.Equal((*asked)[0].arguments, wantArguments) {
		test.Fatalf("go was asked %v, want once for %q", *asked, wantArguments)
	}
	for name, value := range map[string]string{
		"GOOS": "darwin", "GOARCH": "arm64", "CGO_ENABLED": "1", "GOFLAGS": "-mod=readonly",
	} {
		if (*asked)[0].variables[name] != value {
			test.Errorf("go list ran with %s=%q, want %q", name, (*asked)[0].variables[name], value)
		}
	}
}

// Anything that keeps darwinPaths from naming the leg's inputs is an error, never a digest: a go list that fails or
// names nothing inside the checkout, a directory it names that the commit doesn't hold, and a base with no rules.
// Mutant: a listing that names nothing inside read as an empty closure, and a digest is answered.
func TestTheDarwinPathsDigestIsRefusedWhenItCantNameTheInputs(test *testing.T) {
	test.Parallel()
	made, base := recordsBase(test, nil)
	candidate := made.Commit(appleEdit)
	untracked := filepath.Join(made.Root, "go", "internal", "apple", "scratch")
	if makeError := os.Mkdir(untracked, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	change := gate.Change{Base: base, Candidate: candidate, Repository: made.Root}
	failing := func([]string, map[string]string) (string, int, string, error) {
		return "", 1, "go: cannot find main module\n", nil
	}
	for _, example := range []struct {
		name string
		list GoList
		says string
	}{
		{
			name: "go list fails",
			list: failing,
			says: "failed in " + made.Root + ", exit 1: go: cannot find main module",
		},
		{
			name: "nothing inside",
			list: listOnly(standInList(made.Root, []string{filepath.Join(test.TempDir(), "elsewhere")})),
			says: "named no directory inside",
		},
		{
			name: "an untracked directory",
			list: listOnly(standInList(made.Root, []string{"go/internal/apple", "go/internal/apple/scratch"})),
			says: "go list names a directory " + candidate + "'s tree doesn't hold",
		},
	} {
		digest, digestError := ReadPathsDigest(change, made.Root, example.list)
		if digestError == nil || !strings.Contains(digestError.Error(), example.says) {
			test.Errorf("%s: darwinPaths = %q, %v, want an error saying %q", example.name, digest, digestError,
				example.says)
		}
	}
	bare := darwinTree(test, nil)
	bareBase := bare.Git("rev-parse", "HEAD")
	ruleless := gate.Change{Base: bareBase, Candidate: bare.Commit(appleEdit), Repository: bare.Root}
	if _, rulesError := ReadPathsDigest(ruleless, bare.Root, failing); rulesError == nil ||
		!strings.Contains(rulesError.Error(), "holds no "+reads_lines.ExecutorsPath) {
		test.Errorf("a base with no rules gave %v, want an error saying it holds none", rulesError)
	}
}

// The .a files a record's aCheck must cover are each darwin blob of the candidate ending .a that the base exempts
// nowhere, sorted: an .a outside the darwin rules, or under the base's exemption, is none, and an exemption the
// candidate adds for itself counts for nothing. Mutants: the exemption read at the candidate; the darwin rule unread,
// and every .a is listed.
func TestTheDarwinAPathsAreEachDarwinProgramTheBaseDoesntExempt(test *testing.T) {
	test.Parallel()
	made, base := recordsBase(test, nil)
	candidate := made.Commit(map[string]string{
		reads_lines.ExecutorsPath:               standinRules + "a-check-exempt examples/apple/window.a\n",
		"examples/apple/window.a":               "const window = 1;\n",
		"examples/apple/exempt/fixture.a":       "not a program\n",
		"go/internal/apple/testdata/program.a":  "const program = 1;\n",
		"go/internal/apple/testdata/readme.txt": "words\n",
		"stage3/probe.a":                        "const probe = 1;\n",
	})
	got, pathsError := ReadAPaths(gate.Change{Base: base, Candidate: candidate, Repository: made.Root})
	want := []string{"examples/apple/window.a", "go/internal/apple/testdata/program.a"}
	if pathsError != nil || !slices.Equal(got, want) {
		test.Errorf("ReadAPaths = %q, %v, want %q", got, pathsError, want)
	}
}

// The base's executor rules give darwin its paths as run.py's executorMap reads them (executors.Parse): a path's
// executor is the first rule whose glob fits it, * spanning directories, so the leg's README is inert's, read first,
// and an exempt program darwin's, and an a-check-exempt line is no rule. Mutants: * stops at /, or the last rule that
// fits is read.
func TestTheDarwinExecutorRulesAreReadInFileOrder(test *testing.T) {
	test.Parallel()
	policy, parseError := executors.Parse([]byte(standinRules + "reads cloud x paths\n# allow: cloud *: why\n"))
	if parseError != nil {
		test.Fatal(parseError)
	}
	for path, want := range map[string]string{
		"go/internal/apple/generate/generate.go": darwinExecutor,
		"go/internal/apple/README.md":            "inert",
		"examples/apple/exempt/fixture.a":        darwinExecutor,
		"stage3/probe.a":                         "a-check",
		"cloud/run.go":                           "",
	} {
		if got := policy.FirstExecutor(path); got != want {
			test.Errorf("FirstExecutor(%s) = %q, want %q", path, got, want)
		}
	}
	if !policy.Names(darwinExecutor) || policy.ExemptedBy("examples/apple/exempt/fixture.a") == "" ||
		policy.ExemptedBy("stage3/probe.a") != "" {
		test.Errorf("the policy %v doesn't name darwin, or exempts the wrong programs", policy)
	}
}
