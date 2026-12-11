package native

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/compiler/bridge/typescript_go/spec"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// checkerArchive is the checker archive's name on a link line: a link to it in the directory clang links from, so the
// line names no place on this machine, as Build's names the runtime archive through a link (#m27xj48: on macOS a
// checker build's debug map named the archive by its absolute path, so the binary differed with where it was built).
const checkerArchive = "checker.a"

func UsesTsGo(program *ir.Program) bool {
	for _, function := range program.Functions {
		if _, found := spec.Name(function.Name); found {
			return true
		}
	}
	return false
}

// TsGoC replaces only the compiler-generated library bodies. Kept here so
// this unit does not edit the shared emitter. Signatures, calls, snapshots and
// cleanup remain the ordinary emitter's output. The library contracts borrow
// inputs, mutate no Adamic value and return fresh values, as the IR bodies say.
// A changed emitter layout is an error, never a guessed replacement.
func TsGoC(program *ir.Program) (string, error) {
	source := C(program)
	emitter := &emitter{program: program, regions: planRegions(program)}
	for index, function := range program.Functions {
		name, found := spec.Name(function.Name)
		if !found {
			continue
		}
		for _, inRegion := range emitter.regionVariants(index) {
			emitter.inRegion = inRegion
			signature := "static " + emitter.signature(index) + " {\n"
			if strings.Count(source, signature) != 1 {
				return "", fmt.Errorf("native: missing unique %s library body", name)
			}
			start := strings.Index(source, signature) + len(signature)
			end := strings.Index(source[start:], "\n}\n")
			if end < 0 {
				return "", fmt.Errorf("native: missing end of %s library body", name)
			}
			arguments := []string{}
			if inRegion {
				arguments = append(arguments, "region")
			}
			for _, parameter := range function.Parameters {
				if !program.Locals[parameter].Borrowed && program.Locals[parameter].Type.IsReference() {
					return "", fmt.Errorf("native: library parameter is not borrowed")
				}
				arguments = append(arguments, emitter.localName(parameter))
			}
			runtimeName := map[string]string{
				"tsgoProgram":   "program",
				"tsgoQuery":     "query",
				"tsgoRelease":   "release",
				"tsgoTypeParts": "type_parts",
				"tsgoInspect":   "inspect",
			}[name]
			if inRegion {
				if name != "tsgoQuery" {
					return "", fmt.Errorf("native: unexpected region version of %s", name)
				}
				runtimeName += "_in"
			}
			body := "\t" + stackCheck(function.Name) + ";\n\t"
			if function.Returns != 0 {
				body += "return "
			}
			body += "adamic_tsgo_" + runtimeName + "(" + strings.Join(arguments, ", ") + ");"
			source = source[:start] + body + source[start+end:]
		}
	}
	return "#include \"tsgo_runtime.h\"\n" + source, nil
}

// BuildTsGo is the native build with an explicitly selected checker archive.
// The public `ABI` header is embedded beside the archive's source, never copied
// from cgo's generated implementation header.
func BuildTsGo(source, output, archive string, options native_runtime.Options) error {
	return buildTsGo(source, output, archive, options, false)
}

// buildTsGo compiles main.c to main.o and then links it, as linkOne does. oneCall has a build off macOS compile and
// link it in one clang call instead, as it did before the split (#2r9xhqs), only so
// TestACompiledThenLinkedCheckerIsTheOneCallChecker can hold the split's binary to the one call's bytes.
func buildTsGo(source, output, archive string, options native_runtime.Options, oneCall bool) error {
	absoluteArchive, checkerArchivePathError := checkerArchivePath(archive)
	if checkerArchivePathError != nil {
		return checkerArchivePathError
	}
	jobserver, defaultJobserverError := native_runtime.DefaultJobserver()
	if defaultJobserverError != nil {
		return defaultJobserverError
	}
	directory, temporaryDirectoryError := os.MkdirTemp("", "adamic-tsgo-")
	if temporaryDirectoryError != nil {
		return temporaryDirectoryError
	}
	// Ignored: the link below has already written the output or failed, and a leftover adamic-tsgo- directory under the
	// system's temporary directory holds nothing a later build reads.
	defer os.RemoveAll(directory)
	if writeError := os.WriteFile(filepath.Join(directory, "main.c"), []byte(source), 0o644); writeError != nil {
		return writeError
	}
	library, tsgoRuntimeLibraryError := tsgoRuntimeLibrary(source, options)
	if tsgoRuntimeLibraryError != nil {
		return tsgoRuntimeLibraryError
	}
	// Relative input names keep sanitizer metadata and linker debug maps placeless.
	if symlinkError := os.Symlink(filepath.Dir(library), filepath.Join(directory, "runtime")); symlinkError != nil {
		return symlinkError
	}
	if symlinkError := os.Symlink(absoluteArchive, filepath.Join(directory, checkerArchive)); symlinkError != nil {
		return symlinkError
	}
	absoluteOutput, absolutePathError := filepath.Abs(output)
	if absolutePathError != nil {
		return absolutePathError
	}
	flags := append(
		append(tsgoFlags(source, options), native_runtime.PrefixMaps(directory, "/adamic-build")...),
		native_runtime.PrefixMaps(filepath.Dir(library), "/adamic-runtime")...,
	)
	flags = append(flags, "-I", "runtime")
	// main.c is compiled first and linked as main.o, for linkOne's reasons: on macOS so the debug map names it main.o
	// alone, and elsewhere so the compile is a step of its own, the binary the one call's bytes.
	program := "main.c"
	if native_runtime.DarwinBuild() || !oneCall {
		compile := native_runtime.ClangIn(
			directory,
			native_runtime.CompilerName(options),
			append(compileOnlyFlags(flags), "-c", program, "-o", "main.o")...,
		)
		var combined []byte
		var compiling time.Duration
		if holdError := jobserver.Hold(func() error {
			return native_runtime.Timed(
				&compiling,
				func() (combinedOutputError error) {
					combined, combinedOutputError = compile.CombinedOutput()
					return combinedOutputError
				},
			)
		}); holdError != nil {
			return fmt.Errorf("native: clang with checker archive failed: %w\n%s", holdError, combined)
		}
		native_runtime.BuildLog("cCompile", "main.c", "", "off", compiling)
		if changeTimesError := os.Chtimes(
			filepath.Join(directory, "main.o"),
			time.Unix(0, 0),
			time.Unix(0, 0),
		); changeTimesError != nil {
			return changeTimesError
		}
		program = "main.o"
	}
	arguments := append(linkFlags(slices.Clone(flags), options), "-o", absoluteOutput, program)
	arguments = append(arguments, native_runtime.RuntimeLinkFlags(filepath.Join("runtime", filepath.Base(library)))...)
	arguments = append(append(arguments, checkerArchive, "-lm", "-lpthread", "-ldl"), objectPrefixFlags()...)
	command := native_runtime.ClangIn(directory, native_runtime.CompilerName(options), arguments...)
	var combined []byte
	var building time.Duration
	if holdError := jobserver.Hold(func() error {
		return native_runtime.Timed(
			&building,
			func() (combinedOutputError error) {
				combined, combinedOutputError = command.CombinedOutput()
				return combinedOutputError
			},
		)
	}); holdError != nil {
		return fmt.Errorf("native: clang with checker archive failed: %w\n%s", holdError, combined)
	}
	// As linkOne's: a link alone is a cLink, and one call that compiles and links is a cBuild.
	kind := "cBuild"
	if program == "main.o" {
		kind = "cLink"
	}
	native_runtime.BuildLog(kind, filepath.Base(absoluteOutput), "", "off", building)
	return nil
}

// checkerArchivePath is archive, a path from the working directory, as the absolute path a link to it in a build
// directory needs; only that link ever holds it.
func checkerArchivePath(archive string) (string, error) {
	absoluteArchive, absolutePathError := filepath.Abs(archive)
	if absolutePathError != nil {
		return "", absolutePathError
	}
	if _, statError := os.Stat(absoluteArchive); statError != nil {
		return "", fmt.Errorf("native: checker archive: %w", statError)
	}
	return absoluteArchive, nil
}

// tsgoFlags compiles the checker-archive build. tsgo_runtime.h, included first, brings adamic.h in
// before main.c's own #defines, so the program's features come as flags, as they do for the runtime
// library.
func tsgoFlags(source string, options native_runtime.Options) []string {
	return append(native_runtime.SourceFlags(source, options), "-DADAMIC_TSGO")
}

// The checker bridge has its own runtime key: its `ABI` header and ADAMIC_TSGO
// change the objects, while the selected Go archive changes only the final link.
func tsgoRuntimeLibrary(source string, options native_runtime.Options) (string, error) {
	if validateOptionsError := native_runtime.ValidateOptions(options); validateOptionsError != nil {
		return "", validateOptionsError
	}
	return splitTsGoRuntime(source, options)
}
