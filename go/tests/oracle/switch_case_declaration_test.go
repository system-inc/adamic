package oracle

import (
	"errors"
	"path/filepath"
	"reflect"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/lower"
	"testing"
)

func init() {
	for _, name := range []string{
		"scanner.a",
		"shared.a",
		"neighbors.a",
		"fallthrough.a",
		"dead_zone.a",
		"dead_zone_direct.a",
		"dead_zone_initializer.a",
		"dead_zone_write.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"go/tests/oracle/testdata/switch_case_declarations/" + name, true, false})
	}
}

// Ruling: Adamic.md#control.logical-assignment-comma-void.
// Ruling: Adamic.md#control.switch-case-scope.
func TestSwitchCaseDeadZoneStop(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/switch_case_declarations/dead_zone.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if truth.exitCode != 70 ||
		string(truth.stdout) != "value1\nbefore\n" ||
		string(truth.stderr) != "adamic: panic: ReferenceError: Cannot access 'value' before initialization\n" {
		test.Fatalf("Node dead-zone stop: %+v", truth)
	}
}

func TestSwitchCaseDeclarationMutants(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"unready_read", "unready_write", "no_fallthrough", "function_not_hoisted"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			fixture := map[string]string{
				"unready_read":         "dead_zone_direct.a",
				"unready_write":        "dead_zone_write.a",
				"no_fallthrough":       "fallthrough.a",
				"function_not_hoisted": "shared.a",
			}[name]
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/switch_case_declarations", fixture),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			changed := false
			if name == "unready_read" || name == "no_fallthrough" {
				mutate := func(value ir.Expression) ir.Expression {
					if read, ok := value.(ir.Read); name == "unready_read" &&
						ok &&
						read.Checked &&
						program.Locals[read.Local].Ready != 0 {
						read.Checked = false
						changed = true
						return read
					}
					if binary, ok := value.(ir.Binary); name == "no_fallthrough" &&
						ok &&
						binary.Operator == ir.LessOrEqual {
						if read, ok := binary.Left.(ir.Read); ok && program.Locals[read.Local].Name == "switch_entry" {
							binary.Operator = ir.Equal
							changed = true
							return binary
						}
					}
					return value
				}
				mutateStringExpressions(reflect.ValueOf(&program.Main).Elem(), mutate)
				mutateStringExpressions(reflect.ValueOf(&program.Functions).Elem(), mutate)
			} else {
				ready := -1
				for _, local := range program.Locals {
					if local.Name == "double" && local.Ready != 0 {
						ready = local.Ready - 1
					}
				}
				mutate := func(statement ir.Statement) ir.Statement {
					assign, ok := statement.(ir.Assign)
					if !ok {
						return statement
					}
					if name == "unready_write" && assign.Checked && program.Locals[assign.Local].Ready != 0 {
						assign.Checked = false
						changed = true
						return assign
					}
					if name == "function_not_hoisted" {
						if closure, ok := assign.Value.(ir.MakeClosure); ok &&
							program.Functions[closure.Function].Name == "double" || assign.Local == ready {
							changed = true
							return ir.Block{}
						}
					}
					return statement
				}
				mutateFallthroughStatements(reflect.ValueOf(&program.Main).Elem(), mutate)
				mutateFallthroughStatements(reflect.ValueOf(&program.Functions).Elem(), mutate)
			}
			if !changed {
				test.Fatal("mutant changed nothing")
			}
			truth := onNode(test, path)
			got, binary := natively(test, program)
			if name == "function_not_hoisted" {
				if got.exitCode != 70 || string(
					got.stderr,
				) != "adamic: panic: ReferenceError: Cannot access 'double' before initialization\n" {
					test.Fatalf("mutant failed outside its initialization guard: %+v", got)
				}
			} else {
				if got.exitCode != 0 || len(got.stderr) != 0 {
					test.Fatalf("mutant failed outside the oracle comparison: %+v", got)
				}
				if report := leaks(test, program, binary); report != "" {
					test.Fatal(report)
				}
			}
			js := onJavaScriptBackend(test, program)
			if disagreement(truth, got) == "" || disagreement(truth, js) == "" {
				test.Fatal("mutant survived the Node oracle")
			}
			test.Logf(
				"Node stdout %q exit %d; native stdout %q exit %d; JavaScript stdout %q exit %d",
				truth.stdout,
				truth.exitCode,
				got.stdout,
				got.exitCode,
				js.stdout,
				js.exitCode,
			)
		})
	}
}

// Overload signatures have no body. The existing closure convention does not lower them;
// encountering one must diagnose it before visiting a nonexistent body.
func TestSwitchCaseOverloadIsNotYet(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/switch_case_declarations/overload.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 || string(truth.stdout) != "2\n" {
		test.Fatalf("Node overload: %+v", truth)
	}
	_, loweredError := lowered(test, path)
	var notYet *lower.NotYet
	want := path + ":3:9: stage 0 can't lower a function without a body yet"
	if !errors.As(loweredError, &notYet) || loweredError.Error() != want {
		test.Fatalf("got %v; want %s", loweredError, want)
	}
}
