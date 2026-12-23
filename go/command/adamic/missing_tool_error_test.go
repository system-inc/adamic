package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// A native build names the first tool it can't find and how to install it, where the lookup's own error named only
// what failed: clang, with the Command Line Tools on macOS and the clang package on Linux; the archiver; and lld, on a
// Linux build that links with it alone, found beside clang or on `PATH`. A machine with every tool, a macOS build, a
// counted or sanitized build (which links with the system's ld) and a wasm32-wasi build ask for nothing more. In a
// sandbox the lookup's own error, which names ADAMIC_TOOLS, stands. Mutant: the lld lookup dropped (red: a Linux build
// without lld is let through to clang).
func TestABuildNamesTheToolItCantFind(test *testing.T) {
	test.Parallel()
	notFound := errors.New(`exec: "tool": executable file not found in $PATH`)
	// The compiler's name as the build looks it up, read from native_runtime so no Go file here spells it (the
	// compiler census).
	compilerName := native_runtime.CompilerName(native_runtime.Options{})
	compiler := "/tools/bin/" + compilerName
	present := func(names ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			for _, held := range names {
				if name == held {
					return filepath.Join("/usr/bin", name), nil
				}
			}
			return "", notFound
		}
	}
	withCompiler := func(names ...string) func(string) (string, error) {
		others := present(names...)
		return func(name string) (string, error) {
			if name == compilerName {
				return compiler, nil
			}
			return others(name)
		}
	}
	nothingBeside := func(string) bool { return false }
	shipped := native_runtime.Options{Release: true}
	for _, example := range []struct {
		name    string
		options native_runtime.Options
		search  toolSearch
		says    []string
	}{
		{"every tool", shipped, toolSearch{lookup: withCompiler("ar", "ld.lld"), executable: nothingBeside}, nil},
		{
			"no clang",
			shipped,
			toolSearch{lookup: present("ar", "ld.lld"), executable: nothingBeside},
			[]string{"build needs clang", "xcode-select --install", "apt install clang"},
		},
		{
			"no archiver",
			shipped,
			toolSearch{lookup: withCompiler("ld.lld"), executable: nothingBeside},
			[]string{"build needs an archiver", "llvm-ar", "apt install binutils"},
		},
		{
			"no lld on Linux",
			shipped,
			toolSearch{lookup: withCompiler("ar"), executable: nothingBeside},
			[]string{"build needs lld", "apt install lld"},
		},
		{
			"lld beside clang",
			shipped,
			toolSearch{
				lookup:     withCompiler("ar"),
				executable: func(path string) bool { return path == filepath.Join(filepath.Dir(compiler), "ld.lld") },
			},
			nil,
		},
		{
			"no lld on macOS",
			shipped,
			toolSearch{lookup: withCompiler("ar"), executable: nothingBeside, darwin: true},
			nil,
		},
		{
			"no lld for a counted build",
			native_runtime.Options{Release: true, Count: true},
			toolSearch{lookup: withCompiler("ar"), executable: nothingBeside},
			nil,
		},
		{
			"wasm32-wasi",
			native_runtime.Options{Release: true, Target: "wasm32-wasi"},
			toolSearch{lookup: present(), executable: nothingBeside},
			nil,
		},
		{
			"no clang in a sandbox",
			shipped,
			toolSearch{lookup: present("ar", "ld.lld"), executable: nothingBeside, sandboxed: true},
			[]string{notFound.Error()},
		},
	} {
		missing := missingTool(example.options, example.search)
		if example.says == nil {
			if missing != nil {
				test.Errorf("%s: %v, want nothing missing", example.name, missing)
			}
			continue
		}
		if missing == nil {
			test.Errorf("%s: nothing missing, want an error saying %q", example.name, example.says)
			continue
		}
		for _, words := range example.says {
			if !strings.Contains(missing.Error(), words) {
				test.Errorf("%s: %q doesn't say %q", example.name, missing, words)
			}
		}
	}
}

// adamic build on a machine whose `PATH` holds no tool exits 1 before it compiles anything, never reaching the native
// build. The program compiles with that `PATH`, the control, so the exit is the tools' and nothing else's. Mutant:
// the check's call dropped from the build command (red: the build reaches the stand-in native build).
// Not parallel: it empties the process's `PATH`, ADAMIC_TOOLS and ADAMIC_SANDBOX, which every test shares.
func TestBuildWithNoClangExitsOneBeforeCompiling(test *testing.T) {
	test.Setenv("PATH", test.TempDir())
	test.Setenv("ADAMIC_TOOLS", "")
	test.Setenv("ADAMIC_SANDBOX", "")
	if program, code := compileLibrary("testdata/build_target.a", false, false,
		lower.ModuleFormatEcmaScript); program == nil {
		test.Fatalf("the control: the program doesn't compile with no tool on PATH, exit %d", code)
	}
	code := buildWithNative("testdata/build_target.a", filepath.Join(test.TempDir(), "program"), nil,
		func(string, string, native_runtime.Options) error {
			test.Error("the native build ran on a machine with no clang")
			return nil
		})
	if code != 1 {
		test.Errorf("adamic build with no clang exited %d, want 1", code)
	}
}

// isExecutableFile holds a file some user may run, and nothing else: a file without an execute bit, a directory, or
// nothing at all.
func TestIsExecutableFile(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	runs := filepath.Join(directory, "runs")
	reads := filepath.Join(directory, "reads")
	for path, mode := range map[string]os.FileMode{runs: 0o755, reads: 0o644} {
		// Not WriteProgram: the mode is what is tested, and nothing runs either file
		if writeError := os.WriteFile(path, []byte("#!/bin/sh\n"), mode); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for path, want := range map[string]bool{
		runs:                                true,
		reads:                               false,
		directory:                           false,
		filepath.Join(directory, "missing"): false,
	} {
		if got := isExecutableFile(path); got != want {
			test.Errorf("isExecutableFile(%s) = %v, want %v", filepath.Base(path), got, want)
		}
	}
}
