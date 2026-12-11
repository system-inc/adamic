package native

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	bridge "github.com/system-inc/adamic/go/compiler/bridge/typescript_go"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// splitCorpus is the oracle's programs a split build is held to the one call's bytes over: of each family of them, by
// the first word of its name, the first that builds. Async, closures, the node host, regions and the runtime's features
// are among them. None stage 0 lowers links the regexp compiler's archive, so splitRegexpCompiler joins them.
var splitCorpus = []string{
	"async_catch_return.a", "library_array_copy.a", "graph_regions_accessor.a", "node_buffer_bom.a",
	"method_closures.a", "json_decode_coverage_arrays.a", "environment_array.a",
	"borrow_chain_argument.a", "records_census.a", "class_as_interface.a", "nested_array.a", "map_foreach_arrays.a",
	"namespaces.a", "string_append.a", "getters_census_binary_function.a", "census_append_overload.a", "regexp.a",
	"typed_arrays_float64array.a", "optional_after_call_193.a", "host_array_predicate.a", "scout_boxed_scalar_fields.a",
	"cast_class.a", "reuse.a", "enums.a", "search_from.a", "coverage_plain_view.a", "conditions_array.a", "arguments.a",
	"set_foreach_arrays.a", "overload_ancestor_directory.a", "entries_checked_boolean.a", "normalize.a",
	"nbody_base_writes.a", "process_bad_code.a", "label_block_break_async.a", "devirtualize.a",
	"route_targets_accessor.a", "generic_arrow_object_shapes.a", "array_from.a", "weak_narrowed.a",
}

// splitRegexpCompiler is C that compiles a RegExp at run time, so its build links the regexp compiler's archive
// (regexp_constructor_archive_test.go's split source, shortened).
const splitRegexpCompiler = `#define ADAMIC_REGEXP_RUNTIME_COMPILER 1
#include "adamic.h"
#include <stdio.h>
#include <string.h>
int main(int argc, char **argv) {
	adamic_start(argc, argv);
	adamic_string *pattern = adamic_string_allocate(3), *flags = adamic_string_allocate(2);
	memcpy((char *)pattern->bytes, "a/b", 3);
	memcpy((char *)flags->bytes, "ig", 2);
	adamic_object *compiled = adamic_regex_compile_new(pattern, flags);
	adamic_release(pattern);
	adamic_release(flags);
	if (compiled == NULL) {
		adamic_uncaught();
	}
	adamic_release(compiled);
	return 0;
}
`

// splitBuilds are the builds each program of the corpus is made as: a release, a shipped release (ThinLTO, whose code
// generation runs in the link), Debug (absolute inputs, the line tables), and both sanitized builds, whose debug info
// and check metadata the binary carries.
var splitBuilds = []struct {
	name    string
	options native_runtime.Options
}{
	{"release", native_runtime.Options{}},
	{"shipped release", native_runtime.Options{Release: true}},
	{"debug", native_runtime.Options{Debug: true}},
	{"sanitized", native_runtime.Options{Sanitize: true}},
	{"thread sanitized", native_runtime.Options{ThreadSanitize: true}},
}

// splitBuilt is what one build made: the binary's bytes, or the error it failed with and clang's exit code.
type splitBuilt struct {
	binary   []byte
	failure  string
	exitCode int
}

// buildOneCallAndSplit builds source as options say twice, as one clang call that compiles and links (the build off
// macOS before #2r9xhqs, BuildLean's still) and as a compile and then a link, in the same build directory and to the
// same output, so the two differ by the split alone. Each is linkOne as Build reaches it, with Build's flags and its
// runtime.
func buildOneCallAndSplit(test *testing.T, source string, options native_runtime.Options) (splitBuilt, splitBuilt) {
	test.Helper()
	return buildOneCallAndSplitWith(test, source, options, native_runtime.Flags(options))
}

// buildOneCallAndSplitWith is buildOneCallAndSplit with flags in place of options' own.
func buildOneCallAndSplitWith(
	test *testing.T,
	source string,
	options native_runtime.Options,
	flags []string,
) (splitBuilt, splitBuilt) {
	test.Helper()
	library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource("", source, options)
	if runtimeLibraryForSourceError != nil {
		test.Fatal(runtimeLibraryForSourceError)
	}
	jobserver, defaultJobserverError := native_runtime.DefaultJobserver()
	if defaultJobserverError != nil {
		test.Fatal(defaultJobserverError)
	}
	root := test.TempDir()
	directory, output := filepath.Join(root, "build"), filepath.Join(root, "program")
	build := func(oneCall bool) splitBuilt {
		if createDirectoryError := os.Mkdir(directory, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		// The next build makes the directory and writes output again, so either left behind fails the test.
		defer func() {
			if removeError := os.Remove(output); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
				test.Error(removeError)
			}
			if removeError := os.RemoveAll(directory); removeError != nil {
				test.Error(removeError)
			}
		}()
		linkOneError := linkOne(
			directory,
			native_runtime.CompilerName(options),
			source,
			output,
			options,
			flags,
			library,
			jobserver,
			func(directory string) ([]string, error) {
				return regexpCompilerLinkFlags(source, options, directory)
			},
			objectKeyer(options.NotesWriter()),
			oneCall,
		)
		return splitResult(test, output, linkOneError)
	}
	return build(true), build(false)
}

// splitResult reads what a build at output made, or the failure it returned.
func splitResult(test *testing.T, output string, sourceError error) splitBuilt {
	test.Helper()
	if sourceError != nil {
		built := splitBuilt{failure: sourceError.Error(), exitCode: -1}
		var exit *exec.ExitError
		if errors.As(sourceError, &exit) {
			built.exitCode = exit.ExitCode()
		}
		return built
	}
	binary, readError := os.ReadFile(output)
	if readError != nil {
		test.Fatal(readError)
	}
	return splitBuilt{binary: binary}
}

// splitDifference says how the split's build differs from the one call's, or "" when they are the same: the same bytes,
// or the same failure with the same exit code.
func splitDifference(oneCall, split splitBuilt) string {
	if oneCall.failure != split.failure || oneCall.exitCode != split.exitCode {
		return fmt.Sprintf(
			"the one call failed with exit code %d and %q, the split with exit code %d and %q",
			oneCall.exitCode,
			oneCall.failure,
			split.exitCode,
			split.failure,
		)
	}
	if bytes.Equal(oneCall.binary, split.binary) {
		return ""
	}
	first, differing := -1, 0
	for offset := range min(len(oneCall.binary), len(split.binary)) {
		if oneCall.binary[offset] != split.binary[offset] {
			differing++
			if first < 0 {
				first = offset
			}
		}
	}
	return fmt.Sprintf(
		"the binaries differ: %d and %d bytes, %d of the shared ones differing, the first at byte %d",
		len(oneCall.binary),
		len(split.binary),
		differing,
		first,
	)
}

// splitCorpusSource is the C of the oracle program named name.
func splitCorpusSource(test *testing.T, name string) string {
	test.Helper()
	source, splitCorpusLoweredError := splitCorpusLowered(name)
	if splitCorpusLoweredError != nil {
		test.Fatal(splitCorpusLoweredError)
	}
	return source
}

// splitCorpusLowered is the C of the oracle program named name, or why it couldn't be made.
func splitCorpusLowered(name string) (string, error) {
	checked, loadError := load.Load([]string{filepath.Join("..", "..", "tests", "oracle", "testdata", name)})
	if loadError != nil {
		return "", loadError
	}
	program, lowerError := lower.Lower(context.Background(), checked)
	if lowerError != nil {
		return "", lowerError
	}
	return C(program), nil
}

// splitCorpusSources are the names of the programs a split build is held to the one call's bytes over, splitCorpus and
// splitRegexpCompiler, and their C, lowered once for the five build kinds' tests to share.
var splitCorpusSources = sync.OnceValues(func() ([][2]string, error) {
	programs := [][2]string{}
	for _, name := range splitCorpus {
		source, splitCorpusLoweredError := splitCorpusLowered(name)
		if splitCorpusLoweredError != nil {
			return nil, fmt.Errorf("%s: %w", name, splitCorpusLoweredError)
		}
		programs = append(programs, [2]string{name, source})
	}
	programs = append(programs, [2]string{"regexp compiler", splitRegexpCompiler})
	// The corpus is held to what it says it reaches, so a fixture renamed or rewritten can't quietly narrow it.
	var regexpCompiler int
	var features int
	for _, program := range programs {
		if regexpCompilerSource(program[1]) {
			regexpCompiler++
		}
		if len(native_runtime.Features(program[1])) > 0 {
			features++
		}
	}
	if regexpCompiler == 0 || features == 0 {
		return nil, fmt.Errorf(
			"of %d programs, %d link the regexp compiler and %d turn on a runtime feature; the corpus needs both",
			len(programs),
			regexpCompiler,
			features,
		)
	}
	return programs, nil
})

// testSplitCorpus holds the programs of the corpus from first up to last, built as build says, split to the one call's
// binary byte for byte. A last past the corpus's end is its end.
func testSplitCorpus(test *testing.T, build native_runtime.Options, first, last int) {
	programs, splitCorpusSourcesError := splitCorpusSources()
	if splitCorpusSourcesError != nil {
		test.Fatal(splitCorpusSourcesError)
	}
	for _, program := range programs[first:min(last, len(programs))] {
		test.Run(program[0], func(test *testing.T) {
			test.Parallel()
			oneCall, split := buildOneCallAndSplit(test, program[1], build)
			if oneCall.failure != "" {
				test.Errorf("the one call failed: %s", oneCall.failure)
			}
			if difference := splitDifference(oneCall, split); difference != "" {
				test.Error(difference)
			}
		})
	}
}

// Compiling main.c to main.o and then linking it makes the one call's binary, byte for byte (#2r9xhqs): the split
// exists so the compile's object can be cached, which it can only be if the split itself changes nothing. Over the
// oracle's programs, one of each family, as a release, a shipped release, Debug, and both sanitized builds, a test for
// each build kind so each stays in a test's time on a runner (Compiler, on step 1); the whole binary equal covers the
// Debug builds' line and file tables. Mutants, each red: a compile flag left off the compile (the prefix maps, so the
// build directory reaches the debug info), and the compile's flags left off the link.
func TestACompiledThenLinkedProgramIsTheOneCallProgram(test *testing.T) {
	test.Parallel()
	testSplitCorpus(test, splitBuilds[0].options, 0, len(splitCorpus)+1)
}

// The same, as a shipped release, whose code generation ThinLTO runs in the link, the slowest build kind, so its corpus
// is held in two tests: the first half here.
func TestACompiledThenLinkedShippedProgramIsTheOneCallProgram(test *testing.T) {
	test.Parallel()
	testSplitCorpus(test, splitBuilds[1].options, 0, len(splitCorpus)/2)
}

// The same, as a shipped release: the second half of the corpus, the regexp compiler's program among it.
func TestACompiledThenLinkedShippedProgramIsTheOneCallProgramToo(test *testing.T) {
	test.Parallel()
	testSplitCorpus(test, splitBuilds[1].options, len(splitCorpus)/2, len(splitCorpus)+1)
}

// The same, as a Debug build.
func TestACompiledThenLinkedDebugProgramIsTheOneCallProgram(test *testing.T) {
	test.Parallel()
	testSplitCorpus(test, splitBuilds[2].options, 0, len(splitCorpus)+1)
}

// The same, as a sanitized build.
func TestACompiledThenLinkedSanitizedProgramIsTheOneCallProgram(test *testing.T) {
	test.Parallel()
	testSplitCorpus(test, splitBuilds[3].options, 0, len(splitCorpus)+1)
}

// The same, as a thread sanitized build.
func TestACompiledThenLinkedThreadSanitizedProgramIsTheOneCallProgram(test *testing.T) {
	test.Parallel()
	testSplitCorpus(test, splitBuilds[4].options, 0, len(splitCorpus)+1)
}

// splitFaults are C a program's source ends with that fails its build: under -Werror (a variable used before it may be
// set, from -Wall; a zero-length array, from -pedantic), as plain C (a name nothing declares), and at the link (a
// function nothing defines, called from one kept as used, so ThinLTO can't drop the call as dead).
var splitFaults = []struct {
	name string
	code string
}{
	{"maybe unset", "int adamic_split_unset(int value) { int unset; if (value) { unset = 1; } return unset; }\n"},
	{"pedantic", "int adamic_split_pedantic[0];\n"},
	{"undeclared", "int adamic_split_undeclared(void) { return adamic_split_nowhere; }\n"},
	{
		"undefined",
		"int adamic_split_missing(void);\n__attribute__((used)) int adamic_split_link(void) { return adamic_split_missing(); }\n",
	},
}

// oneCallObject is the object a one-call build compiles main.c to and links, a temporary file of clang's, which a
// link's error names by its path, or under ThinLTO as the link's output's prefix and the object's name
// under the temporary directory (`$TMPDIR/program.lto.main-<random>.o`, where the split's reads program.lto.main.o).
var oneCallObject = regexp.MustCompile(`(?:\S*/)?([^\s/]*)main-[0-9A-Za-z]+\.o\b`)

// A build that fails fails the same way split as in one call: the same error, clang's diagnostics in it, and the same
// exit code, under -Werror, as plain C and at the link (Compiler's condition 3 on #2r9xhqs: a build that fails in one
// call and passes split would be a wrong pass). The one place they may differ is the object a link's error names:
// clang's temporary `$TMPDIR/main-<random>.o` in one call, random per build, and main.o split, so that name is read as
// main.o in both. Mutant, red: the compile's -Werror left off (the split compile passes what the one call refuses).
func TestACompiledThenLinkedProgramFailsAsTheOneCallFails(test *testing.T) {
	test.Parallel()
	source := splitCorpusSource(test, "arguments.a")
	for _, fault := range splitFaults {
		test.Run(fault.name, func(test *testing.T) {
			test.Parallel()
			for _, build := range splitBuilds {
				oneCall, split := buildOneCallAndSplit(test, source+fault.code, build.options)
				if oneCall.failure == "" || oneCall.exitCode <= 0 {
					test.Fatalf(
						"%s: the one call didn't fail with an exit code: %d %q",
						build.name,
						oneCall.exitCode,
						oneCall.failure,
					)
				}
				oneCall.failure = oneCallObject.ReplaceAllString(oneCall.failure, "${1}main.o")
				if difference := splitDifference(oneCall, split); difference != "" {
					test.Errorf("%s: %s", build.name, difference)
				}
			}
		})
	}
}

// A checker build (BuildTsGo) compiled to main.o and then linked is the one call's binary too, release, shipped
// release, Debug and sanitized, linking a checker archive of the `ABI`'s stubs. One top-level test a build kind, as the
// program's equality tests are (7d4f816c), so each fits a test's time on a runner: the four built one after another in
// one test took 43 s on the line (#s3dce49, go/compiler/native#1). Mutant, red: the compile's flags left off the
// checker's link.
func TestACompiledThenLinkedCheckerIsTheOneCallChecker(test *testing.T) {
	test.Parallel()
	compiledThenLinkedCheckerIsTheOneCall(test, 0)
}

func TestACompiledThenLinkedShippedCheckerIsTheOneCallChecker(test *testing.T) {
	test.Parallel()
	compiledThenLinkedCheckerIsTheOneCall(test, 1)
}

func TestACompiledThenLinkedDebugCheckerIsTheOneCallChecker(test *testing.T) {
	test.Parallel()
	compiledThenLinkedCheckerIsTheOneCall(test, 2)
}

func TestACompiledThenLinkedSanitizedCheckerIsTheOneCallChecker(test *testing.T) {
	test.Parallel()
	compiledThenLinkedCheckerIsTheOneCall(test, 3)
}

// compiledThenLinkedCheckerIsTheOneCall builds splitBuilds[index] as a checker, once in one call and once compiled then
// linked, against its own checker archive of the `ABI`'s stubs, and holds the two to the same binary.
func compiledThenLinkedCheckerIsTheOneCall(test *testing.T, index int) {
	test.Helper()
	source := "#include \"tsgo_runtime.h\"\n" + splitCorpusSource(test, "arguments_length_extended.a")
	directory := test.TempDir()
	var stubs strings.Builder
	seen := map[string]bool{}
	for _, match := range regexp.MustCompile(`\b(tsgo_[a-z_]+)\(`).FindAllStringSubmatch(string(bridge.Header), -1) {
		if !seen[match[1]] {
			seen[match[1]] = true
			stubs.WriteString("void " + match[1] + "(void) {}\n")
		}
	}
	if writeError := os.WriteFile(
		filepath.Join(directory, "stubs.c"),
		[]byte(stubs.String()),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	compiler, pathError := toolchain.Path("clang")
	if pathError != nil {
		test.Fatal(pathError)
	}
	if output, combinedOutputError := toolchain.CommandIn(
		directory,
		compiler,
		"-g",
		"-c",
		"stubs.c",
		"-o",
		"stubs.o",
	).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("stubs: %v\n%s", combinedOutputError, output)
	}
	if output, combinedOutputError := toolchain.CommandIn(
		directory,
		native_runtime.ArchiverName(compiler),
		"rcs",
		"checker.a",
		"stubs.o",
	).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("archive: %v\n%s", combinedOutputError, output)
	}
	output := filepath.Join(directory, "checker")
	build := splitBuilds[index]
	var built [2]splitBuilt
	for which, oneCall := range []bool{true, false} {
		built[which] = splitResult(
			test,
			output,
			buildTsGo(source, output, filepath.Join(directory, "checker.a"), build.options, oneCall),
		)
		// The next build is judged by the binary it writes, never by the one before it left behind; a build that
		// failed left none.
		if removeError := os.Remove(output); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			test.Fatal(removeError)
		}
	}
	if built[0].failure != "" {
		test.Errorf("%s: the one call failed: %s", build.name, built[0].failure)
	}
	if difference := splitDifference(built[0], built[1]); difference != "" {
		test.Errorf("%s: %s", build.name, difference)
	}
}

// A program given flags only a link reads builds split as in one call: -Wl,--wrap= as stdout columns' probes give it,
// -Xlinker with its argument, and -l, which a compile under -Werror refuses as unused. Release and sanitized, the
// binary the one call's. Mutant, red: the compile given every flag (compileOnlyFlags dropped).
func TestACompiledThenLinkedProgramTakesFlagsOnlyALinkReads(test *testing.T) {
	test.Parallel()
	source := splitCorpusSource(test, "arguments.a")
	for _, build := range []struct {
		name    string
		options native_runtime.Options
	}{{"release", native_runtime.Options{}}, {"sanitized", native_runtime.Options{Sanitize: true}}} {
		test.Run(build.name, func(test *testing.T) {
			test.Parallel()
			flags := append(
				native_runtime.Flags(build.options),
				"-Wl,--wrap=adamic_split_test_unreferenced",
				"-Xlinker",
				"--as-needed",
				"-lm",
			)
			oneCall, split := buildOneCallAndSplitWith(test, source, build.options, flags)
			if oneCall.failure != "" {
				test.Fatalf("the one call failed: %s", oneCall.failure)
			}
			if difference := splitDifference(oneCall, split); difference != "" {
				test.Error(difference)
			}
		})
	}
}
