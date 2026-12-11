package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// An adamicBuilder puts the stage 0 compiler at output: go build of ./go/command/adamic for the command, the shared
// keyed product for a test (build_cache.Adamic), so no test unit runs go build. A nil one has no compiler to give, for
// an in-process engine that never falls back.
type adamicBuilder func(output string) error

// goBuildAdamic builds ./go/command/adamic of the checkout at root.
func goBuildAdamic(root string) adamicBuilder {
	return func(output string) error {
		build := toolchain.CommandIn(root, "go", "build", "-o", output, "./go/command/adamic")
		if combined, combinedOutputError := build.CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("building adamic: %w\n%s", combinedOutputError, combined)
		}
		return nil
	}
}

func prepareMode(
	root string,
	test262 string,
	work string,
	buildAdamic adamicBuilder,
	profile *runProfile,
	inProcess bool,
) (*engine, error) {
	done := profile.preparing("go-build")
	if createDirectoryError := os.MkdirAll(work, 0o755); createDirectoryError != nil {
		return nil, createDirectoryError
	}
	adamic := filepath.Join(work, "adamic")
	if !inProcess {
		if buildAdamic == nil {
			return nil, fmt.Errorf("a subprocess engine needs a stage 0 compiler")
		}
		if buildAdamicError := buildAdamic(adamic); buildAdamicError != nil {
			return nil, buildAdamicError
		}
	}
	done()
	// Reads: go/compiler/native_runtime/c/*.c
	include := filepath.Join(root, "go", "compiler", "native_runtime", "c")
	var executableError error
	done = profile.preparing("cache-context")
	identityPath := adamic
	if inProcess {
		identityPath, executableError = os.Executable()
		if executableError != nil {
			return nil, executableError
		}
	}
	compilerBytes, readError := os.ReadFile(identityPath)
	if readError != nil {
		return nil, readError
	}
	tools, resolveToolsError := resolveTools()
	if resolveToolsError != nil {
		return nil, resolveToolsError
	}
	cache, version, context, prepareCacheError := prepareCache(root, tools)
	if prepareCacheError != nil {
		return nil, prepareCacheError
	}
	sourceIdentity, loweringSourceIdentityError := loweringSourceIdentity(root)
	if loweringSourceIdentityError != nil {
		return nil, loweringSourceIdentityError
	}
	context = cacheKey(context, sourceIdentity)
	done()
	return &engine{
		profile:  profile,
		fallback: &compilerFallback{}, inProcess: inProcess, buildAdamic: buildAdamic,
		test262:          test262,
		work:             work,
		adamic:           adamic,
		compilerIdentity: cacheKey(string(compilerBytes)),
		cache:            cache, nodeVersion: version, context: context, nodeContext: cache.nodeContext,
		tools:   tools,
		include: include,
		log:     os.Stderr,
	}, nil
}

// result is one test after it has been classified and, if attempted, run.
type result struct {
	Path        string         `json:"path"`
	Directory   string         `json:"directory"`
	Kind        outcomeKind    `json:"kind"`
	Reason      string         `json:"reason,omitempty"`
	Adaptations map[string]int `json:"adaptations,omitempty"`
}

var nativeEnvironment = []string{
	// Leaks off: decide reads a pass from both exits and stdout and stderr, and with abort_on_error a leak report would
	// end a passing test on `SIGABRT`, a crash. A known exception to "under sanitizers means leaks too" (#anpw271).
	"ASAN_OPTIONS=detect_leaks=0:abort_on_error=1:halt_on_error=1",
	"UBSAN_OPTIONS=halt_on_error=1:abort_on_error=1",
}

const outputLimit = 256 << 10

var importedProgram = regexp.MustCompile(`(?:^|[^\w$])import(?:[^\w$]|$)`)
var referencedProgram = regexp.MustCompile(`(?m)^\s*///\s*<reference\b`)

func dependentProgram(program string) bool {
	return importedProgram.MatchString(codeOnly(program)) || referencedProgram.MatchString(program)
}

// Test programs get a CPU budget; time waiting for a core does not spend it.
// Keep a wall-clock backstop for programs that block without consuming CPU.
func runProgram(cpuLimit time.Duration, extra []string, name string, programArguments ...string) execution {
	seconds := int64((cpuLimit + time.Second - 1) / time.Second)
	// Set only the soft limit so the kernel delivers `SIGXCPU`, not `SIGKILL`.
	wrapper := fmt.Sprintf(`ulimit -S -t %d || exit; exec "$0" "$@"`, seconds)
	arguments := append([]string{"-c", wrapper, name}, programArguments...)
	return runCommand(2*time.Minute, extra, "/bin/sh", arguments...)
}

func runCommand(timeout time.Duration, extra []string, name string, arguments ...string) execution {
	return runCommandWithLimit(timeout, extra, outputLimit, name, arguments...)
}

// Generated C is an artifact, not program output: give it room, and never compile a truncated one.
func runCommandWithLimit(
	timeout time.Duration,
	extra []string,
	limit int,
	name string,
	arguments ...string,
) execution {
	timeoutContext, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(timeoutContext, name, arguments...)
	command.Env = childEnvironment(extra...)
	var stdout limitedBuffer
	var stderr limitedBuffer
	stdout.limit = limit
	stderr.limit = limit
	captureToError := child_guard.CaptureTo(timeoutContext, command, &stdout, &stderr)
	result := execution{Stdout: stdout.String(), Stderr: stderr.String()}
	if stdout.exceeded || stderr.exceeded {
		result.Exit = -1
		result.Stderr = "command output exceeded capture limit\n"
		return result
	}
	if timeoutContext.Err() == context.DeadlineExceeded {
		result.TimedOut = true
		result.Exit = -1
		return result
	}
	if captureToError == nil {
		return result
	}
	exit, isExit := captureToError.(*exec.ExitError)
	if !isExit {
		result.Exit = -1
		result.Stderr += captureToError.Error()
		return result
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok {
		if status.Signaled() {
			if status.Signal() == syscall.SIGXCPU {
				result.TimedOut = true
				result.CpuLimited = true
				result.Exit = -1
				return result
			}
			result.Signal = status.Signal().String()
			result.Exit = -1
			return result
		}
		result.Exit = status.ExitStatus()
		return result
	}
	result.Exit = exit.ExitCode()
	return result
}

func listTests(test262 string, filter string) ([]string, error) {
	root := filepath.Join(test262, "test")
	target := root
	if filter != "" {
		target = filepath.Join(root, filepath.FromSlash(filter))
	}
	info, statError := os.Stat(target)
	if statError != nil {
		return nil, fmt.Errorf("test262 filter %s: %w", filter, statError)
	}
	if !info.IsDir() {
		return []string{target}, nil
	}
	var files []string
	walkError := filepath.WalkDir(target, func(path string, entry os.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() {
			return nil
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".js") || strings.Contains(name, "_FIXTURE") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if walkError != nil {
		return nil, walkError
	}
	sort.Strings(files)
	return files, nil
}

type dirCount struct {
	Path    string `json:"path"`
	Pass    int    `json:"pass"`
	Fail    int    `json:"fail"`
	Refused int    `json:"refused"`
	Crashed int    `json:"crashed"`
	Skipped int    `json:"skipped"`
	Unrun   int    `json:"unrun,omitempty"`
	Total   int    `json:"total"`
}

type reasonCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

func reasonOr(reason string) string {
	if reason == "" {
		return "(no reason)"
	}
	return reason
}

func sortedReasons(counts map[string]int) []reasonCount {
	reasons := make([]reasonCount, 0, len(counts))
	for reason, count := range counts {
		reasons = append(reasons, reasonCount{Reason: reason, Count: count})
	}
	sort.Slice(reasons, func(left int, right int) bool {
		if reasons[left].Count != reasons[right].Count {
			return reasons[left].Count > reasons[right].Count
		}
		return reasons[left].Reason < reasons[right].Reason
	})
	return reasons
}

// reportDocument is what --json prints.
type reportDocument struct {
	Test262 string         `json:"test262"`
	Commit  string         `json:"commit,omitempty"`
	Adapt   bool           `json:"adapt"`
	Filters []filterReport `json:"filters"`
}

// withCrashPath puts the test file on the crash record. The reason alone was not enough to see
// which program the compiler or clang rejected.
func withCrashPath(path string, reason string) string {
	if path == "" {
		return reason
	}
	if reason == "" {
		return path
	}
	return path + ": " + reason
}

func test262Commit(test262 string) string {
	command := toolchain.GitCommand("-C", test262, "rev-parse", "HEAD")
	output, outputError := command.Output()
	if outputError != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

func writeJson(writer io.Writer, document reportDocument) error {
	encoded, encodeError := json.MarshalIndent(document, "", "  ")
	if encodeError != nil {
		return encodeError
	}
	_, writeError := writer.Write(append(encoded, '\n'))
	return writeError
}

// The normal worker does not execute the backup compiler. Build it only if worker transport
// fails, once across all workers, so isolation still has the original diagnostic fallback.
type compilerFallback struct {
	once       sync.Once
	buildError error
}
