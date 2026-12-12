package typescript_go_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

type bridgeCase struct {
	name, piece, file string
	round             int
	check             func(*bridgeRun, string, int)
}

func bridgeShard() (int, int, error) {
	value := os.Getenv("ADAMIC_TEST_SHARD")
	if value == "" {
		return 0, 1, nil
	}
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("ADAMIC_TEST_SHARD must be i/n")
	}
	index, parseError := strconv.Atoi(parts[0])
	if parseError != nil {
		return 0, 0, parseError
	}
	count, parseError := strconv.Atoi(parts[1])
	if parseError != nil || count < 1 || index < 0 || index >= count {
		return 0, 0, fmt.Errorf("ADAMIC_TEST_SHARD must satisfy 0 <= i < n")
	}
	return index, count, nil
}

func bridgeFileActive(file string) bool {
	return file == "" || (file == "sample.ts") == (os.Getenv("ADAMIC_TSGO_CORPUS") == "")
}
func bridgeCaseActive(index int) bool {
	shard, count, bridgeShardError := bridgeShard()
	return bridgeShardError == nil && bridgeFileActive(bridgeCases[index].file) && index%count == shard
}

// Not parallel: bridge subprocess timing and sanitizer probes share the machine.
// Each root is independently selectable; corpus pieces also have one shard owner.
func runBridgeCase(test *testing.T, index int) {
	if _, _, bridgeShardError := bridgeShard(); bridgeShardError != nil {
		test.Fatal(bridgeShardError)
	}
	if !bridgeCaseActive(index) {
		test.Skip("piece belongs to another corpus mode or shard")
	}
	repository, absolutePathError := filepath.Abs("../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	run := &bridgeRun{test: test, repository: repository, scratch: test.TempDir()}
	unit := bridgeCases[index]
	for _, name := range bridgeCaseProducts(unit.piece) {
		run.product(name)
	}

	unit.check(run, unit.file, unit.round)
}

type bridgeRun struct {
	test                *testing.T
	repository, scratch string
}

func (run *bridgeRun) product(name string) string {
	run.test.Helper()
	return bridgeProduct(run.test, run.repository, name)
}
func (run *bridgeRun) sample() string {
	return filepath.Join(run.repository, "go/compiler/bridge/typescript_go/testdata/sample.ts")
}
func (run *bridgeRun) configuration() string {
	return filepath.Join(run.repository, "go/compiler/bridge/typescript_go/testdata/tsconfig.json")
}

// command is binary bound to the test: run, answers and bridgeRegion run it until it exits, its process group killed
// when the test ends or test_deadline's teardown comes before go test's alarm, and a run the teardown killed fails the
// test.
func (run *bridgeRun) command(binary string, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(run.test.Context(), binary, arguments...)
	command.Dir = run.repository
	return command
}

// run is command's stdout and stderr on one pipe, in the order it wrote them, and its exit.
func (run *bridgeRun) run(name string, command *exec.Cmd) ([]byte, error) {
	run.test.Helper()
	var output bytes.Buffer
	teardownContext := test_deadline.Context(run.test)
	captureError := child_guard.CaptureCombined(teardownContext, command, &output)
	if write := os.WriteFile(filepath.Join(run.scratch, name+".log"), output.Bytes(), 0o644); write != nil {
		run.test.Fatal(write)
	}
	if teardownContext.Err() != nil {
		run.test.Fatalf("%s ran to the test's teardown: %v\n%s", name, captureError, output.Bytes())
	}
	return output.Bytes(), captureError
}
func (run *bridgeRun) mustRun(name string, command *exec.Cmd) []byte {
	run.test.Helper()
	output, runError := run.run(name, command)
	if runError != nil {
		run.test.Fatalf("%s: %v\n%s", name, runError, output)
	}
	return output
}
func bridgeRoots(repository string) []string {
	if corpus := os.Getenv("ADAMIC_TSGO_CORPUS"); corpus != "" {
		roots := []string{}
		for _, file := range []string{"checker.ts", "parser.ts", "types.ts", "utilities.ts"} {
			roots = append(roots, filepath.Join(corpus, "src/compiler", file))
		}
		return roots
	}
	return []string{filepath.Join(repository, "go/compiler/bridge/typescript_go/testdata/sample.ts")}
}
func bridgePositions(text []byte) []int {
	count := min(400, len(text))
	positions := make([]int, count)
	for index := range positions {
		positions[index] = index * len(text) / count
	}
	return positions
}
func (run *bridgeRun) arguments(file string) []string {
	run.test.Helper()
	roots := bridgeRoots(run.repository)
	var queries strings.Builder
	count := 0
	for _, path := range roots {
		if filepath.Base(path) != file {
			continue
		}
		text, readError := os.ReadFile(path)
		if readError != nil {
			run.test.Fatal(readError)
		}
		for _, position := range bridgePositions(text) {
			fmt.Fprintf(&queries, "%s\t%d\n", path, position)
			count++
		}
	}
	if count == 0 {
		run.test.Fatal("no queries in the active corpus piece")
	}
	manifest := filepath.Join(run.scratch, "queries.tsv")
	if writeError := os.WriteFile(manifest, []byte(queries.String()), 0o644); writeError != nil {
		run.test.Fatal(writeError)
	}
	run.test.Logf("queries: %s, %d positions, %d unchanged program roots", file, count, len(roots))
	return append([]string{run.configuration(), manifest}, roots...)
}
func (run *bridgeRun) answers(name, binary string, arguments []string, timing bool) []byte {
	run.test.Helper()
	command := run.command(binary, arguments...)
	if timing {
		command.Env = append(os.Environ(), "ADAMIC_TSGO_TIMING=1")
	}
	teardownContext := test_deadline.Context(run.test)
	stdout, stderr, captureError := child_guard.Capture(teardownContext, command)
	if write := os.WriteFile(filepath.Join(run.scratch, name+".log"), stderr, 0o644); write != nil {
		run.test.Fatal(write)
	}
	if teardownContext.Err() != nil {
		run.test.Fatalf("%s ran to the test's teardown: %v\n%s", name, captureError, stderr)
	}
	if captureError != nil {
		run.test.Fatalf("%s: %v\n%s", name, captureError, stderr)
	}
	if timing {
		run.test.Logf("%s: %s", name, strings.TrimSpace(string(stderr)))
	} else if len(stderr) != 0 {
		run.test.Fatalf("%s sanitizer stderr: %s", name, stderr)
	}
	return stdout
}
func bridgeAbi(run *bridgeRun, _ string, _ int) {
	output := run.mustRun("api", run.command(run.product("api"), run.configuration(), run.sample(), "check"))
	run.test.Logf("C ABI: 100 queries, owned outputs, handles and argument checks; %s", output)
}
func bridgeExpectedFailure(run *bridgeRun, name, driver, mode, message string) {
	run.test.Helper()
	output, runError := run.run(name, run.command(run.product(driver), run.configuration(), run.sample(), mode))
	if runError == nil || !bytes.Contains(output, []byte(message)) {
		run.test.Fatalf("%s escaped: %v\n%s", name, runError, output)
	}
	run.test.Logf("%s: %s", name, message)
}
func bridgeInputLength(run *bridgeRun, _ string, _ int) {
	bridgeExpectedFailure(run, "input-length", "api", "length", "AddressSanitizer: heap-buffer-overflow")
}
func bridgeOutputLength(run *bridgeRun, _ string, _ int) {
	bridgeExpectedFailure(run, "output-length", "length-driver", "check", "AddressSanitizer: heap-buffer-overflow")
}
func bridgeStale(run *bridgeRun, _ string, _ int) {
	bridgeExpectedFailure(
		run,
		"stale-handle",
		"stale-driver",
		"check",
		"tsgo_query(handle, file, 14, &answer, &error) == TSGO_HANDLE",
	)
}
func bridgeOutputFree(run *bridgeRun, _ string, _ int) {
	bridgeExpectedFailure(run, "output-free", "leak-driver", "check", "LeakSanitizer: detected memory leaks")
}
func bridgeUnlinked(run *bridgeRun, mode string, _ int) {
	arguments := []string{mode, filepath.Join(run.repository, "go/compiler/bridge/typescript_go/testdata/queries.a")}
	if mode == "build" {
		arguments = append(arguments, "-o", filepath.Join(run.scratch, "unlinked"))
	}
	output, runError := run.run("refusal-"+mode, run.command(run.product("stage0"), arguments...))
	if runError == nil || !bytes.Contains(output, []byte("unlinked typescript-go library call")) {
		run.test.Fatalf("unlinked %s was not refused: %v\n%s", mode, runError, output)
	}
	run.test.Logf("%s refuses unlinked checker calls", mode)
}
func bridgeUnlinkedBuild(run *bridgeRun, _ string, _ int)      { bridgeUnlinked(run, "build", 0) }
func bridgeUnlinkedC(run *bridgeRun, _ string, _ int)          { bridgeUnlinked(run, "c", 0) }
func bridgeUnlinkedJavaScript(run *bridgeRun, _ string, _ int) { bridgeUnlinked(run, "js", 0) }
func bridgeOracle(run *bridgeRun, file string, _ int) {
	arguments := run.arguments(file)
	truth := run.answers("go", run.product("oracle"), arguments, true)
	observed := run.answers("native-asan", run.product("native-asan"), arguments, false)
	if !bytes.Equal(truth, observed) {
		run.test.Fatalf("native oracle mismatch at byte %d", firstDifference(truth, observed))
	}
	run.test.Logf("oracle: %s, %d bytes identical under ASan/UBSan/LSan", file, len(truth))
}
func bridgeTiming(run *bridgeRun, file string, round int) {
	arguments := run.arguments(file)
	truth := run.answers("go-baseline", run.product("oracle"), arguments, true)
	observed := run.answers(fmt.Sprintf("native-round-%d", round), run.product("native"), arguments, true)
	direct := run.answers(fmt.Sprintf("go-round-%d", round), run.product("oracle"), arguments, true)
	if !bytes.Equal(truth, observed) || !bytes.Equal(truth, direct) {
		run.test.Fatal("timed answers changed")
	}
}
func bridgeWrongPosition(run *bridgeRun, file string, _ int) {
	arguments := run.arguments(file)
	truth := run.answers("go", run.product("oracle"), arguments, true)
	observed := run.answers("wrong-position", run.product("wrong-native"), arguments, false)
	if bytes.Equal(truth, observed) {
		run.test.Fatal("wrong-position type string escaped oracle")
	}
	run.test.Logf("wrong-position: oracle mismatch at byte %d", firstDifference(truth, observed))
}
func bridgeLinkage(run *bridgeRun, _ string, _ int) {
	command := run.command(
		run.product("linkage.test"),
		append(
			[]string{"-test.run=^TestTsGoRequiresLink$", "-test.count=1", "-test.v"},
			test_deadline.ChildTimeout(run.test)...,
		)...,
	)
	command.Dir = filepath.Join(run.repository, "go/compiler/bridge/typescript_go")
	output, runError := run.run("linkage-mutant", command)
	if runError == nil || !bytes.Contains(output, []byte("lowering accepted an unlinked checker call")) {
		run.test.Fatalf("linkage mutant escaped refusal test: %v\n%s", runError, output)
	}
	run.test.Log("linkage mutant: refusal test catches the missing guard")
}
func bridgeRegion(run *bridgeRun, _ string, _ int) {
	manifest := filepath.Join(run.scratch, "region.tsv")
	if writeError := os.WriteFile(manifest, []byte(run.sample()+"\t14\n"), 0o644); writeError != nil {
		run.test.Fatal(writeError)
	}
	arguments := []string{run.configuration(), manifest, run.sample()}
	run.mustRun("region-oracle", run.command(run.product("oracle"), arguments...))
	truth := run.answers("region-frame", run.product("oracle"), arguments, true)
	frame := bytes.SplitN(truth, []byte("\n"), 2)
	var kind int
	var symbolLength int
	var typeLength int
	if len(frame) != 2 {
		run.test.Fatal("invalid region oracle frame")
	}
	if _, scanError := fmt.Sscanf(string(frame[0]), "%d %d %d", &kind, &symbolLength, &typeLength); scanError != nil {
		run.test.Fatal(scanError)
	}
	if symbolLength+typeLength > len(frame[1]) {
		run.test.Fatal("short region oracle frame")
	}
	expected := fmt.Sprintf("%d\n", len(utf16.Encode([]rune(string(frame[1][:symbolLength+typeLength])))))
	teardownContext := test_deadline.Context(run.test)
	answer, report, captureError := child_guard.Capture(
		teardownContext,
		run.command(run.product("healthy-region"), run.configuration(), run.sample()),
	)
	if teardownContext.Err() != nil {
		run.test.Fatalf("region probe ran to the test's teardown: %v\n%s", captureError, report)
	}
	if captureError != nil || string(answer) != expected || !strings.HasSuffix(string(report), " regions 1\n") {
		run.test.Fatalf(
			"region probe did not use one region and agree with Go: %v stdout=%q stderr=%s",
			captureError,
			answer,
			report,
		)
	}
	run.test.Logf(
		"region probe: Go and native answer %s; %s",
		strings.TrimSpace(expected),
		strings.TrimSpace(string(report)),
	)
}
func bridgeRegionOwnership(run *bridgeRun, _ string, _ int) {
	command := run.command(run.product("region-native"), run.configuration(), run.sample())
	// LeakSanitizer counts a stale copy of the leaked pointer, left on a stack or in a register, as a root, and then
	// misses the leak. Whether one survives depends on the code the native links: with its archive's cgo built by clang
	// rather than gcc (toolchain.Environment), the default options missed it in 4 of 10 runs on Workshop. Without those
	// roots, only globals, the heap and thread-local storage reach the result, so the unowned heap result is found
	// every run.
	//
	// Without those roots it also can't reach the 24-byte record the Go scheduler allocates when it starts another
	// thread (runtime.newm), which it does only when the box is busy: at load 41 on Cloud the healthy control reported
	// that and nothing else (#mcc0a90). Both runs suppress exactly that frame, so the control fails only on the
	// program's own memory, and the leak check below can't be satisfied by a scheduler thread in place of the unowned
	// result.
	suppressions := filepath.Join(run.scratch, "region-ownership.supp")
	if writeError := os.WriteFile(suppressions, []byte("leak:runtime.newm\n"), 0o644); writeError != nil {
		run.test.Fatal(writeError)
	}
	options := "LSAN_OPTIONS=use_stacks=0:use_registers=0:print_suppressions=0:suppressions=" + suppressions
	command.Env = append(os.Environ(), options)
	// The control: without those roots LeakSanitizer also reports memory a live frame still holds at exit, so the same
	// options must find nothing in healthy-region, the owned variant of this program, sanitized too. Then the report
	// below is the unowned result's, not the options' (Markup's review).
	// Mutants: the control run on region-native reds it (an owned variant that leaks), and the check run on
	// healthy-region reds it (a leaking variant with no report).
	control := run.command(run.product("healthy-region"), run.configuration(), run.sample())
	control.Env = append(os.Environ(), options)
	if output, runError := run.run(
		"region-ownership-control",
		control,
	); runError != nil || bytes.Contains(output, []byte("LeakSanitizer")) {
		run.test.Fatalf("owned region variant reported under %s: %v\n%s", options, runError, output)
	}
	output, runError := run.run("region-ownership", command)
	if runError == nil || !bytes.Contains(output, []byte("LeakSanitizer: detected memory leaks")) {
		run.test.Fatalf("heap result in region variant escaped LSan: %v\n%s", runError, output)
	}
	run.test.Log("region ownership: LeakSanitizer catches the unowned heap result")
}
