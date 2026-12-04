package lint

import (
	"bytes"
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/stage1/cohere/lint/registry"
)

const testOwnedWitnessesShards = 16

type ownedWitnessCase struct {
	id, row    string
	descriptor registry.Descriptor
}

func ownedWitnessCases(test *testing.T, directory string) []ownedWitnessCase {
	test.Helper()
	var cases []ownedWitnessCase
	for _, descriptor := range prepareRegistry(test, directory) {
		paths, witnessesError := registry.Witnesses(filepath.Join(directory, "rules", descriptor.Slug))
		if witnessesError != nil {
			test.Fatal(witnessesError)
		}
		rows := ownedWitnessRows(test, directory, descriptor)
		if len(paths) != len(rows) {
			test.Fatalf("%s: %d paths, %d rows", descriptor.Slug, len(paths), len(rows))
		}
		for index, row := range rows {
			relative, relativePathError := filepath.Rel(directory, paths[index])
			if relativePathError != nil {
				test.Fatal(relativePathError)
			}
			cases = append(cases, ownedWitnessCase{filepath.ToSlash(relative), row, descriptor})
		}
	}
	return cases
}

// Validate the entire plan before applying a box selector: every original identity
// must occur exactly once, including on boxes which execute only part of the plan.
func planOwnedWitnesses(cases []ownedWitnessCase, count int) ([][]ownedWitnessCase, error) {
	if count < 1 || len(cases) == 0 {
		return nil, fmt.Errorf("%d witnesses cannot fill %d shards", len(cases), count)
	}
	original := make(map[string]bool, len(cases))
	plan := make([][]ownedWitnessCase, count)
	for _, witness := range cases {
		if original[witness.id] {
			return nil, fmt.Errorf("repeated unsplit witness %s", witness.id)
		}
		original[witness.id] = true
		shard := ownedWitnessShard(witness.id, count)
		plan[shard] = append(plan[shard], witness)
	}
	if checkOwnedWitnessUnionError := checkOwnedWitnessUnion(cases, plan); checkOwnedWitnessUnionError != nil {
		return nil, checkOwnedWitnessUnionError
	}
	return plan, nil
}

// The repository corpus is live. Hash its repository-relative path and mode,
// so adding or reordering witnesses never moves an existing case.
func ownedWitnessShard(id string, count int) int {
	hash64 := fnv.New64a()
	_, _ = hash64.Write([]byte("stage1/cohere/lint/" + id + "\x00all"))
	return int(hash64.Sum64() % uint64(count))
}

func TestOwnedWitnessesAssignmentStable(test *testing.T) {
	test.Parallel()
	cases := ownedWitnessCases(test, ".")
	original, planOwnedWitnessesError := planOwnedWitnesses(cases, testOwnedWitnessesShards)
	if planOwnedWitnessesError != nil {
		test.Fatal(planOwnedWitnessesError)
	}
	assignments := make(map[string]int)
	for shard, group := range original {
		for _, witness := range group {
			assignments[witness.id] = shard
		}
	}
	grown := append([]ownedWitnessCase{{id: "rules/new-rule/witness/new.ts"}}, cases...)
	for front, back := 0, len(grown)-1; front < back; front, back = front+1, back-1 {
		grown[front], grown[back] = grown[back], grown[front]
	}
	plan, planOwnedWitnessesError := planOwnedWitnesses(grown, testOwnedWitnessesShards)
	if planOwnedWitnessesError != nil {
		test.Fatal(planOwnedWitnessesError)
	}
	for shard, group := range plan {
		for _, witness := range group {
			if previous, exists := assignments[witness.id]; exists && previous != shard {
				test.Fatalf("%s moved from shard-%03d to shard-%03d", witness.id, previous, shard)
			}
		}
	}
	if _, planOwnedWitnessesError := planOwnedWitnesses(nil, testOwnedWitnessesShards); planOwnedWitnessesError == nil {
		test.Fatal("empty repository corpus survived")
	}
}

func checkOwnedWitnessUnion(cases []ownedWitnessCase, plan [][]ownedWitnessCase) error {
	want := make(map[string]bool, len(cases))
	for _, witness := range cases {
		if want[witness.id] {
			return fmt.Errorf("repeated unsplit witness %s", witness.id)
		}
		want[witness.id] = true
	}
	seen := make(map[string]bool, len(cases))
	total := 0
	for _, group := range plan {
		for _, witness := range group {
			total++
			if !want[witness.id] {
				return fmt.Errorf("unexpected witness %s", witness.id)
			}
			if seen[witness.id] {
				return fmt.Errorf("repeated witness %s", witness.id)
			}
			seen[witness.id] = true
		}
	}
	if total != len(cases) {
		return fmt.Errorf("union has %d witnesses, want %d", total, len(cases))
	}
	for id := range want {
		if !seen[id] {
			return fmt.Errorf("missing witness %s", id)
		}
	}
	return nil
}

var ownedWitnessShared struct {
	sync.Once
	oracle, binary, module string
}

// The repository corpus is live; stable path + mode hashing keeps assignments
// fixed as it grows. ADAMIC_TEST_SHARD=i/n selects shard indices modulo n;
// unset runs all. Each top-level shard is independently discoverable by go test -list.
func ownedWitnessUnit(test *testing.T, shard int) {
	test.Helper()
	if text := os.Getenv("ADAMIC_TEST_SHARD"); text != "" {
		parts := strings.Split(text, "/")
		if len(parts) != 2 {
			test.Fatal("ADAMIC_TEST_SHARD must be i/n")
		}
		index, e1 := strconv.Atoi(parts[0])
		count, e2 := strconv.Atoi(parts[1])
		if e1 != nil || e2 != nil || count < 1 || index < 0 || index >= count {
			test.Fatal("invalid ADAMIC_TEST_SHARD")
		}
		if shard%count != index {
			test.Skip("assigned to another box")
		}
	}
	directory, absolutePathError := filepath.Abs(".")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	cases := ownedWitnessCases(test, directory)
	plan, planOwnedWitnessesError := planOwnedWitnesses(cases, testOwnedWitnessesShards)
	if planOwnedWitnessesError != nil {
		test.Fatal(planOwnedWitnessesError)
	}
	if os.Getenv("ADAMIC_OWNED_WITNESS_PROBE") == "1" {
		for _, witness := range plan[shard] {
			want := []byte("case 0\n")
			got := want
			if witness.id == cases[0].id {
				got = []byte("case 0\nplanted disagreement\n")
			}
			if ownedWitnessAgreementError := ownedWitnessAgreement(
				witness.id,
				"native",
				got,
				want,
			); ownedWitnessAgreementError != nil {
				test.Fatal(ownedWitnessAgreementError)
			}
		}
		return
	}
	// A shard selected alone prepares the shared inputs itself, before its own deadline starts.
	ownedWitnessSetup(test)
	oracle, binary, module := ownedWitnessShared.oracle, ownedWitnessShared.binary, ownedWitnessShared.module
	timeoutContext, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	started := time.Now()
	defer func() {
		test.Logf("case wall=%s; shard=%03d witnesses=%d", time.Since(started), shard, len(plan[shard]))
	}()
	var rows []string
	for _, witness := range plan[shard] {
		path := strings.SplitN(witness.row, "\t", 2)[0]
		pair := ownedWitnessRecoveryRows(test, timeoutContext, oracle, []string{witness.row, path + "\tall"})
		answer := ownedWitnessExecute(test, timeoutContext, oracle, "--manifest", manifest(test, pair[:1]), "--count")
		// A rule in `GAPS.md` 6 is the one exception: Go judges it only with a type checker, which neither side has,
		// so its witness reports nothing until #45rq89s, and once it reports, the gap has closed.
		silent := string(answer.output) == "0\n"
		if silent && !typedRuleGapWitnesses[witness.descriptor.Name] {
			test.Fatalf("%s witness reports no findings", witness.descriptor.Name)
		}
		if !silent && typedRuleGapWitnesses[witness.descriptor.Name] {
			test.Fatalf("%s witness reports findings now: close GAPS.md 6 and remove it from typedRuleGapWitnesses",
				witness.descriptor.Name)
		}
		rows = append(rows, pair...)
	}
	if len(rows) == 0 {
		return
	}
	path := manifest(test, rows)
	want := ownedWitnessExecute(test, timeoutContext, oracle, "--manifest", path)
	for _, side := range []struct {
		name string
		run  execution
	}{
		{"Node", ownedWitnessExecute(
			test,
			timeoutContext,
			"node",
			"--disable-warning=ExperimentalWarning",
			filepath.Join(repository, "oracle/node.mjs"),
			filepath.Join(directory, "main.ts"),
			"--manifest",
			path,
		)},
		{"emitted JavaScript", ownedWitnessExecute(
			test,
			timeoutContext,
			"node",
			"--disable-warning=ExperimentalWarning",
			filepath.Join(repository, "oracle/node.mjs"),
			module,
			"--manifest",
			path,
		)},
		{"native", ownedWitnessExecute(test, timeoutContext, binary, "--manifest", path)},
	} {
		if ownedWitnessAgreementError := ownedWitnessAgreement(
			fmt.Sprintf("shard-%03d", shard),
			side.name,
			side.run.output,
			want.output,
		); ownedWitnessAgreementError != nil {
			test.Fatal(ownedWitnessAgreementError)
		}
	}
}

func ownedWitnessSetup(test *testing.T) {
	test.Helper()
	ownedWitnessShared.Do(func() {
		// No deadline of its own: setup is the build phase's to make fast, and Loom's 90 s kill still covers
		// the unit (@system_adamic's ruling). A shard's clock starts only after this returns.
		started := time.Now()
		directory, absolutePathError := filepath.Abs(".")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		oracle := lintGoOracleProduct(test)
		binary, module := ownedWitnessProducts(test, directory)
		ownedWitnessShared.oracle, ownedWitnessShared.binary, ownedWitnessShared.module = oracle, binary, module
		test.Logf("shared setup=%s", time.Since(started))
	})
	if ownedWitnessShared.oracle == "" {
		test.Fatal("owned witness setup failed earlier in this process")
	}
}

func ownedWitnessExecute(test *testing.T, callerContext context.Context, name string, arguments ...string) execution {
	test.Helper()
	command := lintCommand(callerContext, "", name, arguments...)
	output, temporaryFileError := os.CreateTemp(test.TempDir(), "stdout-")
	if temporaryFileError != nil {
		test.Fatal(temporaryFileError)
	}
	// Ignored: the command writes through its own descriptor and its bytes are read back by name below, so this
	// handle, which never writes, loses nothing when its close fails.
	defer output.Close()
	command.Stdout = output
	var stderr bytes.Buffer
	command.Stderr = &stderr
	started := time.Now()
	runError := command.Run()
	if callerContext.Err() != nil {
		test.Fatalf("cooked: shard exceeded 90s: %v", callerContext.Err())
	}
	if runError != nil || len(commandDiagnostics(name, stderr.Bytes())) != 0 {
		test.Fatalf("%s %v: %v\n%s", name, arguments, runError, &stderr)
	}
	data, readError := os.ReadFile(output.Name())
	if readError != nil {
		test.Fatal(readError)
	}
	return execution{data, time.Since(started)}
}

func ownedWitnessRecoveryRows(test *testing.T, callerContext context.Context, oracle string, rows []string) []string {
	test.Helper()
	if len(rows) == 0 {
		return rows
	}
	answer := ownedWitnessExecute(test, callerContext, oracle, "--manifest", manifest(test, rows), "--diagnostics")
	flags := strings.Fields(string(answer.output))
	if len(flags) != len(rows) {
		test.Fatalf("diagnostics answered %d rows of %d", len(flags), len(rows))
	}
	result := append([]string(nil), rows...)
	for index, row := range rows {
		if flags[index] != "1" {
			continue
		}
		fields := strings.Split(row, "\t")
		for len(fields) < 7 {
			fields = append(fields, "")
		}
		if fields[6] == "" {
			fields[6] = "recovery"
		}
		result[index] = strings.Join(fields, "\t")
	}
	return result
}

func ownedWitnessAgreement(id, side string, got, want []byte) error {
	if diff := difference(got, want); diff != "" {
		return fmt.Errorf("%s %s: %s", id, side, diff)
	}
	return nil
}

func TestOwnedWitnessesUnion(test *testing.T) {
	test.Parallel()
	cases := ownedWitnessCases(test, ".")
	plan, planOwnedWitnessesError := planOwnedWitnesses(cases, testOwnedWitnessesShards)
	if planOwnedWitnessesError != nil {
		test.Fatal(planOwnedWitnessesError)
	}
	if len(plan) != testOwnedWitnessesShards {
		test.Fatalf("enumerated %d shards, want %d", len(plan), testOwnedWitnessesShards)
	}
	missing := append([][]ownedWitnessCase(nil), plan...)
	for shard, group := range missing {
		if len(group) > 0 {
			missing[shard] = group[1:]
			break
		}
	}
	if checkOwnedWitnessUnion(cases, missing) == nil {
		test.Fatal("missing witness survived")
	}
	repeated := append([][]ownedWitnessCase(nil), plan...)
	repeated[0] = append(append([]ownedWitnessCase(nil), repeated[0]...), cases[0])
	if checkOwnedWitnessUnion(cases, repeated) == nil {
		test.Fatal("repeated witness survived")
	}
	test.Logf("live union=%d witnesses/%d manifest cases", len(cases), 2*len(cases))
}

func TestOwnedWitnessesPlantedDisagreement(test *testing.T) {
	test.Parallel()
	binary, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	timeoutContext, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cases := ownedWitnessCases(test, ".")
	want := fmt.Sprintf("TestOwnedWitnesses_%03d", ownedWitnessShard(cases[0].id, testOwnedWitnessesShards))
	command := exec.CommandContext(timeoutContext, binary, "-test.run=^"+want+"$", "-test.timeout=90s", "-test.v")
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if killError == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return killError
	}
	command.Env = append(os.Environ(), "ADAMIC_OWNED_WITNESS_PROBE=1", "ADAMIC_TEST_SHARD=")
	// Read through child_guard.Capture, to its end with no WaitDelay deciding when: exec's copying under a one-second
	// WaitDelay reported exec.ErrWaitDelay whenever the reads hadn't reached EOF a second after the child exited, an
	// error that reads as the child's failure here whatever it exited with, beside output cut short (#n3gk22h's shape).
	stdout, stderr, captureError := child_guard.Capture(timeoutContext, command)
	output := append(stdout, stderr...)
	if captureError == nil {
		test.Fatal("planted disagreement survived")
	}
	failures := 0
	for _, line := range strings.Split(string(output), "\n") {
		if strings.Contains(line, "--- FAIL: TestOwnedWitnesses_") {
			failures++
			if !strings.Contains(line, want+" ") {
				test.Fatalf("wrong shard caught disagreement: %s", line)
			}
		}
	}
	if failures != 1 || !bytes.Contains(output, []byte("planted disagreement")) {
		test.Fatalf("want exactly %s to fail: %s", want, output)
	}
	test.Logf("planted native disagreement caught only by %s", want)
}

func TestOwnedWitnesses_000(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 0)
}
func TestOwnedWitnesses_001(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 1)
}
func TestOwnedWitnesses_002(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 2)
}
func TestOwnedWitnesses_003(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 3)
}
func TestOwnedWitnesses_004(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 4)
}
func TestOwnedWitnesses_005(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 5)
}
func TestOwnedWitnesses_006(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 6)
}
func TestOwnedWitnesses_007(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 7)
}
func TestOwnedWitnesses_008(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 8)
}
func TestOwnedWitnesses_009(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 9)
}
func TestOwnedWitnesses_010(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 10)
}
func TestOwnedWitnesses_011(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 11)
}
func TestOwnedWitnesses_012(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 12)
}
func TestOwnedWitnesses_013(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 13)
}
func TestOwnedWitnesses_014(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 14)
}
func TestOwnedWitnesses_015(test *testing.T) {
	test.Parallel()
	ownedWitnessUnit(test, 15)
}
