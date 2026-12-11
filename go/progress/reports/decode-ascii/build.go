// Measurement driver: select an unchanged compiler with either runtime snapshot.
package main

import (
	"context"
	"fmt"
	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	if runError := run(os.Args); runError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "decode-ascii build: "+runError.Error())
		os.Exit(1)
	}
}

// run builds the program at arguments[2] against the runtime directory at arguments[1], for the target arguments[3]
// names, into arguments[4]. arguments is the command line as os.Args holds it, its program name first.
func run(arguments []string) error {
	if len(arguments) != 5 {
		return fmt.Errorf("runtime directory, source, target (native or wasi), output required")
	}
	program, loadError := load.Load([]string{arguments[2]})
	if loadError != nil {
		return fmt.Errorf("loading %s: %w", arguments[2], loadError)
	}
	lowered, lowerError := lower.Lower(context.Background(), program)
	if lowerError != nil {
		return fmt.Errorf("lowering %s: %w", arguments[2], lowerError)
	}
	options := native_runtime.Options{}
	var source string
	compiler := "clang"
	if arguments[3] == "wasi" {
		options.Target = "wasm32-wasi"
		options.Request = true
		handler := -1
		for index, function := range lowered.Functions {
			if function.Name == "handleRequest" {
				if handler != -1 {
					return fmt.Errorf("ambiguous handler")
				}
				handler = index
			}
		}
		if handler < 0 {
			return fmt.Errorf("handler absent")
		}
		var wasiError error
		source, wasiError = native.Wasi(lowered, handler)
		if wasiError != nil {
			return fmt.Errorf("emitting the WASI source: %w", wasiError)
		}
		compiler = filepath.Join(filepath.Dir(filepath.Dir(os.Getenv("WASI_SYSROOT"))), "bin/clang")
	} else if arguments[3] != "native" {
		return fmt.Errorf("unsupported target %s", arguments[3])
	} else {
		source = native.C(lowered)
	}
	library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(arguments[1], source, options)
	if runtimeLibraryForSourceError != nil {
		return fmt.Errorf("building the runtime library from %s: %w", arguments[1], runtimeLibraryForSourceError)
	}
	directory, temporaryDirectoryError := os.MkdirTemp("", "decode-service-build-")
	if temporaryDirectoryError != nil {
		return fmt.Errorf("making the build directory: %w", temporaryDirectoryError)
	}
	// Ignored: the directory is scratch under the system's temporary directory, and the output was written outside
	// it, so a failed removal leaves only scratch behind and changes nothing this built.
	defer os.RemoveAll(directory)
	path := filepath.Join(directory, "main.c")
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		return fmt.Errorf("writing %s: %w", path, writeError)
	}
	compilerArguments := append(
		native_runtime.SourceFlags(source, options),
		"-I",
		filepath.Dir(library),
		"-o",
		arguments[4],
	)
	if !options.Request {
		compilerArguments = append(compilerArguments, path)
	}
	compilerArguments = append(compilerArguments, native_runtime.RuntimeLinkFlags(library)...)
	if options.Request {
		compilerArguments = append(compilerArguments, path)
	}
	compilerArguments = append(compilerArguments, "-lm")
	if options.Target == "wasm32-wasi" {
		compilerArguments = append(compilerArguments, native_runtime.WasiLinkFlags(options)...)
	}
	command := exec.Command(compiler, compilerArguments...)
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		return fmt.Errorf("%w: %s", combinedOutputError, output)
	}
	return nil
}
