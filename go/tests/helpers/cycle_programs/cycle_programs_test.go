package cycle_programs

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate/executors"
)

const repository = "../../../.."

// onDisk are the files of the tree at root that could be programs, by a walk of the disk that knows List's exclusions
// and nothing else of it: every .a file, and every .ts and .tsx file below a fixture folder.
func onDisk(test *testing.T, root string) []string {
	test.Helper()
	var found []string
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(at string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, at)
		if relativePathError != nil {
			return relativePathError
		}
		name := filepath.ToSlash(relative)
		if entry.IsDir() {
			if entry.Name() == ".git" || name == "libraries/cohere" || name == "go/tests/oracle/testdata/bind_runtime" {
				return filepath.SkipDir
			}
			return nil
		}
		isFixture := strings.HasPrefix(name, "go/tests/oracle/testdata/") ||
			strings.HasPrefix(name, "go/compiler/lower/testdata/") ||
			strings.HasPrefix(name, "go/tests/typescript/fixtures/cycles/")
		isTypeScript := strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".tsx")
		if name != tooLarge && (strings.HasSuffix(name, ".a") || isFixture && isTypeScript) {
			found = append(found, name)
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	slices.Sort(found)
	return found
}

// without are the names of all that others doesn't hold, both sorted, the first few of them.
func without(all, others []string) []string {
	missing := slices.DeleteFunc(slices.Clone(all), func(name string) bool {
		_, held := slices.BinarySearch(others, name)
		return held
	})
	return missing[:min(len(missing), 10)]
}

// No program is in the tree and compared by nobody: a walk of the disk finds the very programs List hands out. One git
// doesn't track yet is named here too, on a person's machine. The count holds the walk to this tree's root: a wrong
// root would find few or none. Mutants: a fixture folder missing from List; the walk below another folder.
func TestEveryProgramOfTheTreeIsListed(test *testing.T) {
	test.Parallel()
	listed, listError := List(repository)
	if listError != nil {
		test.Fatal(listError)
	}
	found := onDisk(test, repository)
	if len(found) < 7000 {
		test.Fatalf("the walk found %d programs, so it isn't at the tree's root", len(found))
	}
	if missing := without(found, listed); len(missing) > 0 {
		test.Errorf("in the tree and compared by nobody: %q. Track them with git add, or mend isProgram", missing)
	}
	if missing := without(listed, found); len(missing) > 0 {
		test.Errorf("listed and not in the tree: %q", missing)
	}
}

// unheld are the programs whose content no line of policy holds for go/compiler/lower: none of its reads lines matches
// it, and it doesn't lie below lower's own folder, all of which is lower's.
func unheld(programs []string, policy string) []string {
	var globs []string
	for line := range strings.Lines(policy) {
		// A line of four words holds names, not content.
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "reads" && fields[1] == "go/compiler/lower" {
			globs = append(globs, fields[2])
		}
	}
	return slices.DeleteFunc(slices.Clone(programs), func(program string) bool {
		return strings.HasPrefix(program, "go/compiler/lower/") ||
			slices.ContainsFunc(globs, func(glob string) bool { return executors.Match(glob, program) })
	})
}

// A program lower compares is one its key holds, so an edit to it reruns lower: today's programs, and one of each
// ending in each fixture folder, whether or not the tree has such a one. Mutant: lower's line for the oracle's
// TypeScript fixtures without the .tsx ones.
func TestLowersKeyHoldsEveryProgram(test *testing.T) {
	test.Parallel()
	listed, listError := List(repository)
	if listError != nil {
		test.Fatal(listError)
	}
	for _, folder := range fixtureFolders {
		for _, ending := range []string{".a", ".ts", ".tsx"} {
			listed = append(listed, folder+"deep/planted"+ending)
		}
	}
	// Reads: go/command/steward/policy/executors.txt
	policy, readError := os.ReadFile(filepath.Join(repository, "go/command/steward/policy/executors.txt"))
	if readError != nil {
		test.Fatal(readError)
	}
	if missing := unheld(listed, string(policy)); len(missing) > 0 {
		test.Errorf("go/compiler/lower's key holds no line for %q, so an edit to one wouldn't rerun it", missing)
	}
}

func TestUnheldIsWhatNoLineOfLowersMatches(test *testing.T) {
	test.Parallel()
	const policy = "reads go/compiler/lower *.a\nreads go/compiler/lower deep/* paths\nreads go/tests/oracle deep/*\n"
	programs := []string{"far/one.a", "go/compiler/lower/testdata/two.ts", "deep/three.ts"}
	if got := unheld(programs, policy); !slices.Equal(got, []string{"deep/three.ts"}) {
		test.Errorf("the programs no line holds are %q, want deep/three.ts alone", got)
	}
}

// The endings and folders that make a file a program, among them ones the tree has no file for today. Mutants: .tsx
// files left out; a folder that holds no TypeScript yet left out.
func TestAProgramIsKnownByItsEndingAndItsFolder(test *testing.T) {
	test.Parallel()
	for name, want := range map[string]bool{
		"anywhere/deep/one.a":                           true,
		"go/tests/oracle/testdata/two.ts":               true,
		"go/compiler/lower/testdata/deep/three.tsx":     true,
		"go/tests/typescript/fixtures/cycles/four.ts":   true,
		"go/performance/five.ts":                        false,
		"go/tests/oracle/testdata/six.json":             false,
		"go/tests/oracle/testdata/bind_runtime/seven.a": false,
		tooLarge: false,
		"go/tests/typescript/fixtures/cycles_elsewhere/a.ts": false,
	} {
		if got := isProgram(name); got != want {
			test.Errorf("%s is a program: %t, want %t", name, got, want)
		}
	}
}
