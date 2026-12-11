package oracle

import (
	"encoding/json"
	"errors"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const inspectorDoomedFixture = "go/tests/oracle/testdata/node_inspector_doomed.a"
const inspectorDoomedConstructorTrap = `node:inspector.Session was reached through inspector, whose require("inspector") throws on every host Adamic targets`
const inspectorDoomedPostTrap = `node:inspector.Session.post was reached through session, whose require("inspector") throws on every host Adamic targets`

func TestInspectorDoomedSourceWitnessMatchesNode(test *testing.T) {
	test.Parallel()
	data, readError := os.ReadFile(
		filepath.Join(repository, "go/tests/oracle/testdata/node_inspector_doomed.node-witness.json"),
	)
	if readError != nil {
		test.Fatal(readError)
	}
	var witness struct {
		Fixture string `json:"fixture"`
		Stdout  string `json:"stdout"`
		Stderr  string `json:"stderr"`
		Exit    int    `json:"exit_code"`
	}
	if decodeError := json.Unmarshal(data, &witness); decodeError != nil {
		test.Fatal(decodeError)
	}
	if witness.Fixture != inspectorDoomedFixture {
		test.Fatal("witness fixture mismatch")
	}
	got := onSliceNode(test, filepath.Join(repository, inspectorDoomedFixture))
	want := run{stdout: []byte(witness.Stdout), stderr: []byte(witness.Stderr), exitCode: witness.Exit}
	if why := disagreement(want, got); why != "" {
		test.Fatalf("committed Node witness: %s: %#v", why, got)
	}
}

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorDoomedRequiresThrowBeforeTrap(test *testing.T) {
	test.Parallel()
	program, loweredError := lowered(test, filepath.Join(repository, inspectorDoomedFixture))
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	want := run{stdout: []byte("ERR_INSPECTOR_NOT_AVAILABLE\n")}
	sanitized, _ := nativelyUncached(test, program)
	for name, got := range map[string]run{
		"native":     sanitized,
		"release":    releasedUncached(test, program),
		"javascript": onSliceJavaScript(test, program),
	} {
		if why := disagreement(want, got); why != "" {
			test.Fatalf(
				"inspector require must throw before a doomed use: %s: %s; exit=%d stdout=%q stderr=%q",
				name,
				why,
				got.exitCode,
				got.stdout,
				got.stderr,
			)
		}
	}
}

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorDoomedBrokenAxiomStopsLoudly(test *testing.T) {
	test.Parallel()
	program, loweredError := lowered(test, filepath.Join(repository, inspectorDoomedFixture))
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	if !slices.Contains(program.Strings, inspectorDoomedConstructorTrap) {
		test.Fatal("constructor trap text changed")
	}
	if os.Getenv("ADAMIC_INSPECTOR_AXIOM_BROKEN") != "1" {
		return
	}
	want := run{stderr: []byte("adamic: panic: " + inspectorDoomedConstructorTrap + "\n"), exitCode: 70}
	actual, _ := nativelyUncached(test, program)
	for name, got := range map[string]run{
		"native":     actual,
		"release":    releasedUncached(test, program),
		"javascript": onSliceJavaScript(test, program),
		"wasi":       onWasi(test, native.C(program)),
	} {
		if why := disagreement(want, got); why != "" {
			test.Fatalf("broken axiom %s: %s: %#v", name, why, got)
		}
	}
	test.Log("broken inspector axiom: trap exit=70 stdout=empty")
}

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorDoomedReadBehavior(test *testing.T) {
	test.Parallel()
	dropped := os.Getenv("ADAMIC_INSPECTOR_READ_DROPPED") == "1"
	for _, name := range []string{"d1", "d1-control", "hoisted", "hoisted-uncaught"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(repository, "go/compiler/lower/testdata/inspector_doomed", name+".ts")
			program, loweredError := lowered(test, path)
			if name == "d1-control" || (!dropped && name == "d1") {
				truth := onSliceNode(test, path)
				if why := disagreement(
					run{stdout: []byte("require threw\ncaught ReferenceError\n")},
					truth,
				); why != "" {
					test.Fatalf("escaped source Node: %s: %#v", why, truth)
				}
				var stop *lower.NotYet
				if !errors.As(loweredError, &stop) || stop.What != "reading session" {
					test.Fatalf("d1 must preserve its ordinary named read refusal: %v", loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want := run{stdout: []byte("early\n")}
			if dropped {
				want = run{stderr: []byte("adamic: panic: " + inspectorDoomedPostTrap + "\n"), exitCode: 70}
				if name == "d1" {
					want.stdout = []byte("require threw\n")
				}
			}
			if !dropped && name == "hoisted-uncaught" {
				want = run{
					stderr:   []byte("adamic: panic: ReferenceError: Cannot access 'session' before initialization\n"),
					exitCode: 70,
				}
			}
			if !dropped {
				truth := onSliceNode(test, path)
				if why := disagreement(want, truth); why != "" {
					test.Fatalf("Node %s: %s: %#v", name, why, truth)
				}
			}
			actual, _ := nativelyUncached(test, program)
			outcomes := map[string]run{
				"native":     actual,
				"release":    releasedUncached(test, program),
				"javascript": onSliceJavaScript(test, program),
			}
			if os.Getenv("ADAMIC_TEST_WASI") == "1" && os.Getenv("ADAMIC_ORACLE_WASI") == "1" {
				outcomes["wasi"] = onWasi(test, native.C(program))
			}
			for backend, got := range outcomes {
				if why := disagreement(want, got); why != "" {
					test.Fatalf("%s %s: %s: %#v", name, backend, why, got)
				}
			}
			if dropped {
				test.Log(name + " trap exit=70")
			}
		})
	}
}
func inspectorDoomedOracleMutant(test *testing.T, mode string) string {
	test.Helper()
	var changes []build_cache.Mutation
	switch mode {
	case "Axiom":
		changes = []build_cache.Mutation{{
			File:   "go/compiler/lower/lowering_library_node_commonjs.go",
			Before: "effects.Body = append(\n\t\t\teffects.Body,\n\t\t\tir.Evaluate{Value: ir.NodeFsFile{Operation: \"host_inspector_unavailable\", Of: ir.Number}},\n\t\t)",
			After:  "// mutant: the no-inspector require returns its placeholder",
		}}
	case "ReadDropOracle":
		changes = []build_cache.Mutation{{
			File:   "go/compiler/lower/lowering_inspector_doomed.go",
			Before: "read, expressionError := lowering.expression(root)",
			After:  "_, expressionError := ir.Expression(nil), error(nil)",
		}, {File: "go/compiler/lower/lowering_inspector_doomed.go", Before: "ir.Evaluate{Value: read}, ", After: ""}}
	default:
		test.Fatal(mode)
	}
	return build_cache.GoTestMutated(test, "", "inspector-doomed-"+mode+".test", "./go/tests/oracle", nil, changes)
}
func TestProduct_InspectorDoomedAxiomMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedOracleMutant(test, "Axiom")
}
func TestProduct_InspectorDoomedReadDropOracleMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedOracleMutant(test, "ReadDropOracle")
}
func inspectorDoomedOracleChild(test *testing.T, binary, pin string, environment []string) (string, error) {
	test.Helper()
	command := exec.CommandContext(test.Context(), binary, "-test.run", "^"+pin+"$", "-test.count=1", "-test.v")
	command.Env = append(os.Environ(), environment...)
	stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	if len(stderr) != 0 {
		test.Logf("child stderr: %s", stderr)
	}
	return string(stdout), captureError
}
func TestInspectorDoomedAxiomMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := inspectorDoomedOracleMutant(test, "Axiom")
	out, inspectorDoomedOracleChildError := inspectorDoomedOracleChild(
		test,
		binary,
		"TestInspectorDoomedRequiresThrowBeforeTrap",
		nil,
	)
	var exited *exec.ExitError
	const line = "inspector require must throw before a doomed use"
	if !errors.As(inspectorDoomedOracleChildError, &exited) || exited.ExitCode() != 1 || !strings.Contains(out, line) {
		test.Fatalf("broken axiom not caught: %v %s", inspectorDoomedOracleChildError, out)
	}
	test.Log("TestInspectorDoomedRequiresThrowBeforeTrap goes red: " + line)
	out, inspectorDoomedOracleChildError = inspectorDoomedOracleChild(
		test,
		binary,
		"TestInspectorDoomedBrokenAxiomStopsLoudly",
		[]string{"ADAMIC_INSPECTOR_AXIOM_BROKEN=1", "ADAMIC_TEST_WASI=1", "ADAMIC_ORACLE_WASI=1"},
	)
	if inspectorDoomedOracleChildError != nil || !strings.Contains(out, "trap exit=70 stdout=empty") {
		test.Fatalf("broken axiom must reach exact trap: %v %s", inspectorDoomedOracleChildError, out)
	}
	test.Log(out)
}
func TestInspectorDoomedReadDropOracleMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := inspectorDoomedOracleMutant(test, "ReadDropOracle")
	out, inspectorDoomedOracleChildError := inspectorDoomedOracleChild(
		test,
		binary,
		"TestInspectorDoomedReadBehavior",
		[]string{"ADAMIC_INSPECTOR_READ_DROPPED=1", "ADAMIC_TEST_WASI=1", "ADAMIC_ORACLE_WASI=1"},
	)
	if inspectorDoomedOracleChildError != nil ||
		!strings.Contains(out, "d1 trap exit=70") ||
		!strings.Contains(out, "hoisted trap exit=70") {
		test.Fatalf("dropping read must reach both exact traps: %v %s", inspectorDoomedOracleChildError, out)
	}
	test.Log(out)
}
