package estree

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/toolchain"
)

// The helper execs the original command in the same process. RLIMIT_CPU counts
// that child's user and system CPU, including startup CPU but excluding time
// waiting for a core. A separate pipe leaves stdout/stderr assertions unchanged.
// All callers have whole-second budgets. The hard limit is one second beyond
// the soft limit, so even a child handling `SIGXCPU` cannot evade it.
// Not parallel: process-wide environment, RLIMIT_CPU and syscall.Exec
func TestDeadlineChild(test *testing.T) {
	if os.Getenv("ADAMIC_ESTREE_DEADLINE_CHILD") != "1" {
		return
	}
	separator := 0
	for index, argument := range os.Args {
		if argument == "--" {
			separator = index
			break
		}
	}
	// Before the ready line a failure is the child's own, and its parent reports any start without that line, so the
	// child fails as a test does. After it, the parent reads the exit and stderr as the program's.
	if separator == 0 || len(os.Args) < separator+3 {
		test.Fatalf("want -- <CPU seconds> <program> [arguments], got %q", os.Args)
	}
	seconds, parseError := strconv.ParseUint(os.Args[separator+1], 10, 64)
	if parseError != nil {
		test.Fatal(parseError)
	}
	if setrlimitError := syscall.Setrlimit(
		syscall.RLIMIT_CPU,
		&syscall.Rlimit{Cur: seconds, Max: seconds + 1},
	); setrlimitError != nil {
		test.Fatalf("child CPU limit: %v", setrlimitError)
	}
	argv := os.Args[separator+2:]
	path, pathError := toolchain.Path(argv[0])
	if pathError != nil {
		test.Fatal(pathError)
	}
	ready := os.NewFile(3, "ready")
	if _, writeStringError := ready.WriteString("started\n"); writeStringError != nil {
		test.Fatal(writeStringError)
	}
	// Ignored: the ready line is already written, and should this end stay open it closes when the program exits,
	// which both parents wait for.
	ready.Close()
	if unsetenvError := os.Unsetenv("ADAMIC_ESTREE_DEADLINE_CHILD"); unsetenvError != nil {
		// Ignored: exit 125 reports the failed setup, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, unsetenvError)
		os.Exit(125)
	}
	if execError := syscall.Exec(path, argv, os.Environ()); execError != nil {
		// Ignored: exit 125 reports the failed exec, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, execError)
		os.Exit(125)
	}
}

func runWithCpuBudget(
	test *testing.T,
	argv []string,
	stdout, stderr io.Writer,
	budget time.Duration,
) (bool, time.Duration, error) {
	test.Helper()
	executable, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	reader, writer, pipeError := os.Pipe()
	if pipeError != nil {
		test.Fatal(pipeError)
	}
	// Ignored: only the ready line is read from this end, and closing it once that is read decides nothing.
	defer reader.Close()
	seconds := estreeBudgetSeconds(budget)
	arguments := append([]string{"-test.run=^TestDeadlineChild$", "--", strconv.FormatUint(seconds, 10)}, argv...)
	command := exec.Command(executable, arguments...)
	command.Env = append(os.Environ(), "ADAMIC_ESTREE_DEADLINE_CHILD=1")
	command.ExtraFiles = []*os.File{writer}
	command.Stdout, command.Stderr = stdout, stderr
	startup := time.NewTimer(5 * time.Minute)
	defer startup.Stop()
	if startError := command.Start(); startError != nil {
		// Ignored: the start failed, which the Fatalf below reports, and this close only lets go of the pipe.
		writer.Close()
		test.Fatalf("%v: child never started: %v", argv, startError)
	}
	// Ignored: a write end left open only keeps a child that dies before its ready line from ending the read, and
	// the five-minute startup timer below still fails that run.
	writer.Close()
	test.Cleanup(func() {
		// A child already waited for answers os.ErrProcessDone, which leaves nothing to stop.
		if killError := command.Process.Kill(); killError != nil && !errors.Is(killError, os.ErrProcessDone) {
			test.Errorf("%v: stopping the child: %v", argv, killError)
		}
	})
	// line is written before the send on ready, so the receive below reads it whole.
	var line string
	ready := make(chan error, 1)
	go func() {
		var readStringError error
		line, readStringError = bufio.NewReader(reader).ReadString('\n')
		ready <- readStringError
	}()
	select {
	case readStringError := <-ready:
		if line != "started\n" {
			killError := command.Process.Kill()
			reapError := command.Wait()
			test.Fatalf(
				"%v: child never started: ready line %q, read %v (kill %v, wait %v)",
				argv,
				line,
				readStringError,
				killError,
				reapError,
			)
		}
	case <-startup.C:
		killError := command.Process.Kill()
		reapError := command.Wait()
		test.Fatalf("%v: child never started within 5m (kill %v, wait %v)", argv, killError, reapError)
	}
	waitError := command.Wait()
	cpu := command.ProcessState.UserTime() + command.ProcessState.SystemTime()
	status, isWaitStatus := command.ProcessState.Sys().(syscall.WaitStatus)
	if !isWaitStatus {
		test.Fatalf("%v: process state is %T, not a syscall.WaitStatus", argv, command.ProcessState.Sys())
	}
	exceeded := cpu >= budget || (status.Signaled() && status.Signal() == syscall.SIGXCPU)
	if exceeded {
		test.Logf("%v: child CPU deadline exceeded: used %s, budget %s", argv, cpu, budget)
	}
	return exceeded, cpu, waitError
}

// estreeParserBudget is the CPU a refusal's parsing may take beyond its program's own fixed cost.
const estreeParserBudget = 2 * time.Second

// estreeCalibrationCeiling refuses a calibration that is itself absurd: a program that needs more than this to accept a
// one-line input is broken or starved, and granting it a budget that large would bound nothing.
const estreeCalibrationCeiling = 10 * time.Second

// estreeCalibrationSource is the accepted input a program's fixed cost is measured on. Every program here loads its
// whole port at startup, so a one-line input loads everything a refusal loads.
const estreeCalibrationSource = "const calibration = 1;\n"

type estreeRefusalCalibration struct {
	once          sync.Once
	fixed, budget time.Duration
	measureError  error
}

var estreeRefusalCalibrations sync.Map

// estreeRefusalBudget is the CPU a refusal of argv (a program, then its input path) may use: the program's own fixed
// cost plus estreeParserBudget. The fixed cost is measured once per process, by the same command on an accepted input:
// Node's startup and its stripping and loading of the TypeScript port took nearly all of a flat 2 s budget, CPU summed
// over its JIT and GC threads, and on a loaded box went past it before the parser did any work (#f34y1bv: Adam, Oct 14,
// TestBoundedPortParser_034 and _035). Load inflates the fixed cost and the refusal alike, so what the check bounds is
// the parser's own work, which is what it is for.
func estreeRefusalBudget(test *testing.T, argv []string) time.Duration {
	test.Helper()
	program := argv[:len(argv)-1]
	value, _ := estreeRefusalCalibrations.LoadOrStore(strings.Join(program, "\x00"), &estreeRefusalCalibration{})
	calibration, isCalibration := value.(*estreeRefusalCalibration)
	if !isCalibration {
		test.Fatalf("%v: calibration is stored as %T, not *estreeRefusalCalibration", program, value)
	}
	calibration.once.Do(func() {
		directory, temporaryDirectoryError := os.MkdirTemp("", "estree-calibration-")
		if temporaryDirectoryError != nil {
			calibration.measureError = temporaryDirectoryError
			return
		}
		// A test leaves nothing behind it, so a directory that outlives the calibration fails the test that made it.
		defer func() {
			if removeAllError := os.RemoveAll(directory); removeAllError != nil {
				test.Errorf("%v: removing calibration directory %s: %v", program, directory, removeAllError)
			}
		}()
		input := filepath.Join(directory, "accepted.ts")
		if writeError := os.WriteFile(input, []byte(estreeCalibrationSource), 0o644); writeError != nil {
			calibration.measureError = writeError
			return
		}
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		exceeded, cpu, runWithCpuBudgetError := runWithCpuBudget(
			test,
			append(append([]string(nil), program...), input),
			&stdout,
			&stderr,
			estreeCalibrationCeiling,
		)
		switch {
		case exceeded:
			calibration.measureError = fmt.Errorf(
				"%v: calibration used %s of CPU on a one-line input, over the %s ceiling",
				program,
				cpu,
				estreeCalibrationCeiling,
			)
		case runWithCpuBudgetError != nil:
			calibration.measureError = fmt.Errorf(
				"%v: calibration input was not accepted: %w stdout=%d stderr=%s",
				program,
				runWithCpuBudgetError,
				stdout.Len(),
				&stderr,
			)
		case stderr.Len() != 0 || stdout.Len() == 0:
			calibration.measureError = fmt.Errorf(
				"%v: calibration input was not accepted: stdout=%d stderr=%s",
				program,
				stdout.Len(),
				&stderr,
			)
		default:
			calibration.fixed, calibration.budget = cpu, cpu+estreeParserBudget
		}
	})
	if calibration.measureError != nil {
		test.Fatal(calibration.measureError)
	}
	test.Logf("%v: fixed cost %s, refusal budget %s", program, calibration.fixed, calibration.budget)
	return calibration.budget
}

// estreeBudgetSeconds is a budget as RLIMIT_CPU takes it, whole seconds rounded up; the check itself compares exact
// CPU.
func estreeBudgetSeconds(budget time.Duration) uint64 {
	return uint64((budget + time.Second - 1) / time.Second)
}
