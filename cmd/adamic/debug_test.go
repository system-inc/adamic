package main

import (
	"context"
	"debug/elf"
	"debug/macho"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/buildcache/location"
	"github.com/system-inc/adamic/internal/native_runtime"
)

func TestBuildDebugFlag(test *testing.T) {
	test.Parallel()
	path := requestSource(test, "function f(n: number): number { return n + 1; }\nconsole.log((f(3)).toString());\n")
	for _, arguments := range [][]string{{"--debug"}, {"--sanitize"}, nil} {
		calls := 0
		code := buildWithNative(path, filepath.Join(
			test.TempDir(),
			"program",
		), arguments, func(source, output string, options native_runtime.Options) error {
			calls++
			debug := slices.Contains(arguments, "--debug")
			if options.Debug != debug || strings.Contains(source, "#line") != debug {
				test.Fatalf("%v: options=%+v markers=%t", arguments, options, strings.Contains(source, "#line"))
			}
			wantDirectory := ""
			if debug {
				entry, err := filepath.Abs(path)
				if err != nil {
					test.Fatal(err)
				}
				wantDirectory = filepath.Dir(entry)
			}
			if options.DebugDirectory != wantDirectory {
				test.Fatalf("debug directory=%q, want %q", options.DebugDirectory, wantDirectory)
			}
			if debug && !slices.Contains(native_runtime.Flags(options), "-g") {
				test.Fatal("--debug lost -g")
			}
			return nil
		})
		if code != 0 || calls != 1 {
			test.Fatalf("%v: code=%d builds=%d", arguments, code, calls)
		}
	}
}

func debugDriverEnvironment(test *testing.T) []string {
	test.Helper()
	if os.Getenv("ADAMIC_BUILD_CACHE_DIR") == "" {
		test.Fatal("debug command tests require the unit's ADAMIC_BUILD_CACHE_DIR; refusing the home cache (#phzhe68)")
	}
	cache, err := location.BuildCache()
	if err != nil {
		test.Fatal(err)
	}
	output, err := location.Output()
	if err != nil {
		test.Fatal(err)
	}
	return append(
		os.Environ(),
		"ADAMIC_BUILD_DEBUG_DRIVER=1",
		"ADAMIC_BUILD_CACHE_DIR="+cache,
		"ADAMIC_BUILD_OUTPUT_DIR="+output,
	)
}

// Re-exec the linked command, as the compiler-bug driver does. Its runtime
// supplier finds the archive built ahead; this unit never starts the Go compiler.
func TestBuildDebugBinary(test *testing.T) {
	test.Parallel()
	path := requestSource(test, "function f(n: number): number { return n + 1; }\nconsole.log((f(3)).toString());\n")
	binary := filepath.Join(test.TempDir(), "program")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(
		ctx,
		os.Args[0],
		"-test.run=^TestBuildDebugDriver$",
		"--",
		"build",
		path,
		"-o",
		binary,
		"--debug",
	)
	command.Env = debugDriverEnvironment(test)
	if output, err := command.CombinedOutput(); err != nil {
		test.Fatalf("build --debug: %v: %s", err, output)
	}
	if object, err := elf.Open(binary); err == nil {
		defer object.Close()
		if _, err := object.DWARF(); err != nil {
			test.Fatal(err)
		}
	} else {
		object, err := macho.Open(binary)
		if err != nil {
			test.Fatal(err)
		}
		defer object.Close()
		if _, err := object.DWARF(); err != nil {
			test.Fatal(err)
		}
	}
	output, err := exec.CommandContext(ctx, binary).CombinedOutput()
	if err != nil || string(output) != "4\n" {
		test.Fatalf("run: %v: %q", err, output)
	}
}

// Not parallel: the driver exits its own process through the real command.
func TestBuildDebugDriver(test *testing.T) {
	if os.Getenv("ADAMIC_BUILD_DEBUG_DRIVER") != "1" {
		return
	}
	debugDriverEnvironment(test)
	for index, argument := range os.Args {
		if argument == "--" {
			os.Exit(run(os.Args[index+1:]))
		}
	}
	test.Fatal("missing driver arguments")
}

// The child removes its own cwd so filepath.Abs sees a machine failure, without
// changing the working directory of parallel tests in this process.
func TestBuildDebugDirectoryFailure(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_TEST_DEBUG_DIRECTORY_FAILURE") == "1" {
		directory, err := os.MkdirTemp("", "adamic-debug-cwd-")
		if err != nil {
			test.Fatal(err)
		}
		if err := os.Chdir(directory); err != nil {
			test.Fatal(err)
		}
		if err := os.Remove(directory); err != nil {
			test.Fatal(err)
		}
		os.Exit(buildWithNative(
			"fixture.a",
			"program",
			[]string{"--debug"},
			func(string, string, native_runtime.Options) error { panic("compile reached after cwd failure") },
		))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBuildDebugDirectoryFailure$")
	command.Env = append(command.Environ(), "ADAMIC_TEST_DEBUG_DIRECTORY_FAILURE=1")
	output, err := command.CombinedOutput()
	if command.ProcessState == nil ||
		command.ProcessState.ExitCode() != 3 ||
		!strings.Contains(string(output), "getwd") {
		test.Fatalf("unreadable cwd: error=%v output=%s, want exit 3 and getwd error", err, output)
	}
	test.Log("unreadable cwd reports getwd failure and exits 3")
}
