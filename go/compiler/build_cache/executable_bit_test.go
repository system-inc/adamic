package build_cache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// A file only its group and others may execute (0654) is not executable as git records it: git's index takes the
// owner's bit alone, so every value build_cache gives the file's executable bit says false, as its index entry does
// (#kp7mx3z). Checked against git itself, as cohere's git_tree checks its rule. The hashed side of gitValue is the one
// that read any bit before, so a clean file and the same file edited valued its mode two ways.
// Mutant: executableAsGit reading info.Mode()&0o111, so gitValue says true where git says 100644.
// Not parallel: repositories is the process's.
func TestAGroupExecutableFileIsValuedAsGitRecordsIt(test *testing.T) {
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	write(test, root, "group.sh", "echo group\n")
	write(test, root, "owner.sh", "echo owner\n")
	for name, mode := range map[string]os.FileMode{"group.sh": 0o654, "owner.sh": 0o744} {
		if changeModeError := os.Chmod(filepath.Join(root, name), mode); changeModeError != nil {
			test.Fatal(changeModeError)
		}
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "modes")
	listed := gitOutput(test, root, "ls-files", "-s")
	// Edited after the commit, keeping their modes, so git calls them dirty and gitValue hashes them, the side that
	// read any bit before, whatever the clock.
	write(test, root, "group.sh", "echo group edited\n")
	write(test, root, "owner.sh", "echo owner edited\n")
	forgetTracked()
	test.Cleanup(forgetTracked)
	for name, want := range map[string]bool{"group.sh": false, "owner.sh": true} {
		mode := "100644"
		if want {
			mode = "100755"
		}
		if !lineHas(listed, mode, name) {
			test.Fatalf("git doesn't record %s as %s, so this test's premise is wrong:\n%s", name, mode, listed)
		}
		path := filepath.Join(root, name)
		info, statError := os.Stat(path)
		if statError != nil {
			test.Fatal(statError)
		}
		if _, _, clean := cleanObject(root, path, info); clean {
			test.Fatalf("%s, edited, was taken as clean, so the hashed side isn't what's tested", name)
		}
		got, gitValueError := gitValue(root, path, info)
		if gitValueError != nil {
			test.Fatal(gitValueError)
		}
		if !strings.HasPrefix(got, map[bool]string{true: "true ", false: "false "}[want]) {
			test.Errorf("gitValue of %s (git records %s) is %q", name, mode, got)
		}
		if got, want := existence(path), map[bool]string{true: "file true", false: "file false"}[want]; got != want {
			test.Errorf("existence of %s (git records %s) is %q, want %q", name, mode, got, want)
		}
	}
	// A product's digest reads the same rule: 0654 and 0644 digest alike, and 0744 apart.
	digest := func(mode os.FileMode) string {
		test.Helper()
		directory := filepath.Join(test.TempDir(), "product")
		write(test, directory, "run.sh", "echo run\n")
		// Not WriteProgram: the digest reads its mode, and nothing runs it
		if changeModeError := os.Chmod(filepath.Join(directory, "run.sh"), mode); changeModeError != nil {
			test.Fatal(changeModeError)
		}
		value, productDigestError := productDigest(directory)
		if productDigestError != nil {
			test.Fatal(productDigestError)
		}
		return value
	}
	if plain, group, owner := digest(0o644), digest(0o654), digest(0o744); plain != group || plain == owner {
		test.Errorf(
			"product digests: 0644 %s, 0654 %s, 0744 %s; want 0654 equal to 0644 and 0744 apart",
			plain,
			group,
			owner,
		)
	}
}

func gitOutput(test *testing.T, directory string, arguments ...string) string {
	test.Helper()
	command := toolchain.GitCommand(append([]string{"-C", directory}, arguments...)...)
	output, outputError := command.Output()
	if outputError != nil {
		test.Fatalf("git %v: %v", arguments, outputError)
	}
	return string(output)
}

func lineHas(listing, mode, name string) bool {
	for _, line := range strings.Split(listing, "\n") {
		if strings.HasPrefix(line, mode+" ") && strings.HasSuffix(line, "\t"+name) {
			return true
		}
	}
	return false
}
