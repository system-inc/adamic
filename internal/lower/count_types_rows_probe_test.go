package lower

// A probe, never for main (#wavembw, wall 10 head 2): each program whose emitted code or stop the reach cut changed
// (J-befb7f1) is lowered at the head, run on native and the JavaScript backend beside Node, and printed as one ROW
// line: whether all three agree, and what each called key's row dropped from the whole matrix's.

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/toolchain"
)

// countTypeRowsProbeSpreadHeader is TestSpreadPackStops' header.
const countTypeRowsProbeSpreadHeader = "type A = number | string;\nconst nums: number[] = [1, 2];\nconst strs: string[] = [\"a\"];\n"

func TestCountTypeRowsProbe(t *testing.T) {
	rows := []struct{ name, path, source string }{
		{"spread-pack number after a spread, union parameter", "main.a", countTypeRowsProbeSpreadHeader + "const show = (first?: A, ...rest: A[]): void => { console.log(typeof first + \":\" + String(rest.length)); };\nshow(\"a\", \"b\");\nconst lead = (...rest: number[]): void => { console.log(String(rest.length)); };\nlead(...[], 7);\n"},
		{"spread-pack weak spread, union rest", "main.a", countTypeRowsProbeSpreadHeader + "import type { Weak } from 'adamic';\ninterface Item {\n\treadonly name: string;\n}\nconst item: Item = { name: \"a\" };\nconst weaks: Weak<Item>[] = [item];\nconst show = (...rest: unknown[]): void => { console.log(String(rest.length)); };\nshow(\"a\");\nconst keep = (...rest: Weak<Item>[]): void => { console.log(String(rest.length)); };\nkeep(...weaks);\n"},
		{"o17", "../oracle/testdata/spread_pack/o17-function-value-number-after-spread-into-layout-fixed-slot.ts", ""},
		{"loop_body_scope array_from", "../oracle/testdata/loop_body_scope/array_from.a", ""},
		{"loop_body_scope map_for_each", "../oracle/testdata/loop_body_scope/map_for_each.a", ""},
		{"loop_body_scope for_each", "../oracle/testdata/loop_body_scope/for_each.a", ""},
		{"loop_body_scope map", "../oracle/testdata/loop_body_scope/map.a", ""},
		{"loop_body_scope mapped", "../oracle/testdata/loop_body_scope/mapped.a", ""},
		{"loop_body_scope throw", "../oracle/testdata/loop_body_scope/throw.a", ""},
		{"loop_body_scope q1", "../oracle/testdata/loop_body_scope/q1.a", ""},
		{"loop_body_scope reduce", "../oracle/testdata/loop_body_scope/reduce.a", ""},
		{"loop_body_scope search", "../oracle/testdata/loop_body_scope/search.a", ""},
		{"closure_convention_nested", "../oracle/testdata/closure_convention_nested.a", ""},
		{"arguments_length_extended", "../oracle/testdata/arguments_length_extended.a", ""},
		{"array_from_undefined", "../oracle/testdata/array_from_undefined.a", ""},
		{"node_fs_directory_system", "../oracle/testdata/node_fs_directory_system.a", ""},
	}
	var whole map[int][]int
	handed := func(rows map[int][]int) { whole = rows }
	countTypeRowsProbeWhole.Store(&handed)
	defer countTypeRowsProbeWhole.Store(nil)
	for _, row := range rows {
		path := row.path
		if row.source != "" {
			path = writeAgreementSource(t, row.path, row.source)
		} else {
			absolute, err := filepath.Abs(path)
			if err != nil {
				t.Fatal(err)
			}
			path = absolute
		}
		whole = nil
		fmt.Println(countTypeRowsProbeRow(t, row.name, path, func() map[int][]int { return whole }))
	}
}

// countTypeRowsProbeRow lowers path and, if it lowers, runs it three ways.
func countTypeRowsProbeRow(t *testing.T, name, path string, whole func() map[int][]int) string {
	node := countTypeRowsProbeRun(countTypeRowsProbeNode(t, path))
	checked, err := load.Load([]string{path})
	if err != nil {
		return fmt.Sprintf("ROW %q LOAD %q node=%s", name, countTypeRowsProbeLine(err.Error()), node.line)
	}
	program, err := Lower(context.Background(), checked)
	dropped := countTypeRowsProbeDropped(program, whole())
	if err != nil {
		return fmt.Sprintf("ROW %q STOP %q node=%s dropped=%s", name, countTypeRowsProbeLine(err.Error()), node.line, dropped)
	}
	generated := filepath.Join(t.TempDir(), "generated.mjs")
	if err := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); err != nil {
		t.Fatal(err)
	}
	js := countTypeRowsProbeRun(countTypeRowsProbeNode(t, generated))
	binary := filepath.Join(t.TempDir(), "native")
	nativeRun := countTypeRowsProbeObservation{code: -1}
	if err := native.Build(native.C(program), binary, native_runtime.Options{Sanitize: true}); err != nil {
		nativeRun.line = fmt.Sprintf("BUILD %q", countTypeRowsProbeLine(err.Error()))
	} else {
		command := exec.Command(binary)
		command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
		nativeRun = countTypeRowsProbeRun(command)
	}
	verdict := "AGREE"
	if nativeRun.stdout != node.stdout || nativeRun.code != node.code || js.stdout != node.stdout || js.code != node.code {
		verdict = "DISAGREE"
	}
	return fmt.Sprintf("ROW %q LOWERS %s dropped=%s node=%s native=%s js=%s", name, verdict, dropped, node.line, nativeRun.line, js.line)
}

// countTypeRowsProbeDropped names, for each key a call in program is keyed by, the functions its whole row held and
// its row doesn't, and counts the whole rows of keys no call is keyed by.
func countTypeRowsProbeDropped(program *ir.Program, whole map[int][]int) string {
	if program == nil || whole == nil {
		return "(no whole rows)"
	}
	called := map[int]int{}
	for _, call := range countTypeCalls(program) {
		called[call.key]++
	}
	parts := []string{}
	uncalled := 0
	for _, key := range slices.Sorted(maps.Keys(whole)) {
		if called[key] == 0 {
			uncalled++
			continue
		}
		row := program.FunctionTypeTargets[key]
		lost := []string{}
		for _, function := range whole[key] {
			if !slices.Contains(row, function) {
				lost = append(lost, program.Functions[function].Name)
			}
		}
		if len(lost) > 0 {
			parts = append(parts, fmt.Sprintf("key %d (%d calls, row %d of %d): %s", key, called[key], len(row), len(whole[key]), strings.Join(lost, ",")))
		}
	}
	return fmt.Sprintf("[%s] uncalled rows dropped %d", strings.Join(parts, "; "), uncalled)
}

// countTypeRowsProbeNode is Node running path through the oracle's runner, as runAgreementNode runs it.
func countTypeRowsProbeNode(t *testing.T, path string) *exec.Cmd {
	runner, err := filepath.Abs("../../oracle/node.mjs")
	if err != nil {
		t.Fatal(err)
	}
	found, err := toolchain.Path("node")
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(found, "--disable-warning=ExperimentalWarning", runner, path)
	command.Env = toolchain.Env()
	return command
}

// countTypeRowsProbeObservation is a run's stdout and exit, and the line a row prints of it.
type countTypeRowsProbeObservation struct {
	stdout string
	code   int
	line   string
}

// countTypeRowsProbeRun runs command, bounded at 60 seconds by its context.
func countTypeRowsProbeRun(command *exec.Cmd) countTypeRowsProbeObservation {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	bounded := exec.CommandContext(ctx, command.Path, command.Args[1:]...)
	bounded.Env = command.Env
	var stdout, stderr bytes.Buffer
	bounded.Stdout, bounded.Stderr = &stdout, &stderr
	err := bounded.Run()
	if ctx.Err() != nil {
		return countTypeRowsProbeObservation{code: -1, line: "TIMEOUT"}
	}
	code := 0
	if err != nil {
		failure, ok := err.(*exec.ExitError)
		if !ok {
			return countTypeRowsProbeObservation{code: -1, line: fmt.Sprintf("RUN %q", err.Error())}
		}
		code = failure.ExitCode()
	}
	return countTypeRowsProbeObservation{stdout: stdout.String(), code: code, line: fmt.Sprintf("{exit %d out %q err %q}", code, countTypeRowsProbeLine(stdout.String()), countTypeRowsProbeLine(stderr.String()))}
}

// countTypeRowsProbeLine is text on one line, cut to 400 bytes.
func countTypeRowsProbeLine(text string) string {
	text = strings.ReplaceAll(strings.TrimSpace(text), "\n", " | ")
	if len(text) > 400 {
		return text[:400] + "..."
	}
	return text
}
