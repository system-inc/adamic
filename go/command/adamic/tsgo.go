package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func build(path, output string, arguments []string) int {
	return buildWithNative(path, output, arguments, native.Build)
}

// programRegionRequested is the Program region's opt-in. It reads the environment, not the arguments,
// so it lives outside buildWithNative and isn't a word the command matches.
func programRegionRequested() bool {
	return os.Getenv("ADAMIC_PROGRAM_REGION") == "1"
}

func buildWithExports(path, output string, arguments []string, entryFunctions bool) int {
	return buildWithNativeExports(path, output, arguments, native.Build, entryFunctions)
}

func buildWithNative(
	path, output string,
	arguments []string,
	buildNative func(string, string, native_runtime.Options) error,
) int {
	return buildWithNativeExports(path, output, arguments, buildNative, false)
}

func buildWithNativeExports(
	path, output string,
	arguments []string,
	buildNative func(string, string, native_runtime.Options) error,
	entryFunctions bool,
) int {
	// native links from inside its own temporary build directory and removes it, so a relative -o would name a path
	// in there and the binary would go with it: the command exited 0 and left nothing (Language, Oct 26). Abs fails
	// only when the working directory can't be read, which is the machine, so 3 (#z1ba56x's ruling).
	absoluteOutput, absoluteError := filepath.Abs(output)
	if absoluteError != nil {
		// Ignored: exit 3 already reports the machine's failure, and stderr is the only place left to say why.
		fmt.Fprintf(os.Stderr, "adamic: -o %s: %v\n", output, absoluteError)
		return 3
	}
	options := native_runtime.Options{Release: true, ProgramRegion: programRegionRequested()}
	archive := ""
	explain := false
	reactor := false
	abiPath := ""
	names := []string{}
	format, formatGiven := lower.ModuleFormatEcmaScript, false
	for index := 0; index < len(arguments); index++ {
		switch arguments[index] {
		case "--target":
			index++
			if index >= len(arguments) || options.Target == "wasm32-wasi" || arguments[index] != "wasm32-wasi" {
				// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
				fmt.Fprintln(os.Stderr, usage)
				return 2
			}
			options.Target = arguments[index]
		case "--explain-checks":
			explain = true
		case "--reactor":
			reactor = true
		case "--export", "--abi-json":
			flag := arguments[index]
			index++
			if index >= len(arguments) {
				// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
				fmt.Fprintln(os.Stderr, usage)
				return 2
			}
			if flag == "--export" {
				names = append(names, arguments[index])
				reactor = true
			} else {
				abiPath = arguments[index]
			}
		case "--count":
			options.Count = true
		case "--debug":
			options.Debug = true
		case "--sanitize":
			options.Sanitize = true
		case "--tsgo":
			index++
			if index >= len(arguments) || archive != "" {
				// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
				fmt.Fprintln(os.Stderr, usage)
				return 2
			}
			archive = arguments[index]
		case "--module-format":
			index++
			if index >= len(arguments) || formatGiven {
				// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
				fmt.Fprintln(os.Stderr, usage)
				return 2
			}
			declared, known := moduleFormats[arguments[index]]
			if refusal, refused := moduleFormatRefusals[arguments[index]]; refused {
				// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
				fmt.Fprintln(os.Stderr, refusal)
				return 2
			}
			if !known {
				// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
				fmt.Fprintln(os.Stderr, usage)
				return 2
			}
			format, formatGiven = declared, true
		default:
			// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
			fmt.Fprintln(os.Stderr, usage)
			return 2
		}
	}
	if (reactor || abiPath != "") && options.Target != "wasm32-wasi" {
		// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "adamic: export ABI requires wasm32-wasi")
		return 1
	}
	if options.Target == "wasm32-wasi" && archive != "" {
		// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "adamic: --tsgo is not supported for wasm32-wasi")
		return 1
	}
	if options.Debug {
		entry, absolutePathError := filepath.Abs(path)
		if absolutePathError != nil {
			// Ignored: exit 3 already reports the machine's failure, and stderr is the only place left to say why.
			fmt.Fprintf(os.Stderr, "adamic: %v\n", absolutePathError)
			return 3
		}
		options.DebugDirectory = filepath.Dir(entry)
	}
	if validateOptionsError := native_runtime.ValidateOptions(options); validateOptionsError != nil {
		// Ignored: the exit code below already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintf(os.Stderr, "adamic: %v\n", validateOptionsError)
		return compilerErrorExit(validateOptionsError)
	}
	// Before the program is compiled, so a machine without a tool the build runs hears which and how to install it in
	// seconds, rather than exec's own words once lowering is done (missing_tool_error.go).
	if missingToolError := missingTool(options, machineToolSearch()); missingToolError != nil {
		// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
		fmt.Fprintf(os.Stderr, "adamic: %v\n", missingToolError)
		return 1
	}
	var program *ir.Program
	var code int
	handler := -1
	var exports []native.AbiExport
	if options.Target == "wasm32-wasi" {
		program, exports, code = compileExportsWith(path, names, entryFunctions, format)
		if program != nil && len(exports) == 0 && !reactor {
			// An export alias is outside the per-function crossing set (go/compiler/native/wasm/README.md), but an
			// aliased handleRequest still selects the request `ABI`, as it did before those exports.
			program, handler, code = compileWasi(path, format)
		}
		reactor = reactor || len(exports) > 0
		options.Request = reactor || handler >= 0
	} else {
		program, code = compileLibrary(path, archive != "", options.Debug, format)
	}
	if program == nil {
		return code
	}
	if explain {
		if explainError := explainPredicateChecks(os.Stderr, program); explainError != nil {
			return writeFailed("the check explanation", explainError)
		}
	}
	var buildError error
	if native.UsesTsGo(program) {
		if archive == "" {
			// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "adamic: tsgo requires a linked checker archive; build with --tsgo <archive>")
			return 1
		}
		source, renderError := native.TsGoC(program)
		if renderError != nil {
			buildError = renderError
		} else {
			buildError = native.BuildTsGo(source, absoluteOutput, archive, options)
		}
	} else if native.UsesApple(program) {
		buildError = native.BuildApple(native.C(program), absoluteOutput, options)
	} else {
		var source string
		if options.Target == "wasm32-wasi" {
			if reactor {
				source, buildError = native.WasiExports(program, exports)
			} else {
				source, buildError = native.Wasi(program, handler)
			}
		} else {
			source = native.CWithOptions(program, native.EmitOptions{Options: options})
		}
		if buildError == nil {
			buildError = buildNative(source, absoluteOutput, options)
		}
	}
	if buildError != nil {
		// Ignored: the exit code below already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintf(os.Stderr, "adamic: %v\n", buildError)
		return compilerErrorExit(buildError)
	}
	if abiPath != "" {
		table, abiTableError := json.MarshalIndent(native.AbiTable{Version: 1, Exports: exports}, "", "  ")
		if abiTableError == nil {
			abiTableError = os.WriteFile(abiPath, append(table, '\n'), 0o644)
		}
		if abiTableError != nil {
			// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
			fmt.Fprintf(os.Stderr, "adamic: ABI JSON: %v\n", abiTableError)
			return 1
		}
	}
	return 0
}
