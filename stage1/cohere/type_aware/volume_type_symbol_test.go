package type_aware

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Bound the complete process group, including compiler grandchildren. Unix
// process groups work on both Linux and macOS without an external timeout tool.
func typeSymbolExec(limit time.Duration, name string, arguments ...string) (*exec.Cmd, context.CancelFunc) {
	timeoutContext, cancel := context.WithTimeout(context.Background(), limit)
	return typeSymbolExecContext(timeoutContext, name, arguments...), cancel
}

// Both setup and check commands retain cancellation of compiler descendants. No WaitDelay: the runs that read their
// output go through child_guard.Capture, and one would only let TestVolumeTypeSymbolCommandDeadline pass on a Cancel
// that never killed its child.
func typeSymbolExecContext(callerContext context.Context, name string, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(callerContext, name, arguments...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(killError, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return killError
	}
	return command
}

func typeSymbolCommand(directory string, name string, arguments ...string) error {
	// Building shared products has no test deadline; Loom bounds the unit.
	cancelContext, cancel := context.WithCancel(context.Background())
	command := typeSymbolExecContext(cancelContext, name, arguments...)
	defer cancel()
	command.Dir = directory
	// Read through child_guard.Capture, to its end with no WaitDelay deciding when: exec's own copying under a
	// one-second WaitDelay reported exec.ErrWaitDelay whenever the reads hadn't reached EOF a second after the build
	// exited, so a finished build could fail its product under load (#n3gk22h's shape).
	stdout, stderr, captureError := child_guard.Capture(cancelContext, command)
	if captureError != nil {
		return fmt.Errorf("%s: %w\n%s%s", command, captureError, stdout, stderr)
	}
	return nil
}

func typeSymbolMust(harness *harness, label, name string, arguments ...string) result {
	command, cancel := typeSymbolExec(90*time.Second, name, arguments...)
	defer cancel()
	return harness.must(label, command)
}

func typeSymbolOracle(harness *harness) string {
	return typeAwareOverlayOracle(harness, "type-symbol-oracle", "adamic_type_symbol_oracle.go", "oracle_volume.go")
}

func typeSymbolFileHash(path string) (string, error) {
	data, readError := os.ReadFile(path)
	if readError != nil {
		return "", readError
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

// The callback writes only its product directory. Flags key fetched build inputs
// by bytes, not by cache location; Files cover transitive TypeScript imports.
func typeSymbolNativeSpec(
	repository, stage0, name, entry, archive string,
	sanitize bool,
) (build_cache.Inputs, func(string) error, error) {
	files, typeAwareTrackedTypeScriptError := typeAwareTrackedTypeScript(
		repository,
		"stage1/typescript",
		"stage1/cohere/lint",
		"stage1/cohere/type_aware",
	)
	if typeAwareTrackedTypeScriptError != nil {
		return build_cache.Inputs{}, nil, typeAwareTrackedTypeScriptError
	}
	var flags []string
	for _, input := range []struct{ name, path string }{{"stage0", stage0}, {"archive", archive}, {"entry", entry}} {
		sum, typeSymbolFileHashError := typeSymbolFileHash(input.path)
		if typeSymbolFileHashError != nil {
			return build_cache.Inputs{}, nil, typeSymbolFileHashError
		}
		flags = append(flags, input.name+"="+sum)
	}
	flags = append(flags, fmt.Sprintf("sanitize=%t", sanitize))
	for _, key := range []string{
		"ADAMIC_NATIVE_SPLIT",
		"CPATH",
		"C_INCLUDE_PATH",
		"LIBRARY_PATH",
		"SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET",
	} {
		flags = append(flags, key+"="+os.Getenv(key))
	}
	inputs := build_cache.Inputs{Name: "typeaware-" + name, Files: files, Flags: flags, Toolchain: []string{
		build_cache.CompilerReport("clang"),
		build_cache.Tool("clang", "-print-search-dirs"),
		build_cache.Tool("clang", "-print-resource-dir"),
	}}
	build := func(directory string) error {
		arguments := []string{"build", entry, "-o", filepath.Join(directory, "native"), "--tsgo", archive}
		if sanitize {
			arguments = append(arguments, "--sanitize")
		}
		started := time.Now()
		typeSymbolCommandError := typeSymbolCommand(repository, stage0, arguments...)
		// Ignored: the line is a timing note for whoever reads the test's output and decides nothing; the build's own
		// error is returned below.
		fmt.Printf("typeSymbol-build %s cold=%.6fs\n", name, time.Since(started).Seconds())
		return typeSymbolCommandError
	}
	return inputs, build, nil
}

// This generated control set is enumerated live; no total is hard-coded.
// ADAMIC_TEST_SHARD=i/n (zero based) selects shard 000; unset runs it.
const testVolumeTypeSymbolShards = 1

func typeSymbolCases() []string {
	cases := append([]string(nil), volumeControls()...)
	for index := range cases {
		cases[index] += "\nexport {};\n"
	}
	return append(cases, "declare const console: {log():void};\n", "const detached=console.log;\nexport {};\n")
}

func typeSymbolIds(shard int) []int {
	var ids []int
	for index := range typeSymbolCases() {
		if index%testVolumeTypeSymbolShards == shard {
			ids = append(ids, index)
		}
	}
	return ids
}

func TestVolumeTypeSymbolUnion(test *testing.T) {
	test.Parallel()
	seen := make(map[int]bool)
	for shard := 0; shard < testVolumeTypeSymbolShards; shard++ {
		for _, id := range typeSymbolIds(shard) {
			if seen[id] {
				test.Fatalf("repeated case %d", id)
			}
			seen[id] = true
		}
	}
	for index := range typeSymbolCases() {
		if !seen[index] {
			test.Fatalf("missing case %d", index)
		}
	}
	if len(seen) != len(typeSymbolCases()) {
		test.Fatal("unexpected case in union")
	}
	test.Logf("union: %d live cases, %d shards", len(seen), testVolumeTypeSymbolShards)
}

func typeSymbolSurvived(observed, truth result) error {
	if observed.runError != nil {
		return fmt.Errorf("mutant execution: %w %s", observed.runError, observed.stderr)
	}
	if len(observed.stderr) != 0 {
		return fmt.Errorf("mutant execution: %s", observed.stderr)
	}
	if bytes.Equal(observed.stdout, truth.stdout) {
		return fmt.Errorf("type-symbol checker question mutant survived")
	}
	return nil
}

func TestVolumeTypeSymbolPlantedSurvivor(test *testing.T) {
	test.Parallel()
	caught := []int{}
	// Plant identical finding bytes in the assigned shard, using the same validator.
	for shard := 0; shard < testVolumeTypeSymbolShards; shard++ {
		if len(typeSymbolIds(shard)) != 0 &&
			typeSymbolSurvived(result{stdout: []byte("findings")}, result{stdout: []byte("findings")}) != nil {
			caught = append(caught, shard)
		}
	}
	if len(caught) != 1 || caught[0] != 0 {
		test.Fatalf("planted survivor caught by shards %v", caught)
	}
	test.Log("planted surviving type-symbol mutant caught exactly by TestVolumeTypeSymbol_000")
}

func typeSymbolArchive(harness *harness) string {
	return plantedCheckerArchive(
		harness.test,
		"type-symbol-checker.a",
		build_cache.Mutation{
			File:   checkerFacts,
			Before: "name = symbol.Name()",
			After:  "name = symbol.Name() + \"wrong\"",
		},
	)
}

func typeSymbolNativeProduct(harness *harness) string {
	stage0 := harness.stage0()
	archive := typeSymbolArchive(harness)
	inputs, build, typeSymbolNativeSpecError := typeSymbolNativeSpec(
		harness.repository,
		stage0,
		"volume-type-symbol-native",
		filepath.Join(harness.repository, "stage1/cohere/type_aware/volume_suite.ts"),
		archive,
		false,
	)
	if typeSymbolNativeSpecError != nil {
		harness.test.Fatal(typeSymbolNativeSpecError)
	}
	return filepath.Join(build_cache.Product(harness.test, inputs, build), "native")
}

func typeSymbolFixtures(typeawareHarness *harness) ([]string, string) {
	cases := typeSymbolCases()
	data, encodeError := json.Marshal(cases)
	if encodeError != nil {
		typeawareHarness.test.Fatal(encodeError)
	}
	directory := build_cache.Product(typeawareHarness.test, build_cache.Inputs{
		Name:  "volume-type-symbol-fixtures",
		Flags: []string{string(data)},
	}, func(directory string) error {
		local := &harness{test: typeawareHarness.test, repository: typeawareHarness.repository, directory: directory}
		var paths []string
		for _, id := range typeSymbolIds(0) {
			name := fmt.Sprintf("control-%03d.ts", id)
			if id == len(cases)-2 {
				name = "native-globals.d.ts"
			}
			if id == len(cases)-1 {
				name = "native-console.ts"
			}
			paths = append(paths, local.write(name, cases[id]))
		}
		var names []string
		for _, path := range paths {
			names = append(names, filepath.Base(path))
		}
		manifest := local.write("controls.manifest", strings.Join(names, "\n")+"\n")

		_ = manifest
		return nil
	})
	manifest := filepath.Join(directory, "controls.manifest")
	data, readError := os.ReadFile(manifest)
	if readError != nil {
		typeawareHarness.test.Fatal(readError)
	}
	var paths []string
	for _, name := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		paths = append(paths, filepath.Join(directory, name))
	}
	return paths, typeawareHarness.write("controls.manifest", strings.Join(paths, "\n")+"\n")
}

func typeSymbolTruth(harness *harness, oracle string, paths []string, manifest string) result {
	test, repository := harness.test, harness.repository
	configuration := filepath.Join(repository, "stage1/cohere/type_aware/testdata/tsconfig.json")
	// Every root and the config are product inputs; Go-oracle bytes cover its
	// embedded standard-library declarations and compiled production rules.
	oracleHash, typeSymbolFileHashError := typeSymbolFileHash(oracle)
	if typeSymbolFileHashError != nil {
		test.Fatal(typeSymbolFileHashError)
	}
	flags := []string{oracleHash, strings.Join(paths, "\n")}
	for _, path := range paths {
		sum, typeSymbolFileHashError := typeSymbolFileHash(path)
		if typeSymbolFileHashError != nil {
			test.Fatal(typeSymbolFileHashError)
		}
		flags = append(flags, sum)
	}
	outputInputs := build_cache.Inputs{
		Name:      "volume-type-symbol-oracle-output",
		Files:     []string{"stage1/cohere/type_aware/testdata/tsconfig.json"},
		Flags:     flags,
		Toolchain: []string{build_cache.Tool("go", "version")},
	}
	outputDirectory := build_cache.Product(test, outputInputs, func(dir string) error {
		// The oracle's run is the product's fill, as typeSymbolCommand's builds are: no clock of its own, the unit
		// bounds it, so a builder's load never decides the product (#h4hrxpe).
		cancelContext, cancel := context.WithCancel(context.Background())
		defer cancel()
		command := typeSymbolExecContext(cancelContext, oracle, configuration, manifest)
		command.Dir = repository
		// Read through child_guard.Capture for typeSymbolCommand's reason: a WaitDelay could fail a run that had
		// finished but was slow to drain.
		stdout, stderr, captureError := child_guard.Capture(cancelContext, command)
		if captureError != nil {
			return fmt.Errorf("oracle: %w %s", captureError, stderr)
		}
		// Each finding names its fixture in the fixtures product, by that product's key (#tqrqx60).
		return os.WriteFile(filepath.Join(dir, "findings"), []byte(build_cache.Relative(string(stdout))), 0o444)
	})
	truthBytes, readError := os.ReadFile(filepath.Join(outputDirectory, "findings"))
	if readError != nil {
		test.Fatal(readError)
	}
	return result{stdout: []byte(build_cache.Absolute(string(truthBytes)))}
}

func TestVolumeTypeSymbol_000(test *testing.T) {
	test.Parallel()
	if selector := os.Getenv("ADAMIC_TEST_SHARD"); selector != "" {
		var index int
		var count int
		if _, scanError := fmt.Sscanf(
			selector,
			"%d/%d",
			&index,
			&count,
		); scanError != nil || count < 1 || index < 0 || index >= count {
			test.Fatalf("invalid ADAMIC_TEST_SHARD %q", selector)
		}
		if index != 0 {
			test.Skip("assigned to shard selector 0")
		}
	}
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	harness := &harness{test: test, repository: repository, directory: test.TempDir()}
	oracle := typeSymbolOracle(harness)
	mutant := typeSymbolNativeProduct(harness)
	configuration := filepath.Join(repository, "stage1/cohere/type_aware/testdata/tsconfig.json")
	paths, manifest := typeSymbolFixtures(harness)
	truth := typeSymbolTruth(harness, oracle, paths, manifest)
	observed := typeSymbolMust(harness, "type-symbol-run", mutant, configuration, manifest)
	if typeSymbolSurvivedError := typeSymbolSurvived(observed, truth); typeSymbolSurvivedError != nil {
		test.Fatal(typeSymbolSurvivedError)
	}
	test.Logf(
		"type-symbol mutant caught at byte %d over %d cases",
		firstDifference(observed.stdout, truth.stdout),
		len(paths),
	)
}

func TestVolumeTypeSymbolCommandDeadline(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_TYPE_SYMBOL_DEADLINE_CHILD") == "1" {
		time.Sleep(30 * time.Second)
		return
	}
	command, cancel := typeSymbolExec(
		100*time.Millisecond,
		os.Args[0],
		"-test.run=^TestVolumeTypeSymbolCommandDeadline$",
	)
	defer cancel()
	command.Env = append(os.Environ(), "ADAMIC_TYPE_SYMBOL_DEADLINE_CHILD=1")
	runError := command.Run()
	if runError == nil {
		test.Fatal("deadline child escaped cancellation")
	}
	// The child sleeps 30 s and then exits 0, so ending by `SIGKILL` is the deadline's Cancel at work, and nothing
	// else.
	if command.ProcessState == nil {
		test.Fatalf("deadline child never started: %v", runError)
	}
	status, isWaitStatus := command.ProcessState.Sys().(syscall.WaitStatus)
	if !isWaitStatus || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		test.Fatalf("deadline failed to bound child: %v", runError)
	}
}
