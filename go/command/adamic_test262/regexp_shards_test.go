package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/native/runtime_products"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/wasitest"
)

func regExpRunnerShard(test *testing.T, corpus, name string, want outcomeKind) {
	test.Helper()
	engine := regExpRunnerEngine(test, corpus)
	one := regExpFixture(test, corpus, name)
	got := engine.attempt(one)
	if got.Kind != want {
		test.Fatalf("%s: %+v", name, got)
	}
	if want != outcomePass {
		test.Logf("%s: %s", name, got.Reason)
		if original := engine.originalRegExp(one); original.Exit != 0 || crashedExecution(original) {
			test.Fatalf("refusal fixture is invalid on untouched Node: %+v", original)
		}
		return
	}
}

func TestRegExpRunnerMetadata(test *testing.T) {
	test.Parallel()
	regExpRunnerShard(test, "testdata/regexp", "metadata", outcomePass)
}
func TestRegExpRunnerUtilities(test *testing.T) {
	test.Parallel()
	regExpRunnerShard(test, "testdata/regexp", "utilities", outcomePass)
}
func TestRegExpRunnerConstruction(test *testing.T) {
	test.Parallel()
	regExpRunnerShard(test, "testdata/regexp", "construction", outcomeRefused)
}
func TestRegExpRunnerSyntaxFlags(test *testing.T) {
	test.Parallel()
	regExpRunnerShard(test, "testdata/regexp-syntax", "flags", outcomeRefused)
}
func TestRegExpRunnerSyntaxPattern(test *testing.T) {
	test.Parallel()
	regExpRunnerShard(test, "testdata/regexp-syntax", "pattern", outcomeRefused)
}
func TestRegExpRunnerConstructorClone(test *testing.T) {
	test.Parallel()
	regExpRunnerShard(test, "testdata/regexp-constructor-errors", "clone", outcomeRefused)
}
func TestRegExpRunnerConstructorDeclaration(test *testing.T) {
	test.Parallel()
	regExpRunnerShard(test, "testdata/regexp-constructor-errors", "declaration", outcomeRefused)
}
func TestRegExpRunnerConstructorLegacy(test *testing.T) {
	test.Parallel()
	regExpRunnerShard(test, "testdata/regexp-constructor-errors", "legacy", outcomeRefused)
}

// regExpRunnerWasiShard runs one RegExp runner fixture on wasm32-wasi. It skips unless ADAMIC_ORACLE_WASI is 1, the
// setting its product, TestProduct_RegExpRunnerWasi, skips on, so the archive it reads is built wherever it runs; opted
// in without WASI_SYSROOT it fails (#8me201p). Mutant: the Require dropped, so a run without the setting looks the
// archive up and fails "not built ahead".
func regExpRunnerWasiShard(test *testing.T, name string) {
	test.Helper()
	wasitest.Require(test, runtime_products.OracleWasi)
	engine := regExpCompilerEngine(test, "testdata/regexp")
	one := regExpFixture(test, engine.test262, name)
	if writeError := os.WriteFile(
		filepath.Join(engine.work, "program.a"),
		[]byte(one.Program),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	regExpWasiAgrees(test, engine, one)
}
func TestRegExpRunnerMetadataWasi(test *testing.T) {
	test.Parallel()
	regExpRunnerWasiShard(test, "metadata")
}
func TestRegExpRunnerUtilitiesWasi(test *testing.T) {
	test.Parallel()
	regExpRunnerWasiShard(test, "utilities")
}

func regExpWasiAgrees(test testing.TB, engine *engine, one classified) {
	test.Helper()
	options := native_runtime.Options{Target: "wasm32-wasi"}
	directory, request := regExpRunnerRuntime(test, options)
	source := filepath.Join(engine.work, "program.a")
	compiled := engine.compiler.compile(source)
	if compiled.Exit != 0 {
		test.Fatalf("WASI lowering: %+v", compiled)
	}
	if features := native_runtime.Features(compiled.Stdout); len(features) != 0 {
		test.Fatalf("undeclared RegExp runner runtime features: %v", features)
	}
	cPath := filepath.Join(engine.work, "program.c")
	if writeError := os.WriteFile(cPath, []byte(compiled.Stdout), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	binary := filepath.Join(engine.work, "program.wasm")
	linkArguments := append(native_runtime.Flags(options), "-I", directory, cPath, "-o", binary)
	linkArguments = append(linkArguments, native_runtime.RuntimeLinkFlags(filepath.Join(directory, "runtime.a"))...)
	linkArguments = append(linkArguments, native_runtime.WasiLinkFlags(options)...)
	linkArguments = append(linkArguments, "-Wl,--export=__stack_low", "-lm")
	linked := runCommand(20*time.Second, nil, request.Compiler, linkArguments...)
	if linked.Exit != 0 {
		test.Fatalf("WASI link: %+v", linked)
	}
	got := runProgram(
		15*time.Second,
		nil,
		engine.tools.node,
		"--disable-warning=ExperimentalWarning",
		"../../compiler/native/wasm/run.mjs",
		binary,
	)
	original := engine.originalRegExp(one)
	module := filepath.Join(engine.work, "program.mts")
	if writeError := os.WriteFile(module, []byte(one.Program), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	adapted := runProgram(15*time.Second, nil, engine.tools.node, "--disable-warning=ExperimentalWarning", module)
	if original.Exit != 0 ||
		adapted.Exit != 0 ||
		adapted.Stdout != original.Stdout ||
		adapted.Stderr != original.Stderr ||
		crashedExecution(adapted) {
		test.Fatalf("adapted Node disagrees with untouched Node: %+v / %+v", adapted, original)
	}
	if got.Exit != original.Exit ||
		got.Stdout != original.Stdout ||
		got.Stderr != original.Stderr ||
		crashedExecution(got) {
		test.Fatalf("WASI disagrees with untouched Node: %+v / %+v", got, original)
	}
}

func TestRegExpRunnerOriginalNodeGuard(test *testing.T) {
	test.Parallel()
	engine := regExpRunnerEngine(test, "testdata/regexp")
	one := classify("built-ins/RegExp/false-pass.js", `assert.sameValue(1, 2);`, true)
	one.Program = program(`assertSameValue(1, 1);`)
	if got := engine.attempt(one); got.Kind != outcomeFail || !strings.Contains(got.Reason, "original Node") {
		test.Fatalf("false pass accepted: %+v", got)
	}
}
func TestRegExpRunnerConstructorIdentityGuard(test *testing.T) {
	test.Parallel()
	engine := regExpRunnerEngine(test, "testdata/regexp")
	one := classify(
		"built-ins/RegExp/wrong-constructor.js",
		`assert.throws(TypeError, () => { throw new TypeError("type"); });`,
		true,
	)
	one.Program = program(`assertThrows("TypeError", () => { throw new Error("type"); });`)
	if got := engine.attempt(one); got.Kind != outcomeRefused || !strings.Contains(got.Reason, "constructor-identity") {
		test.Fatalf("wrong constructor accepted: %+v", got)
	}
}
func TestRegExpRunnerCaptureGuard(test *testing.T) {
	test.Parallel()
	engine := regExpRunnerEngine(test, "testdata/regexp")
	one := classify(
		"built-ins/RegExp/wrong-capture.js",
		"/*---\nincludes: [regExpUtils.js]\n---*/\nmatchValidator(['x'], 0, 'a')(/a/.exec('a'));",
		true,
	)
	if got := engine.attempt(one); got.Kind != outcomeFail {
		test.Fatalf("wrong capture was not checked: %+v", got)
	}
}
