package oracle

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

func stdoutTtyColumns(test *testing.T, transport string) {
	test.Helper()
	stdoutIsTtyAgreement(test, transport)
	stdoutColumnsAgreement(test, transport)
}

func stdoutColumnsAgreement(test *testing.T, transport string) {
	test.Helper()
	path, binary, js := sanitized(test, "go/tests/oracle/testdata/stdout_columns/columns.a")
	loader := filepath.Join(repository, "go/tests/oracle/node/node.mjs")
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		test.Fatal(pathError)
	}
	variants := [][]string{
		{node, "--disable-warning=ExperimentalWarning", loader, path},
		{binary},
		{node, "--disable-warning=ExperimentalWarning", loader, js},
	}
	var truth run
	for index, variant := range variants {
		got := stdoutIsTtyRun(test, transport, variant[0], variant[1:]...)
		if index == 0 {
			truth = got
			if got.exitCode != 0 {
				test.Fatalf("Node: %+v", got)
			}
			if transport != "pty" && string(got.stderr) != "undefined\n0\n" {
				test.Fatalf("off-terminal Node: %+v", got)
			}
		} else if difference := disagreement(truth, got); difference != "" {
			test.Fatalf("%s columns backend %d: %s; Node %+v, got %+v", transport, index, difference, truth, got)
		}
	}
}

type columnsMutant struct{ name, before, after, red string }

var columnsMutants = []columnsMutant{
	{"premature-turn", "", "", "ResolvedAwaitResize"},
	{
		"every-read",
		"    adamic_maybe_number result = {stdout_width_known, (double)stdout_width};",
		"    struct winsize fresh;\n    if (ioctl(adamic_stdout,TIOCGWINSZ,&fresh)==0) {stdout_width=fresh.ws_col;stdout_width_known=true;}\n    adamic_maybe_number result = {stdout_width_known, (double)stdout_width};",
		"SynchronousResize",
	},
	{"never-refresh", "    if (!stdout_winch_pending) {", "    if (true) {", "AwaitResize"},
	{
		"uncleared-flag",
		"    stdout_winch_pending = 0;",
		"    /* mutant: keep the signal flag */",
		"OneRefreshPerSignal",
	},
	{"clear-broken", "    broken[adamic_stdout] = true;", "    /* mutant: leave stdout clear */", "RefreshFailure"},
	{
		"skip-unknown",
		"    struct winsize size;\n    if (ioctl(adamic_stdout, TIOCGWINSZ, &size) == 0) {\n        stdout_width = size.ws_col;\n        stdout_width_known = true;\n        pthread_mutex_unlock(&output_lock);",
		"    if (!stdout_width_known) {pthread_mutex_unlock(&output_lock);return;}\n    struct winsize size;\n    if (ioctl(adamic_stdout, TIOCGWINSZ, &size) == 0) {\n        stdout_width = size.ws_col;\n        stdout_width_known = true;\n        pthread_mutex_unlock(&output_lock);",
		"InitialFailureRecovery",
	},
}

// Probes and mutants are inputs, prepared once before the manual pty unit. The
// plain destinations use the emitted fixture, not this runtime host-loop probe.
func stdoutColumnsProducts(test *testing.T) string {
	test.Helper()
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	inputs := build_cache.Inputs{
		Name: "stdout-columns-probes",
		Files: slices.Concat(compiler_inputs.Lowering(), loweringCode, []string{
			"go/tests/oracle/library_node_stdout_columns_test.go",
			"go/tests/oracle/testdata/stdout_columns",
		}),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Flags: []string{
			"ADAMIC_PROGRAM_REGION=" + os.Getenv("ADAMIC_PROGRAM_REGION"),
			"ADAMIC_NATIVE_SPLIT=" + os.Getenv("ADAMIC_NATIVE_SPLIT"),
		},
		Toolchain: []string{build_cache.CompilerReport("clang")},
	}
	options := native_runtime.Options{Sanitize: true}
	// The resolved await program's. The probe turns on none.
	features := []string{"ADAMIC_CANONICAL_CLOSURES", "ADAMIC_NODE_HOST"}
	inputs = holding(test, inputs, linkedArchive(test, options, nil), linkedArchive(test, options, features))
	return build_cache.Product(test, inputs, func(directory string) error {
		read := func(path string) (string, error) {
			content, readError := os.ReadFile(filepath.Join(repository, path))
			return string(content), readError
		}
		probe, readError := read("go/tests/oracle/testdata/stdout_columns/loop.c")
		if readError != nil {
			return readError
		}
		if featuresError := turnsOnNamed(probe, nil); featuresError != nil {
			return featuresError
		}
		if buildError := native.Build(
			probe,
			filepath.Join(directory, "control"),
			native_runtime.Options{Sanitize: true},
		); buildError != nil {
			return buildError
		}
		shim, readError := read("go/tests/oracle/testdata/stdout_columns/ioctl.c")
		if readError != nil {
			return readError
		}
		if buildSharedProbeError := native.BuildSharedProbe(
			shim,
			filepath.Join(directory, "ioctl.so"),
		); buildSharedProbeError != nil {
			return buildSharedProbeError
		}
		source, readError := read("go/compiler/native_runtime/c/adamic.c")
		if readError != nil {
			return readError
		}
		header, readError := read("go/compiler/native_runtime/c/stdout_tty_impl.h")
		if readError != nil {
			return readError
		}
		for _, columnsMutant := range columnsMutants {
			if columnsMutant.name == "premature-turn" {
				continue
			}
			if strings.Count(header, columnsMutant.before) != 1 {
				return fmt.Errorf("%s mutant seam changed", columnsMutant.name)
			}
			mutated := strings.Replace(header, columnsMutant.before, columnsMutant.after, 1)
			code := strings.Replace(source, `#include "stdout_tty_impl.h"`, mutated, 1) + "\n" + probe
			// Whole-archive linking retains the control runtime too. Rename
			// this one translation unit's public symbols and wrap incoming
			// runtime calls, so async.c reaches this mutant's refresh/cache.
			pattern := regexp.MustCompile(`(?m)^(?:_Noreturn )?[a-z_]+ +(adamic_[a-z_]+)[(][^;{}]*[)] [{]`)
			matches := pattern.FindAllStringSubmatch(source+"\n"+header, -1)
			flags := native_runtime.Flags(native_runtime.Options{Sanitize: true})
			prefix := ""
			for _, match := range matches {
				prefix += "#define " + match[1] + " __wrap_" + match[1] + "\n"
				flags = append(flags, "-Wl,--wrap="+match[1])
			}
			if len(matches) < 10 {
				return fmt.Errorf("stdout mutant public-symbol inventory changed")
			}
			if buildFlagsError := native.BuildFlags(
				prefix+code,
				filepath.Join(directory, columnsMutant.name),
				native_runtime.Options{Sanitize: true},
				flags,
			); buildFlagsError != nil {
				return buildFlagsError
			}
		}
		resolved := filepath.Join(repository, "go/tests/oracle/testdata/stdout_columns/resolved_await.a")
		program, loweredError := lowered(test, resolved)
		if loweredError != nil {
			return loweredError
		}
		code := native.C(program)
		if featuresError := turnsOnNamed(code, features); featuresError != nil {
			return featuresError
		}
		if buildError := native.Build(
			code,
			filepath.Join(directory, "resolved-await"),
			native_runtime.Options{Sanitize: true},
		); buildError != nil {
			return buildError
		}
		wrapper := `
#include "async.h"
void __real_adamic_async_run(void);
void __wrap_adamic_async_run(void) {
    adamic_host_process_completions();
    __real_adamic_async_run();
}
`
		flags := append(
			native_runtime.SourceFlags(code, native_runtime.Options{Sanitize: true}),
			"-Wl,--wrap=adamic_async_run",
		)
		if buildFlagsError := native.BuildFlags(
			code+wrapper,
			filepath.Join(directory, "premature-turn"),
			native_runtime.Options{Sanitize: true},
			flags,
		); buildFlagsError != nil {
			return buildFlagsError
		}
		return os.WriteFile(
			filepath.Join(directory, "resolved-await.mjs"),
			[]byte(javascript.JavaScript(program)),
			0o600,
		)
	})
}

// Called below the existing census-addressed pty guard; there is no new skip.
func stdoutColumnsLifecycle(test *testing.T) {
	test.Helper()
	if runtime.GOOS != "linux" {
		test.Fatal("manual stdout columns lifecycle probes require Linux")
	}
	products := stdoutColumnsProducts(test)
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		test.Fatal(pathError)
	}
	for _, name := range []string{
		"SynchronousResize",
		"ResolvedAwaitResize",
		"AwaitResize",
		"OneRefreshPerSignal",
		"RefreshFailure",
		"InitialFailureNoSignal",
		"InitialFailureRecovery",
		"InitialFailureRefreshFailure",
	} {
		test.Run("Columns"+name, func(test *testing.T) {
			test.Parallel()
			result := columnsLifecycleRun(test, products, node, name, "")
			if result.Difference != "" {
				test.Fatal(result.Difference)
			}
			// Reuse the house's exact stdout/stderr/status comparison, not a stack
			// normalizer. The protocol already pins Node's lifecycle control.
			if result.NodeCount < 1 || result.NativeCount < 1 {
				test.Fatal("ioctl observation missing")
			}
		})
	}
	for _, columnsMutant := range columnsMutants {
		test.Run("ColumnsMutant_"+columnsMutant.name, func(test *testing.T) {
			test.Parallel()
			result := columnsLifecycleRun(test, products, node, columnsMutant.red, columnsMutant.name)
			if result.Difference == "" {
				test.Fatalf("%s escaped Columns%s", columnsMutant.name, columnsMutant.red)
			}
			test.Logf("caught %s: Columns%s: %s", columnsMutant.name, columnsMutant.red, result.Difference)
		})
	}
}

type columnsLifecycleObservation struct {
	Stdout   string
	Stderr   string
	ExitCode int
}
type columnsLifecycleResult struct {
	JavaScript             *columnsLifecycleObservation
	Difference             string
	Node, Native           columnsLifecycleObservation
	NodeCount, NativeCount int
}

func columnsLifecycleRun(test *testing.T, products, node, fixture, mutant string) columnsLifecycleResult {
	test.Helper()
	script := filepath.Join(repository, "go/tests/oracle/testdata/stdout_columns/check.py")
	binary := filepath.Join(products, "control")
	if mutant != "" {
		binary = filepath.Join(products, mutant)
	}
	arguments := []string{
		script,
		"--node",
		node,
		"--native",
		binary,
		"--preload",
		filepath.Join(products, "ioctl.so"),
		"--fixture",
		fixture,
		"--root",
		repository,
	}
	if fixture == "ResolvedAwaitResize" {
		if mutant == "" {
			binary = filepath.Join(products, "resolved-await")
			arguments[4] = binary
		}
		arguments = append(
			arguments,
			"--source",
			filepath.Join(repository, "go/tests/oracle/testdata/stdout_columns/resolved_await.a"),
			"--javascript",
			filepath.Join(products, "resolved-await.mjs"),
		)
	}
	_, command := bounded(test, "python3", arguments...)
	var output strings.Builder
	command.Stdout = &output
	command.Stderr = &output
	if runError := child_guard.Run(command, child_guard.Options{}); runError != nil {
		test.Fatalf("pty protocol: %v\n%s", runError, output.String())
	}
	var result columnsLifecycleResult
	if decodeError := json.Unmarshal([]byte(output.String()), &result); decodeError != nil {
		test.Fatalf("pty result: %v\n%s", decodeError, output.String())
	}
	result.Difference = disagreement(
		run{stdout: []byte(result.Node.Stdout), stderr: []byte(result.Node.Stderr), exitCode: result.Node.ExitCode},
		run{
			stdout:   []byte(result.Native.Stdout),
			stderr:   []byte(result.Native.Stderr),
			exitCode: result.Native.ExitCode,
		},
	)
	if result.Difference == "" && result.JavaScript != nil {
		result.Difference = disagreement(run{
			stdout:   []byte(result.Node.Stdout),
			stderr:   []byte(result.Node.Stderr),
			exitCode: result.Node.ExitCode,
		}, run{
			stdout:   []byte(result.JavaScript.Stdout),
			stderr:   []byte(result.JavaScript.Stderr),
			exitCode: result.JavaScript.ExitCode,
		})
	}
	if result.Difference == "" && fixture == "OneRefreshPerSignal" && result.NativeCount != 2 {
		result.Difference = "expected first ioctl plus exactly one refresh per signal"
	}
	test.Log(output.String())
	return result
}

func TestStdoutColumnsRefusesWasi(test *testing.T) {
	test.Parallel()
	path := filepath.Join(repository, "go/tests/oracle/testdata/stdout_columns/columns.a")
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	buildError := native.Build(
		native.C(program),
		filepath.Join(test.TempDir(), "columns.wasm"),
		native_runtime.Options{Target: "wasm32-wasi"},
	)
	var refused *native.TargetRefused
	if !errors.As(buildError, &refused) ||
		refused.Member != "process.stdout.columns" ||
		refused.Reason != "wasi preview1 reports no terminal size" {
		test.Fatalf("want typed, named WASI refusal, got %v", buildError)
	}
	if reason := buildWasi(
		test,
		native.C(program),
		filepath.Join(test.TempDir(), "oracle-columns.wasm"),
	); reason != refused.Error() {
		test.Fatalf("oracle lost named WASI refusal: %q", reason)
	}
}

// No type is widened for the crossing: CheckPure rejects NodeFsFile before a
// Wasm Worker build, and standalone `WASI` emission has the named target refusal.
