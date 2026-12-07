package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/compiler/load"
)

// The parameter renames its local so the fix must name the source member.
// Mutants and their observed failures are recorded in method-destructuring.mutants.md.
func TestMethodDestructuringFix(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, member, where string }{
		{
			"variable",
			"interface H { f(): number }\nclass C { x = 1; f(): number { return this.x; } }\nconst h: H = new C();\nconst { f } = h;\n",
			"f",
			":4:9:",
		},
		{
			"parameter",
			"interface H { readValue(): number }\nclass C { x = 1; readValue(): number { return this.x; } }\nfunction read({ readValue: detached }: H): number { return detached(); }\nconsole.log(String(read(new C())));\n",
			"readValue",
			":3:17:",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
				want := "main" +
					extension +
					probe.where +
					" Adamic 0.1 refuses a method in object destructuring; call " +
					probe.member +
					" on its receiver or wrap that call in an arrow, since destructuring would lose this; " +
					"if nothing that fills " +
					probe.member +
					" reads this, declare it as a function-typed property (" +
					probe.member +
					": (...) => T) instead of a method"
				var refused *Refused
				if !errors.As(lowerSourceAsError, &refused) || !strings.HasSuffix(lowerSourceAsError.Error(), want) {
					test.Fatalf("got %v, want the complete refusal ending %q", lowerSourceAsError, want)
				}
			})
		}
	}
}

// The named fix is sound for a function that reads no this, or a receiver call.
func TestMethodDestructuringFixesAgree(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"property",
			"type P = { f: () => number };\nconst p: P = { f: () => 1 };\nconst { f } = p;\nconsole.log(String(f()));\n",
		},
		{
			"receiver",
			"interface H { f(): number }\nclass C { x = 1; f(): number { return this.x; } }\nconst h: H = new C();\nconsole.log(String(h.f()));\n",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				lowersAndAgreesWithNodeAs(test, probe.source, extension)
			})
		}
	}
}

// A function-typed view cannot make a receiver-dependent method safe to
// detach. Keep this premise even if its present NotYet becomes a Refused.
func TestThisReadingMethodInFunctionPropertyDoesNotLower(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"declaration",
			"class C { x = 1; f(): number { return this.x; } }\nconst p: { f: () => number } = new C();\nconst { f } = p;\nconsole.log(String(f()));\n",
		},
		{
			"parameter",
			"class C { x = 1; f(): number { return this.x; } }\nfunction g({ f }: { f: () => number }): number { return f(); }\nconsole.log(String(g(new C())));\n",
		},
		{
			"read-across-call",
			"class C { x = 1; f(): number { return this.x; } }\nfunction h(p: { f: () => number }): number { const k = p.f; return k(); }\nconsole.log(String(h(new C())));\n",
		},
		{
			"literal",
			"const lit = { x: 1, f(): number { return this.x; } };\nconst p: { f: () => number } = lit;\nconst { f } = p;\nconsole.log(String(f()));\n",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
				var refused *Refused
				var later *NotYet
				if !errors.As(lowerSourceAsError, &refused) && !errors.As(lowerSourceAsError, &later) {
					test.Fatalf(
						"this-reading method behind a function-typed property must stop, got %v",
						lowerSourceAsError,
					)
				}
			})
		}
	}
}

// These rows hold the source member, location and existing fix to the original
// contract. An unrelated later refusal is a failure.
func TestMethodDestructuringProviderRefusals(test *testing.T) {
	test.Parallel()
	for _, pin := range []struct{ file, member, location string }{
		{"literal-method", "f", ":4:17"},
		{"class-method", "f", ":10:9"},
		{"function-declaration", "f", ":8:9"},
		{"function-expression", "f", ":9:9"},
		{"view", "f", ":5:17"},
		{"generic-maker", "make", ":11:9"},
		{"library-to-string-push", "toString", ":5:20"},
		{"library-push-parameter", "push", ":4:19"},
		{"sys-forward", "realpath", ":5:59"},
		{"sys-watch", "realpath", ":5:55"},
		{"write-through-view", "f", ":11:9"},
		{"object-assign", "", ":8:15"},
		{"write-variable-source", "f", ":8:9"},
		{"write-element-view", "f", ":11:9"},
	} {
		test.Run(pin.file, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join("..", "..", "internal", "oracle", "testdata", "method_destructuring", pin.file+".ts")
			source, readError := os.ReadFile(path)
			if readError != nil {
				test.Fatal(readError)
			}
			_, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
			if pin.member == "" {
				var gap *NotYet
				want := "Object.assign on a shape not proven by a plain literal or its const binding"
				if !errors.As(lowerSourceAsError, &gap) ||
					gap.What != want ||
					!strings.HasSuffix(gap.Where, "main.ts"+pin.location) {
					test.Fatalf("got %v, want %q at %s", lowerSourceAsError, want, pin.location)
				}
				return
			}
			var refused *Refused
			wantFix := "call " +
				pin.member +
				" on its receiver or wrap that call in an arrow, since destructuring would lose this; " +
				"if nothing that fills " +
				pin.member +
				" reads this, declare it as a function-typed property (" +
				pin.member +
				": (...) => T) instead of a method"
			if !errors.As(lowerSourceAsError, &refused) || refused.What != "a method in object destructuring" ||
				refused.Fix != wantFix || !strings.HasSuffix(refused.Where, "main.ts"+pin.location) {
				test.Fatalf(
					"got %v, want the method refusal for %s at %s with fix %q",
					lowerSourceAsError,
					pin.member,
					pin.location,
					wantFix,
				)
			}
		})
	}
}

func TestDestructuredMethodDirectFunction(test *testing.T) {
	test.Parallel()
	proof, entry := methodProofForTest(test, `interface Stepper { next(): number }
function* generator() { yield 1; return { next: () => 2 }; }
async function asynchronous(): Promise<Stepper> { return { next: () => 2 }; }
function plain(): Stepper { return { next: () => 2 }; }
generator();
asynchronous();
plain();`)
	statements := entry.Statements.Nodes
	for index, name := range []string{"generator", "asynchronous", "plain"} {
		callee := statements[4+index].AsExpressionStatement().Expression.AsCallExpression().Expression
		var want *ast.Node
		if name == "plain" {
			want = statements[3]
		}
		if got := proof.directFunction(callee); got != want {
			test.Errorf("directFunction(%s) = %v, want %v", name, got, want)
		}
	}
}

func TestDestructuredMethodThisParameter(test *testing.T) {
	test.Parallel()
	proof, entry := methodProofForTest(test, `interface H { f(x: number): number }
function call(this: void, h: H, spare: H): void {}
const m: H = { f(x) { return x; } };
const a: H = { f: x => x + 1 };
call(m, a);`)
	statements := entry.Statements.Nodes
	call := statements[4].AsExpressionStatement().Expression.AsCallExpression()
	if proof.value(call.Arguments.Nodes[0], "f") || !proof.value(call.Arguments.Nodes[1], "f") {
		test.Fatal("expected the method argument to fail and the arrow argument to prove detachable")
	}
	if proof.parameterArguments(statements[1].Parameters()[1], func(argument *ast.Node) bool {
		return proof.value(argument, "f")
	}) {
		test.Fatal("proved the arrow bound to spare as the provider for h")
	}
}

func methodProofForTest(test *testing.T, source string) (*destructuredMethodProof, *ast.SourceFile) {
	test.Helper()
	path := filepath.Join(test.TempDir(), "main.ts")
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	entry := program.Files()[0]
	checker, release := program.Checker(context.Background(), entry)
	test.Cleanup(release)
	lowering := &lowering{program: program, checker: checker}
	return &destructuredMethodProof{lowering, program.Files(), make(map[*ast.Node]bool)}, entry
}
