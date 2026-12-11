package count_products

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// The run helpers here are go/tests/oracle's, as its counts measured with them before they moved (counts_test.go,
// oracle_test.go, input_test.go, parallel_test.go, node_fs_file_test.go and the environment and realpath harnesses),
// without a test: each returns its failure, and what it makes it removes. Oracle keeps its own for its other tests,
// which remember every run for its probe cache (rememberRun) and fail their test where these return an error.

// run is one execution's observable behavior.
type run struct {
	stdout   []byte
	stderr   []byte
	exitCode int
}

// pinnedStack is a command run with an 8 MiB stack, whatever the stack of whoever runs the measure: a fixture that
// recurses until the stack runs out is counted at the depth it reached, which moves with the stack's size (ulimit -s),
// and the table has to be the same on every machine. The shell's ulimit is POSIX's, on Linux and macOS alike; where the
// hard limit won't allow 8 MiB, it fails out loud.
func pinnedStack(name string, arguments ...string) (string, []string) {
	return "/bin/sh", append([]string{"-c", `ulimit -s 8192 && exec "$0" "$@"`, name}, arguments...)
}

// bounded is a command that can't outlive its run: it has a deadline, it runs in a process group of its own, and when
// the deadline passes the whole group is killed, so a fixture that loops, or a child left with nowhere to write, is
// stopped instead of orphaned. A bare name runs the program toolchain.Path finds; one Path can't find fails as it
// starts, with Path's error. It returns the deadline's context and its cancel with the command: its caller runs it with
// child_guard.Capture under the same deadline (captured), so the output is read to its end rather than cut off a fixed
// time after the exit, and cancels the deadline once it's done.
func bounded(name string, arguments ...string) (context.Context, context.CancelFunc, *exec.Cmd) {
	timeoutContext, cancel := context.WithTimeout(context.Background(), time.Minute)
	path, pathError := toolchain.Path(name)
	if pathError != nil {
		path = name
	}
	command := exec.CommandContext(timeoutContext, path, arguments...)
	if pathError != nil {
		command.Err = pathError
	}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		return syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
	}
	return timeoutContext, cancel, command
}

// captured runs command, named name, to its end under ctx and returns what it observed. An exit status is the run's;
// any other failure is captured's.
func captured(callerContext context.Context, name string, command *exec.Cmd) (run, error) {
	stdout, stderr, captureError := child_guard.Capture(callerContext, command)
	var exitError *exec.ExitError
	if captureError != nil && !errors.As(captureError, &exitError) {
		return run{}, fmt.Errorf("running %s: %w", name, captureError)
	}
	return run{stdout: stdout, stderr: stderr, exitCode: command.ProcessState.ExitCode()}, nil
}

// runEnvironment is the whole environment every Plain and Input row runs with, and a ParallelMap row's before its pool
// and sanitizer settings, a fresh slice each time, with temporary, the run's own temporary directory (makeTemporary),
// as its `TMPDIR`. What a counted program reads from its environment decides its counts (node_process_os_namespace.a
// reads ADAMIC_PROCESS_NAMESPACE_MISSING, the runtime ADAMIC_THREADS at parallel.c's start, and node:os's tmpdir reads
// `TMPDIR`, whose spelling and mode move host_watch's, host_watch_file's and stats_fields' mode counts), and a count is
// reused on every box and across landings, so it's a function of its row and never of its host: nothing of the
// process's environment reaches it (adamic-loom's must and ruling on #a4frknq), and both variables are the harness's.
func runEnvironment(temporary string) []string {
	return []string{"PATH=/usr/bin:/bin", "TMPDIR=" + temporary}
}

// temporaryParent and temporaryHexDigits make a counted run's temporary directory's spelling the same length on every
// box, whoever runs it and whatever its own `TMPDIR` is: /tmp is there on Linux and macOS alike, and a name of a fixed
// number of hex digits after it keeps the path a fixture builds under it a fixed length. temporaryMode is /tmp's own,
// sticky and open to all, so an Input row dropped to nobody can still make its directories there.
const (
	temporaryParent    = "/tmp/adamic-count-"
	temporaryHexDigits = 16
	temporaryMode      = os.ModeSticky | 0o777
)

// makeTemporary makes a counted run's temporary directory, temporaryParent and temporaryHexDigits random hex digits, at
// temporaryMode. Its caller removes it.
func makeTemporary() (string, error) {
	var random [temporaryHexDigits / 2]byte
	if _, readError := rand.Read(random[:]); readError != nil {
		return "", readError
	}
	directory := temporaryParent + hex.EncodeToString(random[:])
	if createDirectoryError := os.Mkdir(directory, 0o700); createDirectoryError != nil {
		return "", createDirectoryError
	}
	// Mkdir's mode passes through the umask, and drops the sticky bit; this one is meant whole.
	if changeModeError := os.Chmod(directory, temporaryMode); changeModeError != nil {
		return "", errors.Join(changeModeError, os.Remove(directory))
	}
	return directory, nil
}

// execute runs a command with environment as its whole environment.
func execute(environment []string, name string, arguments ...string) (run, error) {
	timeoutContext, cancel, command := bounded(name, arguments...)
	defer cancel()
	command.Env = environment
	return captured(timeoutContext, name, command)
}

// inputRun is where and as whom one input fixture runs.
type inputRun struct {
	directory string
	arguments []string

	// credential, when not nil, is the user the run is made as: running as root, the file made unreadable would be read
	// anyway, so the run drops to nobody.
	credential *syscall.Credential
}

// executeInput runs a command as an input fixture runs, with environment as its whole environment, its umask 0, so
// 0644 and 0666 create modes differ.
func executeInput(how inputRun, environment []string, name string, arguments ...string) (run, error) {
	path, pathError := toolchain.Path(name)
	if pathError != nil {
		return run{}, pathError
	}
	timeoutContext, cancel, command := bounded(
		"/bin/sh",
		append([]string{"-c", `umask 0; exec "$0" "$@"`, path}, arguments...)...,
	)
	defer cancel()
	command.Dir = how.directory
	command.Env = environment
	command.SysProcAttr.Credential = how.credential
	return captured(timeoutContext, name, command)
}

// executeParallel runs a program that calls the pool with threads workers, environment and the sanitizers' settings
// oracle's parallel runs give, its leak check off: a counted run is measured, never checked for leaks. Nothing of the
// process's own environment reaches it.
func executeParallel(threads string, environment []string, name string, arguments ...string) (run, error) {
	timeoutContext, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	command := exec.CommandContext(timeoutContext, name, arguments...)
	command.Env = append([]string{}, environment...)
	if threads != "" {
		command.Env = append(command.Env, "ADAMIC_THREADS="+threads)
	}
	command.Env = append(
		command.Env,
		"TSAN_OPTIONS=halt_on_error=1:history_size=4:report_atomic_races=1",
		"ADAMIC_TSAN_PERTURB=1",
	)
	if runtime.GOOS == "linux" {
		command.Env = append(command.Env, "ASAN_OPTIONS=detect_leaks=0")
	}
	stdout, stderr, captureError := child_guard.Capture(timeoutContext, command)
	var failure *exec.ExitError
	if captureError != nil && !errors.As(captureError, &failure) {
		return run{}, fmt.Errorf("%s: %w", name, captureError)
	}
	return run{stdout: stdout, stderr: stderr, exitCode: command.ProcessState.ExitCode()}, nil
}

// sharedDirectory is a directory for what an input run needs, which a run dropped to nobody can still reach: a
// temporary directory of its own is its maker's alone. Its caller removes it.
func sharedDirectory() (string, error) {
	directory, temporaryDirectoryError := os.MkdirTemp("", "adamic-input-")
	if temporaryDirectoryError != nil {
		return "", temporaryDirectoryError
	}
	if changeModeError := os.Chmod(directory, 0o755); changeModeError != nil {
		return "", errors.Join(changeModeError, os.RemoveAll(directory))
	}
	return directory, nil
}

// writable makes an empty directory a run of a writing fixture may write in, whoever it runs as, with one directory in
// it, locked, that it may not, two it may not list or enter, and a file whose name isn't valid UTF-8.
func writable(shared string, name string) (string, error) {
	directory := filepath.Join(shared, name)
	if createDirectoryError := os.Mkdir(directory, 0o777); createDirectoryError != nil {
		return "", createDirectoryError
	}
	// Mkdir's mode passes through the umask; this one is meant whole.
	if changeModeError := os.Chmod(directory, 0o777); changeModeError != nil {
		return "", changeModeError
	}
	if createDirectoryError := os.Mkdir(filepath.Join(directory, "locked"), 0o555); createDirectoryError != nil {
		return "", createDirectoryError
	}
	// A file whose name isn't valid UTF-8, which Node lists decoded, the bad byte as U+FFFD. Linux keeps any bytes;
	// macOS's file system refuses such a name, so there the file is named what Node reads it back as, which lists,
	// sorts among the rest and counts the same, and only the decoding goes unasked.
	if writeError := os.WriteFile(filepath.Join(directory, "bad\xff name"), nil, 0o644); writeError != nil {
		if writeError := os.WriteFile(filepath.Join(directory, "bad� name"), nil, 0o644); writeError != nil {
			return "", writeError
		}
	}
	// And two a walk can't go into: unlisted can be passed through but not listed, and closed not even passed through.
	// Mkdir's mode passes through the umask, so each is set whole.
	for entry, mode := range map[string]os.FileMode{"unlisted": 0o311, "closed": 0o000} {
		path := filepath.Join(directory, entry)
		if createDirectoryError := os.Mkdir(path, 0o700); createDirectoryError != nil {
			return "", createDirectoryError
		}
		if changeModeError := os.Chmod(path, mode); changeModeError != nil {
			return "", changeModeError
		}
	}
	return directory, nil
}

// fileSystemFilePrepare makes name, in shared, the directory a node:fs file fixture runs in and is handed as its
// argument, and returns how it runs there and restore, which gives locked and closed their permissions back, so the
// shared directory can be removed: its caller calls it first.
func fileSystemFilePrepare(shared string, name string) (inputRun, func() error, error) {
	root := filepath.Join(shared, name)
	if createDirectoryError := os.Mkdir(root, 0o777); createDirectoryError != nil {
		return inputRun{}, nil, createDirectoryError
	}
	if changeModeError := os.Chmod(root, 0o777); changeModeError != nil {
		return inputRun{}, nil, changeModeError
	}
	for _, directory := range []string{"directory", "locked", "closed"} {
		if createDirectoryError := os.Mkdir(filepath.Join(root, directory), 0o755); createDirectoryError != nil {
			return inputRun{}, nil, createDirectoryError
		}
	}
	for file, data := range map[string][]byte{
		"file":        []byte("abc"),
		"utf8":        []byte("héllo 🌍"),
		"bom":         []byte("\xef\xbb\xbfhello"),
		"bad":         {0xe2, 0x82, 0xff, 0xed, 0xa0, 0x80},
		"utf16le":     {0xff, 0xfe, 0x61, 0, 0x3d, 0xd8, 0, 0xde},
		"utf16be":     {0xfe, 0xff, 0, 0x61, 0xd8, 0x3d, 0xde, 0},
		"utf16be-odd": {0xfe, 0xff, 0, 0x61, 0x62},
		"empty":       {},
		"locked/file": []byte("locked"),
		"closed/file": []byte("closed"),
	} {
		if writeError := os.WriteFile(filepath.Join(root, file), data, 0o644); writeError != nil {
			return inputRun{}, nil, writeError
		}
	}
	for link, target := range map[string]string{"link": "file", "dangling": "missing", "directory-link": "directory"} {
		if symlinkError := os.Symlink(target, filepath.Join(root, link)); symlinkError != nil {
			return inputRun{}, nil, symlinkError
		}
	}
	restore := func() error {
		for _, directory := range []string{"locked", "closed"} {
			if changeModeError := os.Chmod(filepath.Join(root, directory), 0o755); changeModeError != nil {
				return fmt.Errorf("%s stays unremovable: %w", directory, changeModeError)
			}
		}
		return nil
	}
	if changeModeError := os.Chmod(filepath.Join(root, "locked"), 0o555); changeModeError != nil {
		return inputRun{}, nil, changeModeError
	}
	if changeModeError := os.Chmod(filepath.Join(root, "closed"), 0o000); changeModeError != nil {
		return inputRun{}, nil, errors.Join(changeModeError, restore())
	}
	how := inputRun{directory: root, arguments: []string{root}}
	if os.Geteuid() == 0 {
		how.credential = &syscall.Credential{Uid: 65534, Gid: 65534}
	}
	return how, restore, nil
}

// environmentRun runs a program with exactly variables beside the sanitizers' settings: no inherited box variables, for
// the missing key and the Object.prototype witness.
func environmentRun(variables []string, name string) (run, error) {
	timeoutContext, cancel, command := bounded(name)
	defer cancel()
	command.Env = append([]string{"ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1"}, variables...)
	return captured(timeoutContext, name, command)
}

// realpathLayout makes root, a directory that isn't there, the filesystem node:fs's realpath fixtures observe.
func realpathLayout(root string) error {
	if createDirectoryError := os.Mkdir(root, 0o700); createDirectoryError != nil {
		return createDirectoryError
	}
	if createDirectoryError := os.Mkdir(filepath.Join(root, "dir"), 0o700); createDirectoryError != nil {
		return createDirectoryError
	}
	for _, name := range []string{"file", "café-雪"} {
		if writeError := os.WriteFile(filepath.Join(root, "dir", name), []byte("data"), 0o600); writeError != nil {
			return writeError
		}
	}
	// The NUL mutant must resolve the truncated path, rather than fail `ENOENT`.
	if writeError := os.WriteFile(filepath.Join(root, "a"), []byte("data"), 0o600); writeError != nil {
		return writeError
	}
	for name, target := range map[string]string{
		"link":     "dir",
		"chain":    "link",
		"dangling": "absent-target",
		"loop-a":   "loop-b",
		"loop-b":   "loop-a",
	} {
		if symlinkError := os.Symlink(target, filepath.Join(root, name)); symlinkError != nil {
			return symlinkError
		}
	}
	return nil
}

// realpathRun runs a program in cwd with only the sanitizers' settings for its environment.
func realpathRun(cwd string, name string) (run, error) {
	timeoutContext, cancel, command := bounded(name)
	defer cancel()
	command.Dir = cwd
	command.Env = []string{"ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1"}
	return captured(timeoutContext, name, command)
}
