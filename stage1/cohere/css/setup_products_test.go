package css

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/toolchain"
	"github.com/system-inc/adamic/stage1/cohere/css/oracles"
)

var cssParserPreparedPrograms = make([]struct {
	once    sync.Once
	program cssParserProgram
	failed  string
}, len(mutants)+1)

// cssPlantedSetupFailure is how TestCssSetupFailuresNameTheFirst plants a failure in a shared setup's Once:
// ADAMIC_CSS_PLANTED_SETUP_FAILURE names the setup ("program" or "composition"), and its first caller fails.
func cssPlantedSetupFailure(test *testing.T, setup string) {
	test.Helper()
	if os.Getenv("ADAMIC_CSS_PLANTED_SETUP_FAILURE") == setup {
		test.Fatalf("planted: the %s setup fails", setup)
	}
}

// cssParserPreparedProgram lowers the parser, or one of its mutants, once per process. A lowering that fails inside the
// Once fails its caller; every later caller then fails naming the test that holds the real error, rather than taking
// the zero program on to look up a nameless product (#qbbmqfs).
func cssParserPreparedProgram(test *testing.T, mutation int) cssParserProgram {
	test.Helper()
	state := &cssParserPreparedPrograms[mutation+1]
	state.once.Do(func() {
		state.failed = test.Name()
		cssPlantedSetupFailure(test, "program")
		main, absolutePathError := filepath.Abs("main.ts")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		name, directory := "parser", filepath.Dir(main)
		if mutation >= 0 {
			name = fmt.Sprintf("mutant-%d", mutation)
			directory = cssParserTopPortDirectory(test, &mutants[mutation])
		}
		state.program = buildCssParserProgram(test, name, directory)
		state.failed = ""
	})
	if state.failed != "" {
		test.Fatalf(
			"the prepared css parser program %d failed earlier in this process, in %s (see that test's log)",
			mutation,
			state.failed,
		)
	}
	return state.program
}

func cssParserPreparedNative(test *testing.T, mutation int) string {
	test.Helper()
	return buildCssParserBinaries(test, []cssParserProgram{cssParserPreparedProgram(test, mutation)})[0]
}

// prepareCssParserCompilerProducts needs no oracle, even on a cold tree. The
// runtime comparison setup fetches the corpus independently after these products.
func prepareCssParserCompilerProducts(test *testing.T) {
	test.Helper()
	for mutation := -1; mutation < len(mutants); mutation++ {
		cssParserPreparedNative(test, mutation)
	}
	if runtime.GOOS == "darwin" {
		cssParserPreparedLeaks(test)
	}
}

func cssParserPreparedLeaks(test *testing.T) string {
	test.Helper()
	return buildCssParserUnsanitized(test, cssParserPreparedProgram(test, -1))
}

// Each Go oracle's key moves with the C or C++ compiler go builds it with, and with the C compiler's report, so a
// changed compiler misses rather than reading a product another one built.
func TestCssGoOraclesRekeyCompiler(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	compilers := oracles.CompilerConfiguration{
		CCompiler:         "clang",
		CPlusPlusCompiler: "clang++",
		Report:            "clang version 18.1.8",
	}
	for _, oracle := range []struct {
		name   string
		inputs func(oracles.CompilerConfiguration) build_cache.Inputs
	}{
		{"parser oracle", func(compilers oracles.CompilerConfiguration) build_cache.Inputs {
			return oracles.ParserOracleInputs("Go parser oracle", compilers)
		}},
		{"composition corpus oracle", func(compilers oracles.CompilerConfiguration) build_cache.Inputs {
			return oracles.CompositionOracleInputs(
				"css-composition-corpus-oracle",
				"stage1/cohere/css/testdata/composition_corpus_side_test.go",
				"internal/format/css/postcss/adamic_port_side_test.go",
				"./internal/format/css/postcss",
				compilers,
			)
		}},
		{"composition Go oracle", func(compilers oracles.CompilerConfiguration) build_cache.Inputs {
			return oracles.CompositionOracleInputs(
				"css-composition-go-oracle",
				"stage1/cohere/css/testdata/compose_side_test.go",
				"internal/format/css/adamic_compose_side_test.go",
				"./internal/format/css",
				compilers,
			)
		}},
	} {
		key := build_cache.NameKey(root, oracle.inputs(compilers))
		for _, other := range []oracles.CompilerConfiguration{
			{CCompiler: "gcc", CPlusPlusCompiler: "clang++", Report: compilers.Report},
			{CCompiler: "clang", CPlusPlusCompiler: "g++", Report: compilers.Report},
			{CCompiler: "clang", CPlusPlusCompiler: "clang++", Report: "clang version 19.1.7"},
		} {
			if otherKey := build_cache.NameKey(root, oracle.inputs(other)); otherKey == key {
				test.Fatalf("%s: compilers %+v kept its key %s", oracle.name, other, key[:12])
			}
		}
		test.Logf("%s key %s moves with CC, CXX and the C compiler's report", oracle.name, key[:12])
	}
}

// The compilers the Go oracles' keys name are read from toolchain.Environment, the environment go runs under, not from
// the caller's: with CC and CXX unset that is clang and clang++, which a reader of os.Getenv would key as empty while
// go ran clang, and a CC the caller sets moves the key.
// Not parallel: it sets the process's CC and CXX, which every other test's toolchain.Environment reads.
func TestCssGoOraclesKeyTheCompilersEnvironmentGivesGo(test *testing.T) {
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	test.Setenv("CC", "")
	test.Setenv("CXX", "")
	defaults := oracles.GoCompilerConfiguration()
	inputs := oracles.ParserOracleInputs("Go parser oracle", defaults)
	// clang and clang++ for the build's triple (toolchain.Compilers, #5xsd2ha).
	cCompiler, cPlusPlus := toolchain.Compilers(os.Environ())
	if !slices.Contains(inputs.Flags, "CC="+cCompiler) ||
		!slices.Contains(inputs.Flags, "CXX="+cPlusPlus) ||
		!slices.Contains(inputs.Toolchain, build_cache.CompilerReport("clang")) {
		test.Fatalf(
			"with CC and CXX unset, the parser oracle's key names %+v, want clang, clang++ and clang's report",
			defaults,
		)
	}
	test.Setenv("CC", "cc")
	moved := oracles.GoCompilerConfiguration()
	if moved.CCompiler != "cc" || moved.Report == defaults.Report {
		test.Fatalf("CC=cc read as %+v", moved)
	}
	if build_cache.NameKey(
		root,
		oracles.ParserOracleInputs("Go parser oracle", moved),
	) == build_cache.NameKey(root, inputs) {
		test.Fatal("CC=cc kept the parser oracle's key")
	}
	test.Logf("unset: %s and %s; CC=cc moves the key", defaults.CCompiler, defaults.CPlusPlusCompiler)
}

func TestProduct_CssParserParserLowered(test *testing.T) {
	test.Parallel()
	cssParserPreparedProgram(test, -1)
}
func TestProduct_CssParserParserNative(test *testing.T) {
	test.Parallel()
	cssParserPreparedNative(test, -1)
}
func TestProduct_CssParserCustomPropertyMutantLowered(test *testing.T) {
	test.Parallel()
	cssParserPreparedProgram(test, 0)
}
func TestProduct_CssParserCustomPropertyMutantNative(test *testing.T) {
	test.Parallel()
	cssParserPreparedNative(test, 0)
}
func TestProduct_CssParserCommentMutantLowered(test *testing.T) {
	test.Parallel()
	cssParserPreparedProgram(test, 1)
}
func TestProduct_CssParserCommentMutantNative(test *testing.T) {
	test.Parallel()
	cssParserPreparedNative(test, 1)
}
func TestProduct_CssParserClosingBraceMutantLowered(test *testing.T) {
	test.Parallel()
	cssParserPreparedProgram(test, 2)
}
func TestProduct_CssParserClosingBraceMutantNative(test *testing.T) {
	test.Parallel()
	cssParserPreparedNative(test, 2)
}

func TestProduct_CssCompositionLowered(test *testing.T) {
	test.Parallel()
	compositionLoweredProduct(test)
}
func TestProduct_CssCompositionNative(test *testing.T) {
	test.Parallel()
	compositionNativeProduct(test)
}
