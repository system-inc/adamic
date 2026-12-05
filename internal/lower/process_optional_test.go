package lower

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

func TestProcessOptionalStdoutHandleSysInitializer(test *testing.T) {
	test.Parallel()
	source := "import 'node:process';\nconst handle = (process.stdout as any)?._handle as { setBlocking?: (value: boolean) => void; };\n"
	program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	handles := 0
	walk(program.Main, func(value any) bool {
		if call, ok := value.(ir.ProcessCall); ok && call.Operation == "handle" {
			handles++
		}
		return true
	})
	if handles != 1 {
		test.Fatalf("sys.ts initializer needs one stdout handle operation, got %d", handles)
	}
}

func TestProcessOptionalAbsentReceiverStopsByName(test *testing.T) {
	test.Parallel()
	const source = "import 'node:process';\nconst value = process.stdout.columns?.toFixed();\n"
	program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	func() {
		checked, release := program.Checker(context.Background(), file)
		defer release()
		lowering := &lowering{program: program, checker: checked}
		links := 0
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if node.Kind == ast.KindPropertyAccessExpression &&
				node.AsPropertyAccessExpression().QuestionDotToken != nil {
				links++
				receiver := node.AsPropertyAccessExpression().Expression
				declared := checked.GetTypeOfSymbol(lowering.symbol(receiver))
				if declared.Flags()&checker.TypeFlagsUnion == 0 || checked.GetNonNullableType(declared) == declared {
					test.Fatal("host axiom must leave columns optional")
				}
				if path := lowering.processPath(node); path != "" {
					test.Fatalf("absent receiver must stop processPath, got %q", path)
				}
			}
			return node.ForEachChild(visit)
		}
		file.AsNode().ForEachChild(visit)
		if links != 1 {
			test.Fatalf("want one absent-receiver optional link, got %d", links)
		}
	}() // Return the borrowed checker before Lower acquires it again.
	_, lowerError := Lower(context.Background(), program)
	var refused *NotYet
	const want = "main.ts:2:15: stage 0 can't lower a call through ?. (an optional call) yet"
	if !errors.As(lowerError, &refused) || !strings.HasSuffix(lowerError.Error(), "/"+want) {
		test.Fatalf("want absent receiver refusal %q, got %v", want, lowerError)
	}
}

func processOptionalEverywhereMutant(test *testing.T) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"process-optional-everywhere.test",
		"./internal/lower",
		nil,
		[]build_cache.Mutation{{
			File:   "internal/lower/lowering_process.go",
			Before: "func (lowering *lowering) processPathPresent(node *ast.Node, path string) bool {\n",
			After:  "func (lowering *lowering) processPathPresent(node *ast.Node, path string) bool {\n return true // mutant: every receiver is present\n",
		}},
	)
}
func TestProduct_ProcessOptionalEverywhereMutant(test *testing.T) {
	test.Parallel()
	processOptionalEverywhereMutant(test)
}
func TestProcessOptionalEverywhereMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := processOptionalEverywhereMutant(test)
	timeoutContext, cancel := context.WithTimeout(test.Context(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(
		timeoutContext,
		binary,
		"-test.run",
		"^TestProcessOptionalAbsentReceiverStopsByName$",
		"-test.count=1",
		"-test.v",
	)
	stdout, stderr, captureError := child_guard.Capture(timeoutContext, command)
	var exited *exec.ExitError
	const line = `absent receiver must stop processPath, got "process.stdout.columns.toFixed"`
	if !errors.As(captureError, &exited) || exited.ExitCode() != 1 || !strings.Contains(string(stdout), line) {
		test.Fatalf("optional-everywhere mutant: err=%v stdout=%s stderr=%s", captureError, stdout, stderr)
	}
	test.Log("TestProcessOptionalAbsentReceiverStopsByName goes red: " + line)
}

// The present host receiver is uncast process, and both reads use processPath.
func TestProcessOptionalPresentReadMatchesDot(test *testing.T) {
	test.Parallel()
	dot, lowerSourceAsError := lowerSourceAs(test, "import 'node:process';\nconst value = process.execArgv;\n", ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	optional, lowerSourceAsError := lowerSourceAs(
		test,
		"import 'node:process';\nconst value = process?.execArgv;\n",
		".ts",
	)
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	if !reflect.DeepEqual(dot.Main, optional.Main) {
		test.Fatalf("present optional read must have dot IR: dot=%#v optional=%#v", dot.Main, optional.Main)
	}
	if len(dot.Main) != 1 {
		test.Fatalf("want one declaration, got %#v", dot.Main)
	}
	declaration, ok := dot.Main[0].(ir.Declare)
	if !ok {
		test.Fatalf("want a declaration, got %#v", dot.Main[0])
	}
	call, ok := declaration.Value.(ir.ProcessCall)
	if !ok || call.Operation != "execArgv" || call.Of != ir.Array {
		test.Fatalf("want the real execArgv host read, got %#v", declaration.Value)
	}
}

func TestProcessOptionalNullableReceiverStopsByName(test *testing.T) {
	test.Parallel()
	const source = "import 'node:process';\nconst value = process.exitCode?.toString();\n"
	program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	func() {
		checked, release := program.Checker(test.Context(), file)
		defer release()
		lowering := &lowering{program: program, checker: checked}
		links := 0
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if node.Kind == ast.KindPropertyAccessExpression &&
				node.AsPropertyAccessExpression().QuestionDotToken != nil {
				links++
				symbol := lowering.symbol(node.AsPropertyAccessExpression().Expression)
				if symbol == nil ||
					nodeLibraryName(symbol) != "node:process.Process.exitCode" ||
					!implementedNodeMembers[nodeLibraryName(symbol)] {
					test.Fatal("exitCode must be the registered Node member")
				}
				if symbol.Flags()&ast.SymbolFlagsOptional != 0 {
					test.Fatal("exitCode must have no optional flag")
				}
				declared := checked.GetTypeOfSymbol(symbol)
				if declared.Flags()&checker.TypeFlagsUnion == 0 || checked.GetNonNullableType(declared) == declared {
					test.Fatal("exitCode's required declaration must remain nullable")
				}
				if path := lowering.processPath(node); path != "" {
					test.Fatalf("nullable receiver must stop processPath, got %q", path)
				}
			}
			return node.ForEachChild(visit)
		}
		file.AsNode().ForEachChild(visit)
		if links != 1 {
			test.Fatalf("want one nullable-receiver link, got %d", links)
		}
	}()
	_, lowerError := Lower(test.Context(), program)
	var refused *NotYet
	const want = "main.ts:2:15: stage 0 can't lower toString on a union of differently held members (function source text and mixed value dispatch are not represented) yet"
	if !errors.As(lowerError, &refused) || !strings.HasSuffix(lowerError.Error(), "/"+want) {
		test.Fatalf("want nullable receiver refusal %q, got %v", want, lowerError)
	}
}

// load.Load uses ExactOptionalPropertyTypes. GetTypeOfSymbol still includes the
// missing type of an optional member, and GetNonNullableType removes it. Walk
// through unregistered intermediates too, including indexed property values.
func TestProcessOptionalFlagIsRedundantForReachableMembers(test *testing.T) {
	test.Parallel()
	const source = "import 'node:process';\nconst root = process;\nconst columns = process.stdout.columns;\n"
	program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	checked, release := program.Checker(test.Context(), file)
	defer release()
	lowering := &lowering{program: program, checker: checked}
	var root *ast.Node
	var columns *ast.Symbol
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindVariableDeclaration {
			switch node.Name().Text() {
			case "root":
				root = node.AsVariableDeclaration().Initializer
			case "columns":
				columns = lowering.symbol(node.AsVariableDeclaration().Initializer)
			}
		}
		return node.ForEachChild(visit)
	}
	file.AsNode().ForEachChild(visit)
	if root == nil ||
		columns == nil ||
		nodeLibraryName(columns) != "node:tty.WriteStream.columns" ||
		columns.Flags()&ast.SymbolFlagsOptional == 0 {
		test.Fatal("the corrected columns declaration must be optional")
	}
	optional := map[*ast.Symbol]bool{}
	check := func(symbol *ast.Symbol, path string) {
		if symbol.Flags()&ast.SymbolFlagsOptional == 0 || optional[symbol] {
			return
		}
		optional[symbol] = true
		declared := checked.GetTypeOfSymbol(symbol)
		if checked.GetNonNullableType(declared) == declared {
			test.Fatalf(
				"optional member %s (%s) is already non-nullable: %s",
				path,
				nodeLibraryName(symbol),
				checked.TypeToString(declared),
			)
		}
		test.Logf("%s: declared %s is rejected by the non-nullable comparison", path, checked.TypeToString(declared))
	}
	// columns is bound by its dedicated adapter, not the implementation registry.
	// Keep it as an explicit non-vacuous host-axiom witness as well.
	check(columns, "process.stdout.columns")
	seen := map[*checker.Type]bool{}
	registered := map[string]bool{}
	var walk func(*checker.Type, string)
	walk = func(proven *checker.Type, path string) {
		nonNullable := checked.GetNonNullableType(proven)
		if seen[nonNullable] {
			return
		}
		seen[nonNullable] = true
		for _, symbol := range checked.GetPropertiesOfType(nonNullable) {
			memberPath := path + "." + symbol.Name()
			if implementedNodeMembers[nodeLibraryName(symbol)] {
				registered[nodeLibraryName(symbol)] = true
				check(symbol, memberPath)
			}
			walk(checked.GetTypeOfSymbol(symbol), memberPath)
		}
		for _, info := range checked.GetIndexInfosOfType(nonNullable) {
			walk(info.ValueType(), path+"[key]")
		}
	}
	walk(checked.GetTypeAtLocation(root), "process")
	if len(registered) == 0 || len(optional) == 0 {
		test.Fatal("the equivalence audit must check registered members and the optional columns witness")
	}
	test.Logf(
		"checked %d registered member declarations and %d optional declarations including columns",
		len(registered),
		len(optional),
	)
}

func processOptionalNullableMutant(test *testing.T) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"process-optional-nullable.test",
		"./internal/lower",
		nil,
		[]build_cache.Mutation{{
			File:   "internal/lower/lowering_process.go",
			Before: " &&\n\t\tlowering.checker.GetNonNullableType(declared) == declared",
			After:  "",
		}},
	)
}
func TestProduct_ProcessOptionalNullableMutant(test *testing.T) {
	test.Parallel()
	processOptionalNullableMutant(test)
}
func TestProcessOptionalNullableMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := processOptionalNullableMutant(test)
	for _, pin := range []struct{ name, catch string }{
		{
			"TestProcessOptionalNullableReceiverStopsByName",
			`nullable receiver must stop processPath, got "process.exitCode.toString"`,
		},
		{"TestProcessOptionalAbsentReceiverStopsByName", ""},
	} {
		timeoutContext, cancel := context.WithTimeout(test.Context(), 15*time.Second)
		command := exec.CommandContext(
			timeoutContext,
			binary,
			"-test.run",
			"^"+pin.name+"$",
			"-test.count=1",
			"-test.v",
		)
		stdout, stderr, captureError := child_guard.Capture(timeoutContext, command)
		cancel()
		if pin.catch != "" {
			var exited *exec.ExitError
			if !errors.As(captureError, &exited) ||
				exited.ExitCode() != 1 ||
				!strings.Contains(string(stdout), pin.catch) {
				test.Fatalf(
					"nullable mutant must red %s: err=%v stdout=%s stderr=%s",
					pin.name,
					captureError,
					stdout,
					stderr,
				)
			}
			test.Log(pin.name + " goes red: " + pin.catch)
		} else {
			if captureError != nil || !strings.Contains(string(stdout), "--- PASS: "+pin.name) || len(stderr) != 0 {
				test.Fatalf(
					"nullable mutant must spare %s: err=%v stdout=%s stderr=%s",
					pin.name,
					captureError,
					stdout,
					stderr,
				)
			}
			test.Log("same nullable mutant binary spares " + pin.name + ": exit 0")
		}
	}
}
