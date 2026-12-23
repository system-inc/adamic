package setup

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// typescriptSourceBox is a job's scratch, the image's TypeScript source and a tree to run in.
type typescriptSourceBox struct {
	tree, scratch, source, script string
}

// newTypescriptSourceBox lays a source of two files, so a copy can hold one of them alone.
func newTypescriptSourceBox(test *testing.T) typescriptSourceBox {
	test.Helper()
	script, absolutePathError := filepath.Abs("sandboxed-job.sh")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := test.TempDir()
	box := typescriptSourceBox{
		tree:    filepath.Join(directory, "tree"),
		scratch: filepath.Join(directory, "scratch"),
		source:  filepath.Join(directory, "image", "typescript"),
		script:  script,
	}
	for _, made := range []string{box.tree, box.scratch} {
		if createDirectoryError := os.MkdirAll(made, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
	}
	box.lay(test, box.source)
	// Read-only as the image's is, and so is each copy, until the test's directory is removed.
	writable(test, box.source, false)
	test.Cleanup(func() {
		entries, readDirectoryError := os.ReadDir(box.scratch)
		if readDirectoryError != nil {
			test.Fatal(readDirectoryError)
		}
		writable(test, box.source, true)
		for _, entry := range entries {
			if entry.IsDir() {
				writable(test, filepath.Join(box.scratch, entry.Name()), true)
			}
		}
	})
	return box
}

// writable makes directory one its owner can write in, or one nobody can.
func writable(test *testing.T, directory string, can bool) {
	test.Helper()
	mode := os.FileMode(0o555)
	if can {
		mode = 0o755
	}
	if changeModeError := os.Chmod(directory, mode); changeModeError != nil {
		test.Fatal(changeModeError)
	}
}

// copy is where the job's own copy goes.
func (box typescriptSourceBox) copy() string { return filepath.Join(box.scratch, "typescript-source") }

// lay writes the source's two files under directory.
func (box typescriptSourceBox) lay(test *testing.T, directory string) {
	test.Helper()
	if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	for _, name := range []string{"first", "second"} {
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(name), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
}

// copying is how the cp of a shell that asks for the source behaves.
type copying string

const (
	// wholeCopy is the machine's own cp.
	wholeCopy copying = "Whole"
	// cutOffCopy ends with one of the two files written, and the shell with it.
	cutOffCopy copying = "CutOff"
	// waitingCopy copies once two shells have asked, and says in the scratch that it did.
	waitingCopy copying = "Waiting"
)

// call runs sandboxed_typescript_source in a shell of its own that names source, as a mutant's row does, in the job
// that started at started, its cp behaving as copied says. It answers what the shell said and whether the call passed,
// naming the copy. All the shell runs is written here, so the build floor can read it
// (go/command/steward/unit_key/wide_packages).
func (box typescriptSourceBox) call(test *testing.T, copied copying, source, started string) (string, bool) {
	test.Helper()
	command := toolchain.Command("bash", "-c", `. "$SANDBOXED_JOB_SCRIPT" || exit 1
case "$COPYING" in
	CutOff) cp() { mkdir -p "$3" && command cp "$2/first" "$3/first"; exit 9; } ;;
	Waiting)
		echo > "$LOOM_JOB_SCRATCH/asked-$$"
		cp() {
			echo > "$LOOM_JOB_SCRATCH/copied-$$"
			for ((tries = 0; tries < 1000; tries++)); do
				[ "$(ls "$LOOM_JOB_SCRATCH" | grep -c '^asked-')" = 2 ] && break
				sleep 0.01
			done
			sleep 0.3
			command cp "$@"
		}
		;;
esac
sandboxed_typescript_source || exit 1
echo "named=$ADAMIC_TYPESCRIPT_SOURCE"
`)
	if command.Err != nil {
		test.Fatal(command.Err)
	}
	command.Dir = box.tree
	environment := command.Env
	if environment == nil {
		environment = os.Environ()
	}
	kept := make([]string, 0, len(environment)+6)
	for _, variable := range environment {
		switch name, _, _ := strings.Cut(variable, "="); name {
		case "TMPDIR", "LOOM_JOB_SCRATCH", "LOOM_JOB_STARTED", "ADAMIC_TYPESCRIPT_SOURCE", "ADAMIC_BUILD_CACHE_DIR":
		default:
			kept = append(kept, variable)
		}
	}
	command.Env = append(kept, "SANDBOXED_JOB_SCRIPT="+box.script, "TMPDIR="+filepath.Join(box.scratch, "tmp"),
		"LOOM_JOB_SCRATCH="+box.scratch, "LOOM_JOB_STARTED="+started, "ADAMIC_TYPESCRIPT_SOURCE="+source,
		"COPYING="+string(copied))
	output, combinedOutputError := command.CombinedOutput()
	said := string(output)
	return said, combinedOutputError == nil && strings.Contains(said, "named="+box.copy()+"\n")
}

// holds are the names in the job's copy.
func (box typescriptSourceBox) holds(test *testing.T) string {
	test.Helper()
	entries, readDirectoryError := os.ReadDir(box.copy())
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return strings.Join(names, " ")
}

// Two commands of one job each ask for the TypeScript source, each in a shell that names the image's, as the rows of
// one declaration do in a merge's Mutants step. The second uses the copy the first made: a file put in it between the
// two is still there. The source is read-only, as the image's is, so its copy is too. Mutants: any copy already there
// refused, and the second command stops; the copy made in a directory of its own, which a read-only one can't leave.
func TestSandboxedTypescriptSourceIsCopiedOnceAJob(test *testing.T) {
	test.Parallel()
	box := newTypescriptSourceBox(test)
	if said, passed := box.call(test, wholeCopy, box.source, "1"); !passed {
		test.Fatalf("the first command got no copy:\n%s", said)
	}
	writable(test, box.copy(), true)
	if writeError := os.WriteFile(filepath.Join(box.copy(), "between"), nil, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	said, passed := box.call(test, wholeCopy, box.source, "1")
	if !passed || strings.Contains(said, "source copied in") {
		test.Fatalf("the second command didn't use the first's copy:\n%s", said)
	}
	if held := box.holds(test); held != "between first second" {
		test.Errorf("the copy holds %q, want the first command's, with the file put in it", held)
	}
}

// Commands that ask at once share one copy: the first waits inside its cp until the other has asked, and the other
// waits for it, so the source is copied once and no copy nobody uses is left. Mutant: the lock not taken, and both
// copy.
func TestSandboxedTypescriptSourceIsCopiedOnceForTwoAtOnce(test *testing.T) {
	test.Parallel()
	box := newTypescriptSourceBox(test)
	said, passed := [2]string{}, [2]bool{}
	var group sync.WaitGroup
	for asker := range said {
		group.Go(func() { said[asker], passed[asker] = box.call(test, waitingCopy, box.source, "1") })
	}
	group.Wait()
	if !passed[0] || !passed[1] {
		test.Fatalf("want both commands given the copy, got:\n%s\nand:\n%s", said[0], said[1])
	}
	for pattern, want := range map[string]int{"asked-*": 2, "copied-*": 1, "typescript-source.partial.*": 0} {
		found, globError := filepath.Glob(filepath.Join(box.scratch, pattern))
		if globError != nil || len(found) != want {
			test.Errorf("the scratch holds %q (%v), want %d of %s", found, globError, want, pattern)
		}
	}
	if held := box.holds(test); held != "first second" {
		test.Errorf("the copy holds %q, want both files", held)
	}
}

// A copy cut off halfway is never used: the shell ends inside cp, with one of the two files written, and the next
// command makes a whole one. Mutant: the copy made in its own place and marked before it's filled, and the next command
// takes the half.
func TestSandboxedTypescriptSourceNeverUsesAHalfCopy(test *testing.T) {
	test.Parallel()
	box := newTypescriptSourceBox(test)
	if said, passed := box.call(test, cutOffCopy, box.source, "1"); passed {
		test.Fatalf("the command cut off inside its copy says it passed:\n%s", said)
	}
	if said, passed := box.call(test, wholeCopy, box.source, "1"); !passed {
		test.Fatalf("the command after the one cut off got no copy:\n%s", said)
	}
	if held := box.holds(test); held != "first second" {
		test.Errorf("the copy holds %q, want both files", held)
	}
}

// A directory at the copy's place that isn't this job's whole copy of this source is refused and left as it is: one
// this script never made, one put where the job's own was, the copy of another source, and another job's. Mutants:
// the mark unread, and each is used; any mark read as this directory's, and one put where the job's own was is used.
func TestSandboxedTypescriptSourceRefusesACopyThatIsntTheJobs(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name string
		// before puts the copy there, and answers the source and the job's start the refused command names.
		before func(test *testing.T, box typescriptSourceBox) (source, started string)
	}{
		{"one this script never made", func(test *testing.T, box typescriptSourceBox) (string, string) {
			test.Helper()
			box.lay(test, box.copy())
			return box.source, "1"
		}},
		{"one put where the job's own was", func(test *testing.T, box typescriptSourceBox) (string, string) {
			test.Helper()
			if said, passed := box.call(test, wholeCopy, box.source, "1"); !passed {
				test.Fatalf("the job got no copy:\n%s", said)
			}
			if renameError := os.Rename(box.copy(), box.copy()+"-moved"); renameError != nil {
				test.Fatal(renameError)
			}
			box.lay(test, box.copy())
			return box.source, "1"
		}},
		{"the copy of another source", func(test *testing.T, box typescriptSourceBox) (string, string) {
			test.Helper()
			if said, passed := box.call(test, wholeCopy, box.source, "1"); !passed {
				test.Fatalf("the job got no copy:\n%s", said)
			}
			other := box.source + "-other"
			box.lay(test, other)
			return other, "1"
		}},
		{"another job's", func(test *testing.T, box typescriptSourceBox) (string, string) {
			test.Helper()
			if said, passed := box.call(test, wholeCopy, box.source, "1"); !passed {
				test.Fatalf("the job got no copy:\n%s", said)
			}
			return box.source, "2"
		}},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			box := newTypescriptSourceBox(test)
			source, started := testCase.before(test, box)
			said, passed := box.call(test, wholeCopy, source, started)
			if passed || !strings.Contains(said, "isn't a whole copy of "+source+" this job made") {
				test.Errorf("want the copy refused, got:\n%s", said)
			}
			if held := box.holds(test); held != "first second" {
				test.Errorf("the refused copy holds %q, want it left as it was", held)
			}
		})
	}
}
