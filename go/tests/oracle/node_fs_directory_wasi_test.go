package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Use the same cwd, arguments, credentials, and filesystem inputs as the source.
func TestNodeFileSystemDirectoryWasiAgreement(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	for _, name := range []string{
		"node_path_posix",
		"node_path_basename",
		"node_path_relative",
		"node_fs_directory_entries",
		"node_fs_directory_union",
		"node_fs_directory_realpath",
		"node_fs_directory_system",
		"node_fs_directory_empty_path",
		"node_fs_directory_stat_options",
		"node_fs_stats_optional_call",
		"node_fs_directory_permissions",
		"node_fs_directory_symlink",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", name+".a"))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			shared := sharedDirectory(test)
			prepare := func(label string) inputRun {
				how := inputRun{directory: filepath.Dir(path)}
				if name == "node_fs_directory_symlink" {
					how.arguments = []string{writable(test, shared, label)}
				}
				if os.Geteuid() == 0 {
					how.credential = &syscall.Credential{Uid: 65534, Gid: 65534}
				}
				return how
			}
			truth := onNodeWith(test, prepare("node"), path)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("Node failed: %+v", truth)
			}
			binary := filepath.Join(shared, "program.wasm")
			if buildError := native.Build(
				native.C(program),
				binary,
				native_runtime.Options{Target: "wasm32-wasi"},
			); buildError != nil {
				test.Fatal(buildError)
			}
			runner, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/node/wasi.mjs"))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			how := prepare("wasi")
			nodeArguments := append([]string{"--disable-warning=ExperimentalWarning", runner, binary}, how.arguments...)
			got := executeInput(test, how, nil, "node", nodeArguments...)
			if difference := disagreement(truth, got); difference != "" {
				test.Fatalf(
					"%s: Node stdout %q stderr %q exit %d; WASI stdout %q stderr %q exit %d",
					difference,
					truth.stdout,
					truth.stderr,
					truth.exitCode,
					got.stdout,
					got.stderr,
					got.exitCode,
				)
			}
		})
	}
}

func TestNodeFileSystemDirectoryWasiWorkingDirectoryMutant(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/node_path_posix.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	shared := sharedDirectory(test)
	binary := filepath.Join(shared, "program.wasm")
	if buildError := native.Build(
		native.C(program),
		binary,
		native_runtime.Options{Target: "wasm32-wasi"},
	); buildError != nil {
		test.Fatal(buildError)
	}
	runner, readError := os.ReadFile(filepath.Join(repository, "go/tests/oracle/node/wasi.mjs"))
	if readError != nil {
		test.Fatal(readError)
	}
	mutated := strings.Replace(string(runner), "ADAMIC_WASI_CWD: process.cwd()", "ADAMIC_WASI_CWD: '/'", 1)
	if mutated == string(runner) {
		test.Fatal("cwd mutant changed nothing")
	}
	mutant := filepath.Join(shared, "runner.mjs")
	if writeError := os.WriteFile(mutant, []byte(mutated), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	how := inputRun{directory: filepath.Dir(path)}
	truth := onNodeWith(test, how, path)
	got := executeInput(test, how, nil, "node", "--disable-warning=ExperimentalWarning", mutant, binary)
	if truth.exitCode != 0 || len(truth.stderr) != 0 || got.exitCode != 0 || len(got.stderr) != 0 {
		test.Fatalf(
			"mutant failed outside Node comparison: Node exit %d stderr %q; WASI exit %d stderr %q",
			truth.exitCode,
			truth.stderr,
			got.exitCode,
			got.stderr,
		)
	}
	if disagreement(truth, got) != "stdout differs" {
		test.Fatal("Node didn't catch wrong initial cwd")
	}
	test.Log("root cwd mutant caught only by Node stdout; clean successful WASI run")
}
