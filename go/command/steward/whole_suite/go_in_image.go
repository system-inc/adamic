package whole_suite

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/closure"
)

// keyScript runs one go command for the key in the image, as the suite's go runs: handed the tree and the block as $1
// and $2 and the runner's Go cache as $3 and $4 (goCacheScript), the go command's arguments after them. Its first
// line on standard output is `tree <path>`, the tree as go reads it, every link followed, then go's own output alone.
var keyScript = fmt.Sprintf(`exec 3>&1 1>&2
cd -P "$1" || exit %[1]d
. "$2/%[2]s" || exit %[1]d
. go/setup/sandboxed-job.sh || exit %[1]d
%[3]sshift 4
printf 'tree %%s\n' "$PWD" >&3
exec go "$@" >&3 3>&-
`, environmentExit, environmentScript, goCacheScript(3, "keys"))

// goInImage is the runner unit_key reads the tree through: git as unit_key's own runner runs it, and go in the image
// the suite runs in (keyScript), with the suite's variables, so go lists the packages the suite's go test builds.
type goInImage struct {
	stepContext *steward.Context
	tree        string
	block       string
	temporary   string
	caches      runnerCaches
}

// run runs name with arguments in directory, unit_key's Runner. The tree go said it read is written as directory
// throughout what go says: the two are one path on a real run, and a replayed run names the tree it was recorded in.
func (image goInImage) run(directory string, name string, arguments ...string) ([]byte, error) {
	if name != "go" {
		return closure.RunCommand(directory, name, arguments...)
	}
	resolved, resolveError := filepath.EvalSymlinks(image.tree)
	if resolveError != nil {
		return nil, resolveError
	}
	if directory != resolved {
		return nil, fmt.Errorf("go was asked to run in %s, and the key runs it in the tree %s alone", directory,
			resolved)
	}
	var output bytes.Buffer
	ran, runError := image.stepContext.RunTool(steward.Tool{
		Name: "bash",
		Arguments: slices.Concat([]string{"-c", keyScript, "adamic-tests-keys", image.tree, image.block},
			image.caches.goCacheArguments(), arguments),
		Variables: suiteVariables(image.temporary),
		// As the suite runs: sandboxed-job.sh's caches go under `TMPDIR`, inside the step's scratch.
		Unset:          []string{jobScratchVariable},
		StandardOutput: &output,
	})
	command := "go " + strings.Join(arguments, " ")
	if runError != nil {
		return nil, fmt.Errorf("bash couldn't run %s in the image: %w", command, runError)
	}
	if ran.ExitCode != 0 {
		return nil, fmt.Errorf("%s exited %d in the image: %s", command, ran.ExitCode, lastLine(ran.Lines()))
	}
	first, said, _ := strings.Cut(output.String(), "\n")
	read, isTree := strings.CutPrefix(first, "tree ")
	if !isTree || read == "" {
		return nil, fmt.Errorf("%s ran in the image and didn't say the tree it read", command)
	}
	return []byte(strings.ReplaceAll(said, read, directory)), nil
}
