package type_aware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	_ "github.com/system-inc/adamic/internal/compiler_job_server"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

const typeAwareChildLimit = 90 * time.Second

var typeAwareCommandGroups sync.Map

// A fresh Unix process group includes the command's compiler descendants. This
// works on macOS and Linux without an external timeout program or /proc.
//
// No WaitDelay: exec reads a buffered stream to its end, where one closed the reads a second after the child exited and
// failed a build or probe that had finished but was slow to drain under load (#n3gk22h's shape). The commands
// typeAwareRunCommandContext runs aren't child_guard.Capture's, which has no Started: typeAwareDeadline's cooked kills
// the groups it registers before it exits the process, and a group it couldn't register would outlive the exit. go and
// stage 0 wait for the compilers they start before they exit, so nothing holds a pipe after them, and the unit's
// ceiling ends a wait on one that did.
func typeAwareContextCommand(callerContext context.Context, name string, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(callerContext, name, arguments...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		if command.Process == nil {
			return os.ErrProcessDone
		}
		killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(killError, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return killError
	}
	return command
}

// typeAwareCommandWithOutput is an unstarted copy of original, with every field typeAwareRunCommandContext reads, that
// writes its output to stdout and stderr, so a caller's command comes back from a run as it was handed over.
func typeAwareCommandWithOutput(original *exec.Cmd, stdout, stderr io.Writer) *exec.Cmd {
	return &exec.Cmd{
		Path:        original.Path,
		Args:        append([]string(nil), original.Args...),
		Env:         original.Env,
		Dir:         original.Dir,
		Stdin:       original.Stdin,
		Stdout:      stdout,
		Stderr:      stderr,
		ExtraFiles:  original.ExtraFiles,
		SysProcAttr: original.SysProcAttr,
		Err:         original.Err,
	}
}

func typeAwareRunCommand(original *exec.Cmd) error {
	timeoutContext, cancel := context.WithTimeout(context.Background(), typeAwareChildLimit)
	defer cancel()
	return typeAwareRunCommandContext(timeoutContext, original)
}

// Build-cache misses belong to shared setup; the outer unit limit bounds them.
func typeAwareRunBuildCommand(original *exec.Cmd) error {
	return typeAwareRunCommandContext(context.Background(), original)
}

func typeAwareRunCommandContext(callerContext context.Context, original *exec.Cmd) error {
	command := typeAwareContextCommand(callerContext, original.Path, original.Args[1:]...)
	command.Args = append([]string(nil), original.Args...)
	command.Dir, command.Env = original.Dir, original.Env
	command.Stdin, command.Stdout, command.Stderr = original.Stdin, original.Stdout, original.Stderr
	command.ExtraFiles = original.ExtraFiles
	if original.SysProcAttr != nil {
		attributes := *original.SysProcAttr
		attributes.Setpgid, attributes.Pgid = true, 0
		command.SysProcAttr = &attributes
	}
	if startError := command.Start(); startError != nil {
		return startError
	}
	pid := command.Process.Pid
	typeAwareCommandGroups.Store(pid, struct{}{})
	defer typeAwareCommandGroups.Delete(pid)
	return command.Wait()
}
func typeAwareKillCommandGroups() {
	typeAwareCommandGroups.Range(func(key, _ any) bool {
		pid, isPid := key.(int)
		if !isPid {
			// Invariant: typeAwareRunCommandContext is the only writer of typeAwareCommandGroups, and its keys are the
			// pids of the children it started.
			panic(fmt.Sprintf("typeAwareCommandGroups holds a %T key, not a pid", key))
		}
		// A group already gone answers `ESRCH`: its command finished between the deadline and this kill.
		if killError := syscall.Kill(-pid, syscall.SIGKILL); killError != nil && !errors.Is(killError, syscall.ESRCH) {
			// Ignored: the process exits next with status 1, and stdout, where the deadline's own line went, is the
			// only place left to say which group outlived it.
			fmt.Fprintf(os.Stdout, "unit deadline: process group %d not killed: %v\n", pid, killError)
		}
		return true
	})
}

// BuildTsGo creates clang internally. Running that API in a child test binary
// gives the unchanged production build pipeline the same cancellable group.
func typeAwareNativeBuild(source, output, archive string, sanitize bool) error {
	directory, temporaryDirectoryError := os.MkdirTemp(productDirectory, "native-command-")
	if temporaryDirectoryError != nil {
		return temporaryDirectoryError
	}
	// Ignored: the directory is under productDirectory, which TestMain removes whole and fails the run if it can't.
	defer os.RemoveAll(directory)
	request := typeAwareNativeRequest{source, output, archive, sanitize}
	data, encodeError := json.Marshal(request)
	if encodeError != nil {
		return encodeError
	}
	path := filepath.Join(directory, "request.json")
	if writeError := os.WriteFile(path, data, 0o600); writeError != nil {
		return writeError
	}
	command := exec.Command(os.Args[0], "-test.run=^TestTypeAwareNativeBuildChild$")
	command.Env = append(os.Environ(), "ADAMIC_TYPEAWARE_NATIVE_REQUEST="+path)
	var outputText bytes.Buffer
	command.Stdout, command.Stderr = &outputText, &outputText
	if typeAwareRunBuildCommandError := typeAwareRunBuildCommand(command); typeAwareRunBuildCommandError != nil {
		return fmt.Errorf("native build: %w\n%s", typeAwareRunBuildCommandError, outputText.String())
	}
	return nil
}

type typeAwareNativeRequest struct {
	Source, Output, Archive string
	Sanitize                bool
}

// Not parallel: native build child owns the requested shared product output.
func TestTypeAwareNativeBuildChild(test *testing.T) {
	path := os.Getenv("ADAMIC_TYPEAWARE_NATIVE_REQUEST")
	if path == "" {
		test.Skip("native build subprocess only")
	}
	data, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	var request typeAwareNativeRequest
	if decodeError := json.Unmarshal(data, &request); decodeError != nil {
		test.Fatal(decodeError)
	}
	if buildTsGoError := native.BuildTsGo(
		request.Source,
		request.Output,
		request.Archive,
		native_runtime.Options{Sanitize: request.Sanitize},
	); buildTsGoError != nil {
		test.Fatal(buildTsGoError)
	}
}

// Exercise Cancel itself, rather than only the enclosing unit watchdog. The
// child starts a descendant in its inherited group, as go and clang do.
// Not parallel: parent and descendants share the process group and marker path.
func TestTypeAwareContextKillsCompilerGroup(test *testing.T) {
	mode := os.Getenv("ADAMIC_TYPEAWARE_GROUP_PROBE")
	marker := os.Getenv("ADAMIC_TYPEAWARE_GROUP_MARKER")
	if mode == "marker" {
		time.Sleep(time.Second)
		if writeError := os.WriteFile(marker, []byte("survived"), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		return
	}
	if mode == "leader" {
		command := exec.Command(os.Args[0], "-test.run=^TestTypeAwareContextKillsCompilerGroup$")
		command.Env = append(os.Environ(), "ADAMIC_TYPEAWARE_GROUP_PROBE=marker")
		if runError := command.Run(); runError != nil {
			test.Fatal(runError)
		}
		return
	}
	marker = filepath.Join(test.TempDir(), "marker")
	timeoutContext, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	command := typeAwareContextCommand(timeoutContext, os.Args[0], "-test.run=^TestTypeAwareContextKillsCompilerGroup$")
	command.Env = append(os.Environ(), "ADAMIC_TYPEAWARE_GROUP_PROBE=leader", "ADAMIC_TYPEAWARE_GROUP_MARKER="+marker)
	// Not child_guard.Capture: its own group kill when ctx ends would do Cancel's work and hide a Cancel that kills
	// only the leader. The output is only the failure's message, and only the leader holds the pipe (the marker child's
	// streams are the null device), so with no WaitDelay the read ends when the leader dies.
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError == nil || !errors.Is(timeoutContext.Err(), context.DeadlineExceeded) {
		test.Fatalf("context did not kill leader: %v %s", combinedOutputError, output)
	}
	time.Sleep(time.Second)
	if _, statError := os.Stat(marker); !os.IsNotExist(statError) {
		test.Fatalf("context left compiler descendant alive: %v", statError)
	}
}
