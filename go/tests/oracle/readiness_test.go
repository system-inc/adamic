package oracle

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"path/filepath"
	"reflect"
	"testing"
)

func init() {
	for _, name := range []string{
		"initialized",
		"uninitialized",
		"uninitialized_field",
		"uninitialized_capture",
		"uninitialized_exception",
		"uninitialized_loop",
		"uninitialized_default",
		"uninitialized_const",
		"weak",
		"definite",
		"definite_local",
		"definite_field",
		"static_initialized",
		"static_uninitialized",
		"uninitialized_optional",
		"uninitialized_spread",
		"literal_return",
		"literal_assignment",
		"literal_statement",
		"uninitialized_iteration",
		"uninitialized_catch",
		"uninitialized_interface",
		"uninitialized_append",
		"uninitialized_map_entry",
		"lazy_initialized",
		"lazy_read",
		"lazy_field",
		"lazy_static",
		"lazy_default",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"go/tests/oracle/testdata/non_null_" + name + ".ts", true, name != "initialized" &&
			name != "definite" &&
			name != "static_initialized" &&
			name != "uninitialized_optional"})
	}
}

// These expected outcomes are independent of both emitters, so a shared lowering mistake
// cannot turn a green native-versus-JavaScript comparison into a false proof.
type readinessProbe struct{ name, fixture, stdout, stderr string }

func TestReadinessMutantReplaceUnsetCheckWithZero(test *testing.T) {
	test.Parallel()
	assertReadinessMutant(test, readinessProbe{
		"replace-unset-check-with-zero",
		"uninitialized",
		"before\n",
		"placeholder 'value' is unset at use as T via value",
	})
}

func TestReadinessMutantEraseWithoutProof(test *testing.T) {
	test.Parallel()
	assertReadinessMutant(test, readinessProbe{
		"erase-without-proof",
		"uninitialized_loop",
		"",
		"placeholder 'value' is unset at use as T via value",
	})
}

func TestReadinessMutantInitializeToZero(test *testing.T) {
	test.Parallel()
	assertReadinessMutant(test, readinessProbe{
		"initialize-to-zero",
		"uninitialized",
		"before\n",
		"placeholder 'value' is unset at use as T via value",
	})
}

func TestReadinessMutantMissCapturedRead(test *testing.T) {
	test.Parallel()
	assertReadinessMutant(test, readinessProbe{
		"miss-captured-read",
		"uninitialized_capture",
		"before\n",
		"placeholder 'value' is unset at use as T via value",
	})
}

func TestReadinessMutantMissExceptionPath(test *testing.T) {
	test.Parallel()
	assertReadinessMutant(test, readinessProbe{
		"miss-exception-path",
		"uninitialized_exception",
		"caught\n",
		"placeholder 'value' is unset at use as T via value",
	})
}

func TestReadinessMutantReplaceMissingAssertionWithEmpty(test *testing.T) {
	test.Parallel()
	assertReadinessMutant(test, readinessProbe{
		"replace-missing-assertion-with-empty",
		"lazy_read",
		"",
		"non-null assertion failed: textInitial! is null or undefined",
	})
}

func TestReadinessMutantWeakGenericMessage(test *testing.T) {
	test.Parallel()
	assertReadinessMutant(test, readinessProbe{
		"weak-generic-message",
		"weak",
		"before\n",
		"non-null assertion failed: holder.value! is null or undefined",
	})
}

func assertReadinessMutant(test *testing.T, probe readinessProbe) {
	test.Helper()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/non_null_"+probe.fixture+".ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if probe.fixture == "lazy_read" || probe.fixture == "weak" {
		expression := "textInitial!"
		if probe.fixture == "weak" {
			expression = "holder.value!"
		}
		assertMigratedNonNullCheck(test, path, expression, probe.stdout, true)
		return
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	want := run{stdout: []byte(probe.stdout), stderr: []byte("adamic: panic: " + probe.stderr + "\n"), exitCode: 70}
	baseline, _ := nativelyUncached(test, program)
	if difference := disagreement(want, baseline); difference != "" {
		test.Fatal(difference)
	}
	if difference := disagreement(want, onSliceJavaScript(test, program)); difference != "" {
		test.Fatal(difference)
	}
	changes := 0
	program.Main = mutateReadiness(program.Main, func(node ir.Node) ir.Node {
		switch visited := node.(type) {
		case ir.Coalesce:
			if probe.name == "replace-missing-assertion-with-empty" &&
				visited.Panic != nil &&
				visited.Value.Type() == ir.String {
				index := len(program.Strings)
				program.Strings = append(program.Strings, "")
				changes++
				visited.Panic = nil
				visited.Fallback = ir.StringConstant{Index: index}
				return visited
			}
			if probe.name != "initialize-to-zero" && probe.name != "weak-generic-message" && visited.Panic != nil {
				changes++
				if visited.Value.Type() == ir.Union {
					visited.Panic = nil
					visited.Fallback = ir.Box{Value: ir.NumberConstant{}}
					return visited
				}
				if visited.Value.Type().IsMaybe() {
					return ir.Unwrap{Value: visited.Value, Proven: true}
				}
				return visited.Value
			}
		case ir.Read:
			if probe.name != "initialize-to-zero" && probe.name != "weak-generic-message" && visited.Readiness != "" {
				visited.Readiness = ""
				changes++
				return visited
			}
		case ir.Declare:
			if probe.name == "initialize-to-zero" && visited.Uninitialized {
				visited.Uninitialized = false
				if program.Locals[visited.Local].Type == ir.Union {
					visited.Value = ir.Box{Value: ir.NumberConstant{}}
				}
				if program.Locals[visited.Local].Type.IsMaybe() {
					visited.Value = ir.MaybeOf{Value: ir.NumberConstant{}, Of: program.Locals[visited.Local].Type}
				}
				changes++
				return visited
			}
		case ir.WeakTarget:
			if probe.name == "weak-generic-message" && !visited.Present {
				visited.Present = true
				changes++
				return visited
			}
		default:
			// Every other node is no readiness check these mutants plant in, so it stays as it is.
		}
		return node
	})
	for index := range program.Functions {
		program.Functions[index].Body = mutateReadiness(program.Functions[index].Body, func(node ir.Node) ir.Node {
			switch visited := node.(type) {
			case ir.Coalesce:
				if probe.name == "replace-missing-assertion-with-empty" &&
					visited.Panic != nil &&
					visited.Value.Type() == ir.String {
					index := len(program.Strings)
					program.Strings = append(program.Strings, "")
					changes++
					visited.Panic = nil
					visited.Fallback = ir.StringConstant{Index: index}
					return visited
				}
				if probe.name != "initialize-to-zero" && probe.name != "weak-generic-message" && visited.Panic != nil {
					changes++
					if visited.Value.Type() == ir.Union {
						visited.Panic = nil
						visited.Fallback = ir.Box{Value: ir.NumberConstant{}}
						return visited
					}
					if visited.Value.Type().IsMaybe() {
						return ir.Unwrap{Value: visited.Value, Proven: true}
					}
					return visited.Value
				}
			case ir.Read:
				if probe.name != "initialize-to-zero" &&
					probe.name != "weak-generic-message" &&
					visited.Readiness != "" {
					visited.Readiness = ""
					changes++
					return visited
				}
			case ir.Declare:
				if probe.name == "initialize-to-zero" && visited.Uninitialized {
					visited.Uninitialized = false
					if program.Locals[visited.Local].Type == ir.Union {
						visited.Value = ir.Box{Value: ir.NumberConstant{}}
					}
					if program.Locals[visited.Local].Type.IsMaybe() {
						visited.Value = ir.MaybeOf{Value: ir.NumberConstant{}, Of: program.Locals[visited.Local].Type}
					}
					changes++
					return visited
				}
			default:
				// Every other node is no readiness check these mutants plant in, so it stays as it is.
			}
			return node
		})
	}
	if changes == 0 {
		test.Fatal("mutant changed nothing")
	}
	mutant, _ := nativelyUncached(test, program)
	if disagreement(want, mutant) == "" {
		test.Fatal("mutant escaped pinned assertion")
	}
	if mutant.exitCode != 0 && mutant.exitCode != 70 {
		test.Fatalf("mutant caught only by a crash: exit %d stderr %s", mutant.exitCode, mutant.stderr)
	}
	test.Logf("caught by pinned output: exit %d stdout %q stderr %q", mutant.exitCode, mutant.stdout, mutant.stderr)
}

func TestUninitializedIsNotNullishMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/non_null_initialized.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	want := onSliceNode(test, path)
	baseline, _ := nativelyUncached(test, program)
	if difference := disagreement(want, baseline); difference != "" {
		test.Fatal(difference)
	}
	message := len(program.Strings)
	program.Strings = append(program.Strings, "non-null assertion failed: undefined! is null or undefined")
	changes := 0
	for index := range program.Functions {
		program.Functions[index].Body = mutateReadiness(program.Functions[index].Body, func(node ir.Node) ir.Node {
			if declaration, ok := node.(ir.Declare); ok &&
				declaration.Uninitialized &&
				program.Locals[declaration.Local].Placeholder != "" &&
				program.Locals[declaration.Local].Type == ir.Union &&
				changes == 0 {
				declaration.Uninitialized = false
				declaration.Value = fitMutantNumber(ir.Coalesce{
					Value: ir.MaybeOf{Of: ir.MaybeNumber},
					Panic: ir.StringConstant{Index: message},
					Of:    ir.Number,
				}, program.Locals[declaration.Local].Type)
				changes++
				return declaration
			}
			return node
		})
	}
	if changes != 1 {
		test.Fatal("ordinary-nullish mutant did not replace one initializer")
	}
	mutant, _ := nativelyUncached(test, program)
	if mutant.exitCode != 70 || disagreement(want, mutant) == "" {
		test.Fatalf("ordinary-nullish mutant escaped Node: %#v", mutant)
	}
	test.Logf("ordinary-nullish initializer mutant caught by Node output: %s", mutant.stderr)
}

func mutateReadiness(statements []ir.Statement, mutate func(ir.Node) ir.Node) []ir.Statement {
	var transform func(reflect.Value) reflect.Value
	transform = func(value reflect.Value) reflect.Value {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() {
				return value
			}
			mapped := transform(value.Elem())
			held, isNode := mapped.Interface().(ir.Node)
			if !isNode {
				// Invariant: the IR's only interfaces are ir.Expression and ir.Statement, and what either holds
				// is an ir.Node.
				panic(fmt.Sprintf("mutateReadiness: an interface in the IR holds a %T", mapped.Interface()))
			}
			result := reflect.New(value.Type()).Elem()
			result.Set(reflect.ValueOf(mutate(held)))
			return result
		case reflect.Struct:
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.NumField(); index++ {
				result.Field(index).Set(transform(value.Field(index)))
			}
			return result
		case reflect.Slice:
			if value.IsNil() {
				return value
			}
			result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(transform(value.Index(index)))
			}
			return result
		}
		return value
	}
	transformed := transform(reflect.ValueOf(statements)).Interface()
	mutated, isStatements := transformed.([]ir.Statement)
	if !isStatements {
		// Invariant: transform makes each value it rebuilds with the type it was given, so the statements come back
		// as a []ir.Statement.
		panic(fmt.Sprintf("mutateReadiness's transform returned %T for a []ir.Statement", transformed))
	}
	return mutated
}

// Native Weak lifetime is already ruled to differ from Node's tracing collector.
// Pin both observations, including this assertion's expression-specific native diagnostic.
// Ruling: Adamic.md#memory.weak.
func TestNonNullWeakFreedNamesExpression(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/non_null_weak_freed.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	node := run{stdout: []byte("before\nlivelive\n")}
	for _, got := range []run{onSliceNode(test, path), onSliceJavaScript(test, program)} {
		if difference := disagreement(node, got); difference != "" {
			test.Fatal(difference)
		}
	}
	want := run{stdout: []byte("before\n"), stderr: []byte(
		"adamic: panic: non-null assertion failed at " + path + ":13:17: holder.value! is null or undefined\n",
	), exitCode: 70}
	actual, _ := nativelyUncached(test, program)
	if difference := disagreement(want, actual); difference != "" {
		test.Fatal(difference)
	}
	changes := 0
	program.Main = mutateReadiness(program.Main, func(node ir.Node) ir.Node {
		if target, ok := node.(ir.WeakTarget); ok && !target.Present {
			target.Present = true
			changes++
			return target
		}
		return node
	})
	if changes == 0 {
		test.Fatal("Weak diagnostic mutant changed nothing")
	}
	mutant, _ := nativelyUncached(test, program)
	if mutant.exitCode != 70 || disagreement(want, mutant) == "" {
		test.Fatal("freed Weak diagnostic mutant escaped pinned output")
	}
	test.Logf("freed Weak diagnostic mutant caught: %s", mutant.stderr)
}

// Non-literal assertions are checked at initialization, even if a later write would replace them.
func TestNonliteralInitializerCannotSkipCheck(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/non_null_lazy_initialized.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	assertMigratedNonNullCheck(test, path, "textInitial!", "", true)
}

func fitMutantNumber(value ir.Expression, of ir.Type) ir.Expression {
	if of == ir.Union {
		return ir.Box{Value: value}
	}
	if of.IsMaybe() {
		return ir.MaybeOf{Value: value, Of: of}
	}
	return value
}
