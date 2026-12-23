package lower

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native/agreement_products"
	"github.com/system-inc/adamic/go/compiler/native/runtime_products"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

type agreementTesting interface {
	Helper()
	TempDir() string
	Fatal(...any)
	Fatalf(string, ...any)
	// Its context and deadline, so runAgreementNode's Node runs under test_deadline.Context.
	test_deadline.Deadlined
}

// agreementNativeTesting is what the native leg reads of a test: testing.TB for the products it fetches, and its
// deadline, so runAgreementNative's binary runs under test_deadline.Context.
type agreementNativeTesting interface {
	testing.TB
	Deadline() (time.Time, bool)
}

type nodeObservation struct {
	stdout, stderr []byte
	code           int
}

// lowersAndAgreesWithNode holds acceptance to behavior. Any additional IR
// assertion must name in a comment the property behavior cannot observe.
func lowersAndAgreesWithNode(test *testing.T, source string) *ir.Program {
	test.Helper()
	return lowersAndAgreesWithNodeExit(test, source, 0)
}

func lowersAndAgreesWithNodeExit(test *testing.T, source string, exit int) *ir.Program {
	test.Helper()
	return agreeSource(test, source, exit, nil)
}

// lowersAndAgreesWithNodeAs is lowersAndAgreesWithNode for a fixture's source,
// lowered as a file with the fixture's own extension: a .ts twin is lowered as
// main.ts, so a downcast keeps the run-time checks .a refuses.
func lowersAndAgreesWithNodeAs(test *testing.T, source, extension string) *ir.Program {
	test.Helper()
	return agreeEntry(test, writeAgreementSource(test, "main"+extension, source), nil, 0, nil, nil)
}

// lowersAndAgreesWithNodeNative adds an unsanitized native observation to the
// source and JavaScript agreement. Each opting-in row names what only native shows,
// and runs a program from agreement_products' programs by its name.
func lowersAndAgreesWithNodeNative(test *testing.T, name string) *ir.Program {
	test.Helper()
	nativeAgreement(test, name)
	return agreeSourceNative(test, name)
}

// nativeAgreement fails `agreementTesting` unless name is a program agreement_products holds, the
// programs every native agreement row builds, each named for the row that runs it.
// TestProduct_LowerAgreementC lowers each one, and TestProduct_LowerAgreementNative
// builds each one's binary ahead under the key its row's runAgreementNative fetches,
// so a runner that reads products and never builds them (ADAMIC_BUILD_CACHE=read)
// finds every binary. A program not there has no product.
func nativeAgreement(agreementTesting agreementTesting, name string) {
	agreementTesting.Helper()
	if !slices.Contains(agreement_products.Programs(), name) {
		agreementTesting.Fatalf(
			"native agreement program %q is not in agreement_products' programs, so no product builds it",
			name,
		)
	}
}

// TestProduct_LowerAgreementC builds the lower agreement C (agreement_products.C): every
// program's source and the C stage 0 lowers it to, planted as its row plants it. Each
// native is handed its C there, a product, never a file its test wrote.
func TestProduct_LowerAgreementC(test *testing.T) {
	test.Parallel()
	agreement_products.C(test)
}

// TestProduct_LowerAgreementNative builds every program's native from the lower
// agreement C, under the key its row's runAgreementNative fetches.
func TestProduct_LowerAgreementNative(test *testing.T) {
	test.Parallel()
	product := agreementC(test)
	for _, name := range agreement_products.Programs() {
		buildAgreementNative(test, product, name)
	}
}

// agreementArchiveOwners are the product tests that build the release archives an agreement
// native links, one a group of runtime_products' Sets, and agreementArchiveGroup the one group
// whose test TestProduct_LowerAgreementNative waits for in go/command/steward/policy/product-order.json:
// every program in agreement_products' programs turns on no feature, the first set. It finds the
// archive its C needs by name, and a program needing another group's fails, naming the file.
// agreementCOwner is the product test that builds the lower agreement C, which
// TestProduct_LowerAgreementNative waits for there too.
const (
	agreementArchiveOwners = "go/tests/oracle TestProduct_NativeRuntimesRelease"
	agreementArchiveGroup  = 0
	agreementCOwner        = "go/compiler/lower TestProduct_LowerAgreementC"
)

// Handed the archive native.Build links, native.BuildLean writes Build's bytes for every
// program in agreement_products' programs, wherever its output is and whatever jobserver it's
// handed, and handed the release archive runtime_products holds, the same bytes again: the
// lean product is the binary the rows checked when Build made it (#egjbcre). Each program's C
// is the lower agreement C's, which is first the C this test lowers in process from the same
// source, planted as its row plants it, byte for byte: stage 0's `adamic c` is the lowering
// the rows ran before. It's built six ways and compared byte for byte: by Build; by BuildLean
// into lean under no jobserver; into another directory, named apart and longer, so its build
// directory beside the binary is too; into lean again under a jobserver of one token and one
// of eight; and with the product's archive. Each binary is named native, as the product names
// it: on macOS the linker's ad-hoc signature names the binary by its file's name, so binaries
// named apart differ there and nowhere else.
func TestNativeAgreementLeanBuildIsBuildsBytes(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_NATIVE_SPLIT") == "1" {
		test.Skip("ADAMIC_NATIVE_SPLIT=1 splits native.Build, and a lean build is one translation unit")
	}
	options := native_runtime.Options{}
	compiler, pathError := toolchain.Path("clang")
	if pathError != nil {
		test.Fatal(pathError)
	}
	jobservers := map[int]*native_runtime.Jobserver{
		0: nil,
		1: agreementJobserver(test, 1),
		8: agreementJobserver(test, 8),
	}
	product := agreementC(test)
	for _, name := range agreement_products.Programs() {
		source := filepath.Join(product, name, "main.c")
		held, readError := os.ReadFile(source)
		if readError != nil {
			test.Fatal(readError)
		}
		code := string(held)
		program, readError := os.ReadFile(filepath.Join(product, name, "main.a"))
		if readError != nil {
			test.Fatal(readError)
		}
		lowered, plantError := agreement_products.Plant(
			name,
			native.C(lowerAgreementEntry(test, writeAgreementSource(test, "main.a", string(program)))),
		)
		if plantError != nil {
			test.Fatal(plantError)
		}
		if lowered != code {
			test.Errorf(
				"%s: the lower agreement C holds %d bytes of C, and this test lowers %d other bytes from its source",
				name,
				len(code),
				len(lowered),
			)
			continue
		}
		directory := test.TempDir()
		for _, output := range []string{"built", "lean", "another-output-directory", "product"} {
			if createDirectoryError := os.Mkdir(filepath.Join(directory, output), 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
		}
		if buildError := native.Build(code, filepath.Join(directory, "built", "native"), options); buildError != nil {
			test.Fatalf("%s: native.Build: %v", name, buildError)
		}
		built, readError := os.ReadFile(filepath.Join(directory, "built", "native"))
		if readError != nil {
			test.Fatal(readError)
		}
		library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource("", code, options)
		if runtimeLibraryForSourceError != nil {
			test.Fatal(runtimeLibraryForSourceError)
		}
		archive := runtime_products.Archive(
			test,
			"release",
			native_runtime.Features(code),
			agreementArchiveOwners,
			agreementArchiveGroup,
		)
		same := true
		for _, way := range []struct {
			name, output, archive string
			tokens                int
		}{
			{"lean", "lean", filepath.Dir(library), 0},
			{"at another output directory", "another-output-directory", filepath.Dir(library), 0},
			{"under one token", "lean", filepath.Dir(library), 1},
			{"under eight tokens", "lean", filepath.Dir(library), 8},
			{"with the product's archive", "product", archive, 0},
		} {
			output := filepath.Join(directory, way.output, "native")
			if buildLeanError := native.BuildLean(
				compiler,
				source,
				way.archive,
				output,
				options,
				jobservers[way.tokens],
			); buildLeanError != nil {
				test.Fatalf("%s: native.BuildLean %s: %v", name, way.name, buildLeanError)
			}
			binary, readError := os.ReadFile(output)
			if readError != nil {
				test.Fatal(readError)
			}
			if !bytes.Equal(binary, built) {
				same = false
				test.Errorf(
					"%s: native.BuildLean's binary %s (%d bytes) differs from native.Build's (%d bytes)",
					name,
					way.name,
					len(binary),
					len(built),
				)
			}
			if _, statError := os.Stat(
				filepath.Join(directory, way.output, "build"),
			); !errors.Is(statError, os.ErrNotExist) {
				test.Errorf("%s: native.BuildLean %s left its build directory behind: %v", name, way.name, statError)
			}
		}
		if same {
			test.Logf("%s, features %v: %d bytes, the same six ways", name, native_runtime.Features(code), len(built))
		}
	}
}

// agreementJobserver is a compile jobserver holding tokens, a FIFO filled as Loom fills one.
func agreementJobserver(test *testing.T, tokens int) *native_runtime.Jobserver {
	test.Helper()
	path := filepath.Join(test.TempDir(), "jobserver")
	if mkfifoError := syscall.Mkfifo(path, 0o600); mkfifoError != nil {
		test.Fatal(mkfifoError)
	}
	// Opened for reading and writing, as native opens it, so filling it doesn't wait for a reader.
	filler, openError := os.OpenFile(path, os.O_RDWR, 0)
	if openError != nil {
		test.Fatal(openError)
	}
	test.Cleanup(func() {
		if closeError := filler.Close(); closeError != nil {
			test.Error(closeError)
		}
	})
	if _, writeError := filler.Write([]byte(strings.Repeat("+", tokens))); writeError != nil {
		test.Fatal(writeError)
	}
	jobserver, openJobserverError := native_runtime.OpenJobserver(path)
	if openJobserverError != nil {
		test.Fatal(openJobserverError)
	}
	return jobserver
}

// agreeSourceNative runs the program name from the lower agreement C, its source
// lowered here to JavaScript and agreed with Node, and its native, from the C the
// product holds, agreed with Node too. A planted native answer lives only in that C
// (agreement_products.Plant), so it proves this leg independently of the JavaScript
// comparison.
func agreeSourceNative(test agreementNativeTesting, name string) *ir.Program {
	test.Helper()
	product := agreementC(test)
	source, readError := os.ReadFile(filepath.Join(product, name, "main.a"))
	if readError != nil {
		test.Fatal(readError)
	}
	path := writeAgreementSource(test, "main.a", string(source))
	program := agreeEntry(test, path, lowerAgreementEntry(test, path), 0, nil, nil)
	want := runAgreementNode(test, path)
	got := runAgreementNative(test, product, name)
	compareNativeAgreement(test, got, want)
	return program
}

// agreementC is the lower agreement C's directory, found first, as the release archive
// is: built ahead by its owner under the trace, and outside it built here when it's missed.
func agreementC(test testing.TB) string {
	test.Helper()
	return agreement_products.FindC(test, agreementCOwner)
}

// buildAgreementNative is the one recipe for a native agreement binary: the product
// test builds it ahead and runAgreementNative fetches it, so the key can't drift
// between them. It returns the product's directory, which holds the binary as native.
// The binary is a lean product (agreement_products) of what it's handed: name's C in the
// lower agreement C, product, and the release archive of the runtime for the C's
// features, each found first as a product of its own. A hit runs the binary without
// invoking clang.
func buildAgreementNative(test testing.TB, product, name string) string {
	test.Helper()
	source := filepath.Join(product, name, "main.c")
	code, readError := os.ReadFile(source)
	if readError != nil {
		test.Fatal(readError)
	}
	features := native_runtime.Features(string(code))
	archive := runtime_products.Archive(test, "release", features, agreementArchiveOwners, agreementArchiveGroup)
	request, requestError := native_runtime.RuntimeRequestFor(native_runtime.Options{}, features...)
	if requestError != nil {
		test.Fatal(requestError)
	}
	return agreement_products.Product(
		test,
		source,
		archive,
		runtime_products.Inputs(request),
		os.Getenv("ADAMIC_NATIVE_SPLIT"),
	)
}

func runAgreementNative(test agreementNativeTesting, product, name string) nodeObservation {
	test.Helper()
	binary := filepath.Join(buildAgreementNative(test, product, name), "native")
	command := exec.CommandContext(test.Context(), binary)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	teardownContext := test_deadline.Context(test)
	runError := child_guard.CaptureTo(teardownContext, command, &stdout, &stderr)
	exit := 0
	if teardownContext.Err() != nil {
		test.Fatalf("Native %s: killed at the test's teardown: %v", binary, runError)
	}
	if runError != nil {
		failure, ok := runError.(*exec.ExitError)
		if !ok {
			test.Fatalf("Native %s: %v", binary, runError)
		}
		exit = failure.ExitCode()
	}
	return nodeObservation{stdout.Bytes(), stderr.Bytes(), exit}
}

func compareNativeAgreement(agreementTesting agreementTesting, got, want nodeObservation) {
	agreementTesting.Helper()
	if !bytes.Equal(got.stdout, want.stdout) {
		agreementTesting.Fatalf("Native backend stdout = %q, source Node = %q", got.stdout, want.stdout)
	}
	if got.code != want.code {
		agreementTesting.Fatalf(
			"Native backend exit = %d, source Node = %d; stderr %q",
			got.code,
			want.code,
			got.stderr,
		)
	}
}

// The per-call mutation seam lets proving tests plant bad lowered output without
// changing global state, so acceptance rows remain safe under t.Parallel.
func agreeSource(agreementTesting agreementTesting, source string, exit int, mutate func(*ir.Program)) *ir.Program {
	agreementTesting.Helper()
	return agreeEntry(
		agreementTesting,
		writeAgreementSource(agreementTesting, "main.a", source),
		nil,
		exit,
		nil,
		mutate,
	)
}

// writeAgreementSource writes source to a temporary file named file, main.a or
// main.ts, whose extension is the mode it lowers in.
func writeAgreementSource(agreementTesting agreementTesting, file, source string) string {
	agreementTesting.Helper()
	path := filepath.Join(agreementTesting.TempDir(), file)
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		agreementTesting.Fatal(writeError)
	}
	return path
}

func lowerAgreementEntry(agreementTesting agreementTesting, path string) *ir.Program {
	agreementTesting.Helper()
	checked, loadError := load.Load([]string{path})
	if loadError != nil {
		agreementTesting.Fatalf("Load: %v", loadError)
	}
	program, lowerError := Lower(context.Background(), checked)
	if lowerError != nil {
		agreementTesting.Fatalf("Lower refused acceptance row: %v", lowerError)
	}
	return program
}

// checkedFailure is only for existing soundness probes whose inserted check
// deliberately rejects a lying TypeScript predicate that Node trusts.
func agreeEntry(
	agreementTesting agreementTesting,
	path string,
	program *ir.Program,
	exit int,
	checkedFailure *nodeObservation,
	mutate func(*ir.Program),
) *ir.Program {
	agreementTesting.Helper()
	lowered := program
	if lowered == nil {
		lowered = lowerAgreementEntry(agreementTesting, path)
	}
	if mutate != nil {
		mutate(lowered)
	}
	generated := filepath.Join(agreementTesting.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(lowered)), 0o644); writeError != nil {
		agreementTesting.Fatal(writeError)
	}
	want := runAgreementNode(agreementTesting, path)
	if len(want.stdout) == 0 {
		agreementTesting.Fatal("empty-answer probe: source Node stdout is empty; print what the row computes")
	}
	if want.code != exit {
		agreementTesting.Fatalf("source Node exit = %d, want %d; stderr %q", want.code, exit, want.stderr)
	}
	got := runAgreementNode(agreementTesting, generated)
	if checkedFailure != nil {
		want = *checkedFailure
	}
	compareAgreement(agreementTesting, got, want)
	// Preserve the existing predicate probes' complete checked-failure contract.
	if checkedFailure != nil && !bytes.Equal(got.stderr, want.stderr) {
		agreementTesting.Fatalf("checked predicate stderr = %q, want %q", got.stderr, want.stderr)
	}
	return lowered
}

func runAgreementNode(agreementTesting agreementTesting, path string) nodeObservation {
	agreementTesting.Helper()
	// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs.
	// Reads: go/tests/oracle/node/node.mjs
	// Reads: go/tests/oracle/node/adamic.mjs
	// Reads: go/tests/oracle/node/json_decode.mjs
	// Reads: go/tests/oracle/node/json_encode.mjs
	runner, absolutePathError := filepath.Abs("../../tests/oracle/node/node.mjs")
	if absolutePathError != nil {
		agreementTesting.Fatal(absolutePathError)
	}
	// The node toolchain.Path finds, under toolchain's environment, as every other site of lower's runs it.
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		agreementTesting.Fatal(pathError)
	}
	command := exec.CommandContext(
		agreementTesting.Context(),
		node,
		"--disable-warning=ExperimentalWarning",
		runner,
		path,
	)
	command.Env = toolchain.Environment()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	teardownContext := test_deadline.Context(agreementTesting)
	runError := child_guard.CaptureTo(teardownContext, command, &stdout, &stderr)
	code := 0
	if teardownContext.Err() != nil {
		agreementTesting.Fatalf("Node %s: killed at the test's teardown: %v", path, runError)
	}
	if runError != nil {
		failure, ok := runError.(*exec.ExitError)
		if !ok {
			agreementTesting.Fatalf("Node %s: %v", path, runError)
		}
		code = failure.ExitCode()
	}
	return nodeObservation{stdout.Bytes(), stderr.Bytes(), code}
}

func compareAgreement(agreementTesting agreementTesting, got, want nodeObservation) {
	agreementTesting.Helper()
	if !bytes.Equal(got.stdout, want.stdout) {
		agreementTesting.Fatalf("JavaScript backend stdout = %q, source Node = %q", got.stdout, want.stdout)
	}
	if got.code != want.code {
		agreementTesting.Fatalf("JavaScript backend exit = %d, source Node = %d", got.code, want.code)
	}
	if got.code != 0 {
		firstLine := func(value []byte) string { return strings.SplitN(string(value), "\n", 2)[0] }
		if firstLine(got.stderr) != firstLine(want.stderr) {
			agreementTesting.Fatalf(
				"JavaScript backend stderr first line = %q, source Node = %q",
				firstLine(got.stderr),
				firstLine(want.stderr),
			)
		}
	} else if len(got.stderr) != 0 || len(want.stderr) != 0 {
		agreementTesting.Fatalf("unexpected stderr: JavaScript backend %q, source Node %q", got.stderr, want.stderr)
	}
}

type agreementRecorder struct {
	*testing.T
	message string
}

type agreementRecordedFailure struct{}

func (recorder *agreementRecorder) Fatal(values ...any) {
	recorder.message = fmt.Sprint(values...)
	panic(agreementRecordedFailure{})
}
func (recorder *agreementRecorder) Fatalf(format string, values ...any) {
	recorder.Fatal(fmt.Sprintf(format, values...))
}
func recordAgreementFailure(test *testing.T, source string, mutate func(*ir.Program)) string {
	test.Helper()
	recorder := &agreementRecorder{T: test}
	func() {
		defer func() {
			if value := recover(); value != nil {
				if _, ok := value.(agreementRecordedFailure); !ok {
					panic(value)
				}
			}
		}()
		agreeSource(recorder, source, 0, mutate)
	}()
	return recorder.message
}

func TestAgreementRejectsWrongLoweredOutput(test *testing.T) {
	test.Parallel()
	message := recordAgreementFailure(
		test,
		"console.log('computed');",
		func(program *ir.Program) { program.Strings[0] = "wrong" },
	)
	if !strings.Contains(message, "JavaScript backend stdout") {
		test.Fatalf("planted wrong output was not caught by stdout comparison: %q", message)
	}
}

func TestAgreementRejectsEmptyAnswer(test *testing.T) {
	test.Parallel()
	message := recordAgreementFailure(test, "const computed = 1 + 2;", nil)
	if !strings.Contains(message, "print what the row computes") {
		test.Fatalf("silent row was not refused by empty-answer probe: %q", message)
	}
}

func TestAgreementAcceptsComputedAnswer(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNode(test, "console.log(`${1 + 2}`);")
}

func TestAgreementAcceptsExpectedPanic(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNodeExit(
		test,
		"import { panic } from 'adamic'; console.log('before panic'); panic('witness');",
		70,
	)
}

func TestAgreementEnumConstantWitness(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNode(test, "enum Answer { Value = 7 } console.log(`${Answer.Value}`);")
}

func TestAgreementInheritedFieldWitness(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNode(
		test,
		"class Base { readonly #base = 7; read(): number { return this.#base; } } class Child extends Base { readonly own = 11; } const child = new Child(); console.log(`${child.read()}:${child.own}:${Object.keys(child).join(',')}`);",
	)
}

func TestAgreementParameterPropertyWitness(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNode(
		test,
		"class Box { constructor(readonly value: number) {} } console.log(`${new Box(7).value}`);",
	)
}

func TestAgreementStaticInitializerWitness(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNode(test, staticSideEffectSource)
}

func TestAgreementParseIntRadixWitness(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNode(test, "console.log(['10', '10', '10'].map(Number.parseInt).join(','));")
}

// recordNativeAgreementFailure runs a program from agreement_products' programs by its
// name. A name that isn't one fails t itself, not the recorder.
func recordNativeAgreementFailure(test *testing.T, name string) string {
	test.Helper()
	nativeAgreement(test, name)
	recorder := &agreementRecorder{T: test}
	func() {
		defer func() {
			if value := recover(); value != nil {
				if _, ok := value.(agreementRecordedFailure); !ok {
					panic(value)
				}
			}
		}()
		agreeSourceNative(recorder, name)
	}()
	return recorder.message
}

func TestNativeAgreementRejectsWrongOutput(test *testing.T) {
	test.Parallel()
	// Only native shows the planted C string; JavaScript still prints computed.
	message := recordNativeAgreementFailure(test, "PlantedWrongOutput")
	if !strings.Contains(message, "Native backend stdout") {
		test.Fatalf("planted native output was not caught by stdout comparison: %q", message)
	}
}

func TestNativeAgreementRejectsWrongExit(test *testing.T) {
	test.Parallel()
	// Only native shows the planted exit status after printing the correct answer.
	message := recordNativeAgreementFailure(test, "PlantedWrongExit")
	if !strings.Contains(message, "Native backend exit = 7, source Node = 0") {
		test.Fatalf("planted native exit was not caught by exit comparison: %q", message)
	}
}

// TestNativeAgreementRowsNameRegisteredPrograms reads this package's tests, building
// nothing: every native agreement row names a program in agreement_products' programs by
// a literal, only the registry's own plumbing reaches the native build, and every
// program the registry holds is run by some row, so the product test builds exactly
// what the rows fetch.
func TestNativeAgreementRowsNameRegisteredPrograms(test *testing.T) {
	test.Parallel()
	// The functions below the registry, and the only functions that may call each.
	reaches := map[string]map[string]bool{
		"agreeSourceNative":    {"lowersAndAgreesWithNodeNative": true, "recordNativeAgreementFailure": true},
		"runAgreementNative":   {"agreeSourceNative": true},
		"buildAgreementNative": {"runAgreementNative": true, "TestProduct_LowerAgreementNative": true},
	}
	rows := map[string]bool{"lowersAndAgreesWithNodeNative": true, "recordNativeAgreementFailure": true}
	files, globError := filepath.Glob("*_test.go")
	if globError != nil {
		test.Fatal(globError)
	}
	fileSet := token.NewFileSet()
	used := map[string]bool{}
	for _, name := range files {
		file, parseFileError := parser.ParseFile(fileSet, name, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok {
				// Outside a function a name can only be held (var f = runAgreementNative), and a call through what
				// holds it is one no check here follows.
				ast.Inspect(declaration, func(node ast.Node) bool {
					if identifier, ok := node.(*ast.Ident); ok &&
						(rows[identifier.Name] || reaches[identifier.Name] != nil) {
						test.Errorf(
							"%s: %s is named outside a function, where no row check reaches it",
							fileSet.Position(identifier.Pos()),
							identifier.Name,
						)
					}
					return true
				})
				continue
			}
			if function.Body == nil {
				continue
			}
			called := map[*ast.Ident]bool{}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				callee, ok := call.Fun.(*ast.Ident)
				if !ok || !rows[callee.Name] {
					return true
				}
				called[callee] = true
				program := ""
				if len(call.Args) == 2 {
					if literal, ok := call.Args[1].(*ast.BasicLit); ok && literal.Kind == token.STRING {
						unquoted, unquoteError := strconv.Unquote(literal.Value)
						if unquoteError != nil {
							test.Fatalf("%s: %v", fileSet.Position(literal.Pos()), unquoteError)
						}
						program = unquoted
					}
				}
				if !slices.Contains(agreement_products.Programs(), program) {
					test.Errorf(
						"%s: %s must name a program in agreement_products' programs by a literal, so TestProduct_LowerAgreementNative builds it",
						fileSet.Position(call.Pos()),
						callee.Name,
					)
				}
				used[program] = true
				return true
			})
			ast.Inspect(function.Body, func(node ast.Node) bool {
				identifier, ok := node.(*ast.Ident)
				if !ok {
					return true
				}
				if rows[identifier.Name] && !called[identifier] {
					test.Errorf(
						"%s: %s is used other than called with a program's name",
						fileSet.Position(identifier.Pos()),
						identifier.Name,
					)
				}
				if callers, guarded := reaches[identifier.Name]; guarded && !callers[function.Name.Name] {
					test.Errorf(
						"%s: %s reaches %s, which builds a program no product builds; name one in agreement_products' programs instead",
						fileSet.Position(identifier.Pos()),
						function.Name.Name,
						identifier.Name,
					)
				}
				return true
			})
		}
	}
	for _, name := range agreement_products.Programs() {
		if !used[name] {
			test.Errorf(
				"agreement_products' programs hold %s, which no row runs, so its product is built for nothing",
				name,
			)
		}
	}
}
