package native

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// programCommand is exec.CommandContext for a program a test runs, in directory unless it is "". A bare name is a tool
// (node, clang): the program toolchain resolves it to, under toolchain's environment, with PWD set to directory as exec
// would set it for a command with no environment of its own. A path is a binary a test built, run as itself. A tool
// toolchain can't resolve fails as the command starts, with Path's error.
func programCommand(callerContext context.Context, directory, name string, arguments ...string) *exec.Cmd {
	if strings.ContainsRune(name, '/') {
		command := exec.CommandContext(callerContext, name, arguments...)
		command.Dir = directory
		return command
	}
	path, pathError := toolchain.Path(name)
	if pathError != nil {
		command := exec.CommandContext(callerContext, name, arguments...)
		command.Err = pathError
		return command
	}
	command := exec.CommandContext(callerContext, path, arguments...)
	command.Env = toolchain.Environment()
	if directory != "" {
		absolute, absolutePathError := filepath.Abs(directory)
		if absolutePathError != nil {
			command.Err = absolutePathError
			return command
		}
		command.Dir = directory
		command.Env = append(command.Env, "PWD="+absolute)
	}
	return command
}
