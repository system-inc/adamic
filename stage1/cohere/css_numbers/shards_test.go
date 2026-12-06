package css_numbers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/css_numbers/oracles"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/compiler_inputs"
	_ "github.com/system-inc/adamic/internal/compiler_job_server"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
)

var numbersEncode = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`)

func numbersInput(texts []string) []byte { return oracles.Input(texts) }

type numbersMutation struct{ name, from, to string }

var numbersMutations = []numbersMutation{
	{"quoted-numbers", "quotedEnd >= 0", "quotedEnd < -1"},
	{"unknown-unit", "unit !== ''", "unit === ''"},
	{"word-prefix", "!match.hasWordPart", "match.hasWordPart || !match.hasWordPart"},
}

type numbersUnit struct {
	name, kind, side string
	lo, hi           int
	ids              []string
}

// Case IDs name enumeration positions, not text hashes: identical texts remain separate cases.
func numbersCaseId(kind string, index int, preference string) string {
	return fmt.Sprintf("%s-%06d-%s", kind, index, preference)
}

func numbersUnits(corpus numbersCorpus) []numbersUnit {
	var units []numbersUnit
	for _, bounds := range oracles.BatchRanges(len(corpus.texts)) {
		lo, hi := bounds[0], bounds[1]
		unit := numbersUnit{name: fmt.Sprintf("batch-%06d-%06d", lo, hi-1), kind: "batch", lo: lo, hi: hi}
		for index := lo; index < hi; index++ {
			for _, pref := range []string{"d", "s"} {
				unit.ids = append(unit.ids, numbersCaseId("batch", index, pref))
			}
		}
		units = append(units, unit)
	}
	for index := range corpus.raw {
		units = append(units, numbersUnit{name: fmt.Sprintf("raw-%06d", index), kind: "raw", lo: index, hi: index + 1,
			ids: []string{numbersCaseId("raw", index, "d"), numbersCaseId("raw", index, "s")}})
	}
	for index, mutation := range numbersMutations {
		units = append(units, numbersUnit{
			name: "mutant-" + mutation.name,
			kind: "mutant",
			lo:   index,
			hi:   index + 1,
			ids:  []string{"mutant-" + mutation.name},
		})
	}
	for _, side := range []string{"Go", "native", "Node", "Prettier"} {
		units = append(units, numbersUnit{
			name: "throughput-" + side,
			kind: "throughput",
			side: side,
			ids:  []string{"throughput-" + side},
		})
	}
	for ordinal := range units {
		units[ordinal].name = fmt.Sprintf("shard-%03d", ordinal)
	}

	return units
}

// Build the unsplit census independently of numbersUnits. Mutant and throughput cases
// each retain their full-corpus checks; the batch and raw preferences are counted individually.
func numbersUnionError(corpus numbersCorpus, units []numbersUnit) error {
	expected := make(map[string]bool)
	for kind, count := range map[string]int{"batch": len(corpus.texts), "raw": len(corpus.raw)} {
		for index := 0; index < count; index++ {
			for _, pref := range []string{"d", "s"} {
				expected[numbersCaseId(kind, index, pref)] = true
			}
		}
	}
	for _, numbersMutation := range numbersMutations {
		expected["mutant-"+numbersMutation.name] = true
	}
	for _, side := range []string{"Go", "native", "Node", "Prettier"} {
		expected["throughput-"+side] = true
	}
	seen := make(map[string]string)
	names := make(map[string]bool)
	total := 0
	for _, unit := range units {
		if names[unit.name] {
			return fmt.Errorf("repeated unit %s", unit.name)
		}
		names[unit.name] = true
		var actualIds []string
		switch unit.kind {
		case "batch", "raw":
			limit := len(corpus.texts)
			if unit.kind == "raw" {
				limit = len(corpus.raw)
			}
			if unit.lo < 0 || unit.hi > limit || unit.lo >= unit.hi {
				return fmt.Errorf("invalid range in %s", unit.name)
			}
			if unit.kind == "raw" && unit.hi != unit.lo+1 {
				return fmt.Errorf("raw unit %s must contain one file", unit.name)
			}
			for index := unit.lo; index < unit.hi; index++ {
				for _, pref := range []string{"d", "s"} {
					actualIds = append(actualIds, numbersCaseId(unit.kind, index, pref))
				}
			}
		case "mutant":
			if unit.lo < 0 || unit.lo >= len(numbersMutations) {
				return fmt.Errorf("invalid mutant in %s", unit.name)
			}
			actualIds = []string{"mutant-" + numbersMutations[unit.lo].name}
		case "throughput":
			actualIds = []string{"throughput-" + unit.side}
		default:
			return fmt.Errorf("unknown unit kind %q", unit.kind)
		}
		if strings.Join(actualIds, "\n") != strings.Join(unit.ids, "\n") {
			return fmt.Errorf("case IDs differ from executable range in %s", unit.name)
		}
		for _, id := range unit.ids {
			total++
			if !expected[id] {
				return fmt.Errorf("unexpected case %s in %s", id, unit.name)
			}
			if first, ok := seen[id]; ok {
				return fmt.Errorf("repeated case %s in %s and %s", id, first, unit.name)
			}
			seen[id] = unit.name
		}
	}
	if total != len(expected) {
		return fmt.Errorf("union count %d, unsplit count %d", total, len(expected))
	}
	for id := range expected {
		if _, ok := seen[id]; !ok {
			return fmt.Errorf("missing case %s", id)
		}
	}
	return nil
}

func verifyNumbersUnion(test *testing.T, corpus numbersCorpus, units []numbersUnit) {
	test.Helper()
	if unionError := numbersUnionError(corpus, units); unionError != nil {
		test.Fatal(unionError)
	}
	test.Logf(
		"union: %d batch preferences + %d raw preferences + %d mutants + 4 throughput sides = %d unique case IDs across %d units; equals unsplit enumeration",
		len(corpus.texts)*2,
		len(corpus.raw)*2,
		len(numbersMutations),
		len(corpus.texts)*2+len(corpus.raw)*2+len(numbersMutations)+4,
		len(units),
	)
}

func numbersSelection(value string, units []numbersUnit) ([]numbersUnit, error) {
	if value == "" {
		return units, nil
	}
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return nil, fmt.Errorf("ADAMIC_TEST_SHARD must be zero-based i/n, got %q", value)
	}
	index, iError := strconv.Atoi(parts[0])
	count, nError := strconv.Atoi(parts[1])
	if iError != nil || nError != nil || count <= 0 || index < 0 || index >= count {
		return nil, fmt.Errorf("ADAMIC_TEST_SHARD must satisfy 0 <= i < n, got %q", value)
	}
	var selected []numbersUnit
	for ordinal, unit := range units {
		if ordinal%count == index {
			selected = append(selected, unit)
		}
	}
	return selected, nil
}

func selectedNumbersUnits(test *testing.T, units []numbersUnit) []numbersUnit {
	test.Helper()
	selected, numbersSelectionError := numbersSelection(os.Getenv("ADAMIC_TEST_SHARD"), units)
	if numbersSelectionError != nil {
		test.Fatal(numbersSelectionError)
	}
	test.Logf("selection: %d/%d units, ADAMIC_TEST_SHARD=%q", len(selected), len(units), os.Getenv("ADAMIC_TEST_SHARD"))
	return selected
}

// Every non-Go product uses the shared cache, including temporary mutants.
// The Go oracle is build_cache.GoBuildIn's product (numbersPreparedOracle); products are immutable.
type numbersInputs = oracles.Inputs

func numbersProduct(test *testing.T, inputs numbersInputs, build func(dir string) error) string {
	test.Helper()
	keyed := numbersCacheInputs(test, inputs)
	return build_cache.Product(test, keyed, build)
}

// Temporary generated inputs are keyed by content and logical filename. Their
// directory names never enter a key; repository inputs stay repository-relative.
func numbersCacheInputs(test *testing.T, inputs numbersInputs) build_cache.Inputs {
	return oracles.CacheInputs(test, inputs)
}

// numbersCompilerFiles is compiler_inputs.Lowering, the compiler's exact repository paths, as numbersInputs names a
// repository file: through repository, from this package's directory.
func numbersCompilerFiles() []string {
	var files []string
	for _, path := range compiler_inputs.Lowering() {
		files = append(files, repository+"/"+path)
	}
	return files
}

type numbersProgram struct{ dir, main, cFile, javascript string }

// numbersProgramInputs keys the port lowered from main: the compiler, and main with the numbers.ts beside it and the
// css_strings strings.ts it imports.
func numbersProgramInputs(name, main string) numbersInputs {
	// Reads: stage1/cohere/css_strings/strings.ts
	return numbersInputs{
		Name: name + " lowering and backends", Files: append(
			numbersCompilerFiles(),
			main,
			filepath.Join(filepath.Dir(main), "numbers.ts"),
			filepath.Join(filepath.Dir(main), "../css_strings/strings.ts"),
		),
		Toolchain: runtime.Version() + "; checker d92d9bfee114c80be2c375d72edae966176e3a4f",
	}
}

func buildNumbersProgram(test *testing.T, name, main string) numbersProgram {
	test.Helper()
	dir := numbersProduct(test, numbersProgramInputs(name, main), func(dir string) error {
		loaded, loadError := load.Load([]string{main})
		if loadError != nil {
			return loadError
		}
		program, lowerError := lower.Lower(context.Background(), loaded)
		if lowerError != nil {
			return lowerError
		}
		if writeError := os.WriteFile(
			filepath.Join(dir, "program.c"),
			[]byte(native.C(program)),
			0o644,
		); writeError != nil {
			return writeError
		}
		return os.WriteFile(filepath.Join(dir, "program.mjs"), []byte(javascript.JavaScript(program)), 0o644)
	})
	return numbersProgram{
		dir:        dir,
		main:       main,
		cFile:      filepath.Join(dir, "program.c"),
		javascript: filepath.Join(dir, "program.mjs"),
	}
}

// numbersClangToolchain is clang by its report, without where this machine installed it (#t37sw0f).
func numbersClangToolchain(test *testing.T) string {
	test.Helper()
	// Read through child_guard.Capture for numbersExecute's reason: a WaitDelay could fail a run that had finished.
	command, commandContext := numbersSetupCommand(test, "clang", "--version")
	if _, _, captureError := child_guard.Capture(commandContext, command); captureError != nil {
		test.Fatal(captureError)
	}
	return build_cache.CompilerReport("clang")
}

// numbersNativeInputs keys the native binary native.Build makes from c: the compiler, whose native.Build links more
// than internal/native (internal/ir, internal/flow, internal/toolchain, bridge/typescript_go), and c by content.
func numbersNativeInputs(name, cFile string, options native_runtime.Options, clang string) numbersInputs {
	return numbersInputs{
		Name:      name,
		Files:     append(numbersCompilerFiles(), cFile),
		Flags:     native_runtime.Flags(options),
		Toolchain: clang,
	}
}

func buildNumbersNative(test *testing.T, name string, program numbersProgram, sanitize bool) string {
	test.Helper()
	options := native_runtime.Options{Sanitize: sanitize}
	dir := numbersProduct(test, numbersNativeInputs(
		name,
		program.cFile,
		options,
		numbersClangToolchain(test),
	), func(dir string) error {
		source, readError := os.ReadFile(program.cFile)
		if readError != nil {
			return readError
		}
		return native.Build(string(source), filepath.Join(dir, "port"), options)
	})
	return filepath.Join(dir, "port")
}

func prepareNumbersMutant(test *testing.T, mutation numbersMutation) string {
	test.Helper()
	parent := numbersTopTempDirectory(test)
	scratch := filepath.Join(parent, "css_numbers")
	if createDirectoryError := os.Mkdir(scratch, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if createDirectoryError := os.Mkdir(filepath.Join(parent, "css_strings"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	dependency, readError := os.ReadFile("../css_strings/strings.ts")
	if readError != nil {
		test.Fatal(readError)
	}
	write(test, filepath.Join(parent, "css_strings/strings.ts"), dependency)
	source, readError := os.ReadFile("numbers.ts")
	if readError != nil {
		test.Fatal(readError)
	}
	if strings.Count(string(source), mutation.from) != 1 {
		test.Fatal("mutant must change one site")
	}
	write(
		test,
		filepath.Join(scratch, "numbers.ts"),
		[]byte(strings.Replace(string(source), mutation.from, mutation.to, 1)),
	)
	source, readError = os.ReadFile("main.ts")
	if readError != nil {
		test.Fatal(readError)
	}
	main := filepath.Join(scratch, "main.ts")
	write(test, main, source)
	return main
}

func numbersSanitizerEnvironment(leak bool) []string {
	if runtime.GOOS != "linux" {
		return nil
	}
	if leak {
		return []string{"ASAN_OPTIONS=detect_leaks=1"}
	}
	return []string{"ASAN_OPTIONS=detect_leaks=0"}
}

func numbersLeaks(test *testing.T, sanitized, unsanitized string, arguments ...string) {
	test.Helper()
	switch runtime.GOOS {
	case "linux":
		run := numbersExecute(test, numbersSanitizerEnvironment(true), sanitized, arguments...)
		if run.exitCode != 0 {
			test.Fatalf("leaks: exit %d\n%s", run.exitCode, run.stderr)
		}
	case "darwin":
		run := numbersExecute(test, nil, "leaks", append([]string{"--atExit", "--", unsanitized}, arguments...)...)
		if run.exitCode != 0 {
			test.Fatalf("leaks: %s", run.stdout)
		}
	default:
		test.Fatalf("no leak check for %s", runtime.GOOS)
	}
}

func numbersOutputError(unit numbersUnit, side string, got, want []byte) error {
	lines := func(output []byte) [][]byte {
		if len(output) == 0 {
			return nil
		}
		return bytes.Split(bytes.TrimSuffix(output, []byte("\n")), []byte("\n"))
	}
	gotLines, wantLines := lines(got), lines(want)
	if len(gotLines) != len(unit.ids) || len(wantLines) != len(unit.ids) {
		return fmt.Errorf(
			"%s %s: output count got %d want %d census %d",
			unit.name,
			side,
			len(gotLines),
			len(wantLines),
			len(unit.ids),
		)
	}
	for index := range wantLines {
		if !bytes.Equal(gotLines[index], wantLines[index]) {
			return fmt.Errorf("%s %s: disagreement in case %s", unit.name, side, unit.ids[index])
		}
	}
	// Preserve the original byte-for-byte check, including the final newline.
	if !bytes.Equal(got, want) {
		return fmt.Errorf("%s %s: raw stdout disagreement", unit.name, side)
	}
	return nil
}

func checkNumbersOutput(test *testing.T, unit numbersUnit, side string, got, want []byte) {
	test.Helper()
	if outputError := numbersOutputError(unit, side, got, want); outputError != nil {
		test.Fatal(outputError)
	}
}

func TestCssNumbersUnion(test *testing.T) {
	test.Parallel()
	corpus := enumerateNumbers(test)
	units := numbersUnits(corpus)
	verifyNumbersUnion(test, corpus, units)
	if unionError := numbersUnionError(corpus, units[1:]); unionError == nil {
		test.Fatal("missing range survived")
	}
	repeated := append(append([]numbersUnit{}, units...), units[0])
	repeated[len(repeated)-1].name = "repeated-range"
	repeatedUnionError := numbersUnionError(corpus, repeated)
	if repeatedUnionError == nil || !strings.Contains(repeatedUnionError.Error(), "repeated case") {
		test.Fatalf("repeated range: %v", repeatedUnionError)
	}
	// Gate selections partition every unit once, even when n exceeds the unit count.
	for _, count := range []int{1, 2, 7, len(units) + 1} {
		var union []numbersUnit
		for index := 0; index < count; index++ {
			selected, numbersSelectionError := numbersSelection(fmt.Sprintf("%d/%d", index, count), units)
			if numbersSelectionError != nil {
				test.Fatal(numbersSelectionError)
			}
			union = append(union, selected...)
		}
		if unionError := numbersUnionError(corpus, union); unionError != nil {
			test.Fatal(unionError)
		}
	}
	for _, bad := range []string{"0/0", "-1/2", "2/2", "1", "a/2", "1/2/3"} {
		if _, numbersSelectionError := numbersSelection(bad, units); numbersSelectionError == nil {
			test.Fatalf("accepted %q", bad)
		}
	}
}

// The child uses the same comparator and batch-unit IDs as the real oracle checks.
// A disagreement is planted in exactly one preference case. All units execute;
// the parent requires exactly one failed unit, with its case ID and shard name.
func TestCssNumbersPlantedDisagreement(test *testing.T) {
	test.Parallel()
	corpus := enumerateNumbers(test)
	units := numbersUnits(corpus)
	verifyNumbersUnion(test, corpus, units)
	const planted = "batch-002049-s"
	var owner string
	for _, unit := range units {
		for _, id := range unit.ids {
			if id == planted {
				owner = unit.name
			}
		}
	}
	if owner == "" {
		test.Fatal("planted case absent")
	}
	if os.Getenv("ADAMIC_CSSNUMBERS_DISAGREEMENT_PROBE") == "1" {
		for _, unit := range units {
			if unit.kind != "batch" {
				continue
			}
			test.Run(unit.name, func(test *testing.T) {
				test.Parallel()
				var want strings.Builder
				var got strings.Builder
				for _, id := range unit.ids {
					want.WriteString(id + "\n")
					if id == planted {
						got.WriteString("planted disagreement\n")
					} else {
						got.WriteString(id + "\n")
					}
				}
				checkNumbersOutput(test, unit, "planted", []byte(got.String()), []byte(want.String()))
			})
		}
		return
	}
	binary, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	run := numbersExecute(
		test,
		[]string{"ADAMIC_CSSNUMBERS_DISAGREEMENT_PROBE=1"},
		binary,
		"-test.run=^TestCssNumbersPlantedDisagreement$",
		"-test.v",
		"-test.parallel=4",
	)
	if run.exitCode != 1 || len(run.stderr) != 0 {
		test.Fatalf("probe exit %d stderr %s", run.exitCode, run.stderr)
	}
	failedPrefix := "--- FAIL: TestCssNumbersPlantedDisagreement/"
	if strings.Count(string(run.stdout), failedPrefix) != 1 ||
		!strings.Contains(string(run.stdout), failedPrefix+owner+" (") ||
		!strings.Contains(string(run.stdout), "disagreement in case "+planted) {
		test.Fatalf("expected only shard %s to catch %s:\n%s", owner, planted, run.stdout)
	}
	test.Logf("planted disagreement %s caught by exactly shard %s", planted, owner)
}

func numbersSetupOracleAnswers(
	test *testing.T,
	name, command string,
	arguments []string,
	data []byte,
	identity string,
) run {
	return numbersOracleAnswersWithCommand(test, name, command, arguments, data, identity, numbersSetupCommand)
}

func numbersOracleAnswersWithCommand(
	test *testing.T,
	name, command string,
	arguments []string,
	data []byte,
	identity string,
	makeCommand func(*testing.T, string, ...string) (*exec.Cmd, context.Context),
) run {
	test.Helper()
	if name == "Go" {
		return run{stdout: oracles.FullAnswers(test, command, arguments, data, identity)}
	}
	dir := numbersProduct(test, numbersInputs{
		Name:      name + " oracle answers",
		Files:     []string{"testdata/library.mjs"},
		Flags:     []string{identity, fmt.Sprintf("input-sha256=%x", sha256.Sum256(data))},
		Toolchain: build_cache.Tool("node", "--version"),
	}, func(dir string) error {
		path := filepath.Join(dir, "input.txt")
		if writeError := os.WriteFile(path, data, 0o644); writeError != nil {
			return writeError
		}
		// Read through child_guard.Capture for numbersExecute's reason: a WaitDelay could fail a run that had
		// finished. A run made by numbersCommand ends at its 90 s deadline; one made by numbersSetupCommand has
		// none, and the unit's own ceiling bounds it.
		osCommand, commandContext := makeCommand(test, command, append(append([]string{}, arguments...), path)...)
		stdout, stderr, captureError := child_guard.Capture(commandContext, osCommand)
		if captureError != nil {
			return fmt.Errorf("%s oracle: %w; %s", name, captureError, stderr)
		}
		if len(stderr) != 0 {
			return fmt.Errorf("%s oracle: %s", name, stderr)
		}
		return os.WriteFile(filepath.Join(dir, "answers.txt"), stdout, 0o644)
	})
	answer, readError := os.ReadFile(filepath.Join(dir, "answers.txt"))
	if readError != nil {
		test.Fatal(readError)
	}
	return run{stdout: answer}
}

func numbersOracleIdentity(test *testing.T, path string) string { return oracles.Identity(test, path) }
