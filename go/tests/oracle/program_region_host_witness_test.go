package oracle

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native/runtime_products"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func programRegionPending(test *testing.T, path, feature string) {
	test.Helper()
	source, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	_, lowerWithOptionsError := lower.LowerWithOptions(context.Background(), source, lower.Options{ProgramRegion: true})
	if lowerWithOptionsError == nil {
		test.Fatalf("pending feature %s is now available; activate %s", feature, path)
	}
	if !strings.Contains(lowerWithOptionsError.Error(), feature) {
		test.Fatalf("pending %s failed elsewhere: %v", feature, lowerWithOptionsError)
	}
	// A pending feature is a pass that proves the boundary: the program is refused for this feature and nothing
	// else, and the test fails the day the feature lowers, so the fixture is activated rather than skipped.
	test.Logf("registered pending %s: %v", feature, lowerWithOptionsError)
}
func TestProgramRegionHost14AgreesWithNode(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs("../typescript/fixtures/host/14_getCurrentDirectory.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	counts := checkProgramRegion(test, programRegionLowered(test, path, true), path)
	if counts[5] != 4 {
		test.Fatalf("host members %d, want 4", counts[5])
	}
}

func TestProgramRegionHost14DefaultAgreesWithNode(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs("../typescript/fixtures/host/14_getCurrentDirectory.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	checkProgramRegionMode(test, programRegionLowered(test, path, false), path, false)
}

const programHost14Path = "go/tests/typescript/fixtures/host/14_getCurrentDirectory.ts"

func programHost14Wasm(test *testing.T, counted bool) string {
	test.Helper()
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	path := filepath.Join(repository, programHost14Path)
	code := native.C(programRegionLowered(test, path, false))
	binary := filepath.Join(test.TempDir(), "host.wasm")
	options := native_runtime.Options{Target: "wasm32-wasi", Count: counted}
	var buildError error
	if counted {
		archive := filepath.Join(
			runtime_products.ProgramArchive(test, options, native_runtime.Features(code)),
			"runtime.a",
		)
		buildError = native.BuildWithRuntime(code, binary, options, archive)
	} else {
		buildError = native.Build(code, binary, options)
	}
	reason := ""
	if buildError != nil {
		var refusal *native.TargetRefused
		if !errors.As(buildError, &refusal) {
			test.Fatal(buildError)
		}
		reason = refusal.Error()
	}
	if assertWasiRefusal(test, programHost14Path, reason, wasiRefusedFixtures) {
		return ""
	}
	return binary
}
func TestProduct_ProgramHost14WasiCounted(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	runtime_products.ProgramArchive(
		test,
		native_runtime.Options{Target: "wasm32-wasi", Count: true},
		[]string{"ADAMIC_NODE_HOST"},
	)
}
func TestProgramRegionHost14DefaultWasiAgreesWithNode(test *testing.T) {
	test.Parallel()
	binary := programHost14Wasm(test, false)
	if binary == "" {
		return
	}
	path, absolutePathError := filepath.Abs(filepath.Join(repository, programHost14Path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	expected := onNode(test, path)
	actual := execute(
		test,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go", "tests", "oracle", "node", "wasi.mjs"),
		binary,
	)
	if diff := disagreement(expected, actual); diff != "" {
		test.Fatalf("WASI: %s: %s", diff, actual.stderr)
	}
	counted := execute(
		test,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go", "tests", "oracle", "node", "wasi.mjs"),
		programHost14Wasm(test, true),
	)
	if counted.exitCode != expected.exitCode || string(counted.stdout) != string(expected.stdout) {
		test.Fatalf("counted WASI differs: %+v", counted)
	}
	if report := leak_check.Unbalanced(leakRun(counted)); report != "" {
		test.Fatal(report)
	}
	test.Logf("WASI agrees with Node; leak check clean: %s", counted.stderr)
}
func TestProgramRegionHost14DefaultShimPending(test *testing.T) {
	test.Parallel()
	binary := programHost14Wasm(test, false)
	if binary == "" {
		return
	}
	if !shimFileFixtures[programHost14Path] {
		test.Fatal("host file access must be listed")
	}
	inventory := execute(
		test,
		"node",
		"-e",
		`const fs=require('node:fs');const m=new WebAssembly.Module(fs.readFileSync(process.argv[1]));console.log(JSON.stringify(WebAssembly.Module.imports(m).filter(i=>i.module==='wasi_snapshot_preview1').map(i=>i.name).sort()));`,
		binary,
	)
	var imports []string
	if inventory.exitCode != 0 {
		test.Fatalf("imports: %s", inventory.stderr)
	}
	if decodeError := json.Unmarshal(inventory.stdout, &imports); decodeError != nil {
		test.Fatal(decodeError)
	}
	const want = "args_get, args_sizes_get, clock_time_get, environ_get, environ_sizes_get, fd_close, fd_fdstat_get, fd_prestat_dir_name, fd_prestat_get, fd_readdir, fd_seek, fd_write, path_create_directory, path_filestat_get, path_open, path_readlink, path_remove_directory, path_unlink_file, proc_exit, random_get"
	if actual := strings.Join(imports, ", "); actual != want {
		test.Fatalf("imports %s, want %s", actual, want)
	}
	actual := execute(
		test,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go", "tests", "oracle", "node", "wasi-shim.mjs"),
		binary,
	)
	if actual.exitCode != 1 ||
		!strings.Contains(string(actual.stderr), "AdamicUnsupportedWASI: Unsupported WASI import: random_get") {
		test.Fatalf("pending shim failed elsewhere or became runnable: %+v", actual)
	}
	// The file-free shim deliberately supplies neither random_get nor host files, so it must fail on exactly that.
	test.Log(
		"pending shim random_get for mkdtemp and host filesystem access; the file-free shim deliberately supplies neither",
	)
}
func programHost14ProgramWasiPending(test *testing.T) {
	test.Helper()
	validateOptionsError := native_runtime.ValidateOptions(
		native_runtime.Options{ProgramRegion: true, Target: "wasm32-wasi"},
	)
	const reason = "native: Program regions require a one-shot native CLI"
	if validateOptionsError == nil || validateOptionsError.Error() != reason {
		test.Fatalf("pending Program WASI boundary changed: %v", validateOptionsError)
	}
	// Program regions are refused off the native CLI, and this proves the refusal holds with its exact reason.
	test.Log(reason)
}
func TestProgramRegionHost14ProgramWasiPending(test *testing.T) {
	test.Parallel()
	programHost14ProgramWasiPending(test)
}
func TestProgramRegionHost14ProgramShimPending(test *testing.T) {
	test.Parallel()
	programHost14ProgramWasiPending(test)
}
