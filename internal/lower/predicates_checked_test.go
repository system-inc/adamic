package lower

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// The .a witnesses are also source Node inputs. A temporary .ts copy explicitly
// opts into checked admission; the identical .a lying bodies remain refused. false's
// empty branches read nothing, so its lying false side is unobservable and it agrees
// with Node; false_read's else reads the value, so its false side stops (#39wtqdj).
func TestCheckedPredicateBranches(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct{ name, nodeOut, checkedOut, branch string }{
		{"true", "claimed\n", "", "true"},
		{"false", "continued\n", "", ""},
		{"false_read", "number\ncontinued\n", "", "false"},
		{"asserts", "called\nasserted\n", "called\n", "asserts"},
		{"valid", "argument\ncalled\nnumber\nargument\ncalled\nstring\n", "", ""},
	} {
		t.Run(probe.name, func(t *testing.T) {
			path, err := filepath.Abs("testdata/predicates_checked/" + probe.name + ".a")
			if err != nil {
				t.Fatal(err)
			}
			runner, err := filepath.Abs("../../oracle/node.mjs")
			if err != nil {
				t.Fatal(err)
			}
			run := func(command *exec.Cmd, stdout, stderr string, code int) {
				t.Helper()
				var out, errors bytes.Buffer
				command.Stdout = &out
				command.Stderr = &errors
				err := command.Run()
				got := 0
				if err != nil {
					if exit, ok := err.(*exec.ExitError); ok {
						got = exit.ExitCode()
					} else {
						t.Fatal(err)
					}
				}
				if out.String() != stdout || errors.String() != stderr || got != code {
					t.Fatalf("%s: exit %d stdout %q stderr %q; want %d %q %q", command.Path, got, out.String(), errors.String(), code, stdout, stderr)
				}
			}
			run(exec.Command("node", "--disable-warning=ExperimentalWarning", runner, path), probe.nodeOut, "", 0)
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			program, err := lowerTypeScriptAssertionSource(t, string(source))
			if err != nil {
				t.Fatal(err)
			}
			if program.PredicateChecks.Checked == 0 || len(program.PredicateChecks.Sites) == 0 {
				t.Fatalf("missing checked site: %+v", program.PredicateChecks)
			}
			stdout, stderr, code := probe.nodeOut, "", 0
			if probe.branch != "" {
				stdout = probe.checkedOut
				code = 70
				site := program.PredicateChecks.Sites[0]
				message := fmt.Sprintf("predicate %s at %s %s branch: source string | number, target number", site.Function, site.Where, probe.branch)
				stderr = "adamic: panic: " + message + "\n"
				_, err = lowerSource(t, string(source))
				if err == nil || !strings.Contains(err.Error(), "type predicate") {
					t.Fatalf("lying .a body admitted: %v", err)
				}
			}
			binary := filepath.Join(t.TempDir(), "native")
			if err = native.Build(native.C(program), binary, native_runtime.Options{Sanitize: true}); err != nil {
				t.Fatal(err)
			}
			command := exec.Command(binary)
			command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
			run(command, stdout, stderr, code)
			generated := filepath.Join(t.TempDir(), "generated.mjs")
			if err = os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0644); err != nil {
				t.Fatal(err)
			}
			run(exec.Command("node", "--disable-warning=ExperimentalWarning", runner, generated), stdout, stderr, code)
		})
	}
}

func TestCheckedPredicatePendingContracts(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct{ name, source, diagnostic string }{
		// Ruling 11 builds an untagged target whose refined fields have a membership (predicates_relative.go), so
		// this one refines a field to a Set, which has none, and keeps main's words by Adamic's road (a).
		{"untagged", `interface Narrow { value: Set<number> } function claim(value: {value:Set<number>|string}): value is Narrow {return true;} claim({value:"text"});`, "checked predicate overload target Narrow"},
		{"open tag", `interface Numeric {kind:1;value:number} interface Textual {kind:1;value:string} function claim(value:Numeric|Textual):value is Numeric{return false;} function use(value:Numeric|Textual):void{if(claim(value)){}else{console.log(String(value.kind))}} use({kind:1,value:"text"});`, "checked predicate membership over an open tag domain"},
		{"overload in .a", `function claim(value:number|string):value is number;function claim(value:number|string):boolean{return true;} claim("text");`, "the overload implementation does not prove both directions"},
		// 0.1 refuses == outright, so a loose comparison with false never reaches the direction walk.
		{"loose false comparison", `interface Expression { readonly kind: 'E'; readonly e: number } interface Statement { readonly kind: 'S'; readonly s: string } type Node = Expression | Statement; function isS(n: Node): n is Statement { return false; } function f(n: Node): number { if (isS(n) == false) return n.e; return 0; } console.log(String(f({ kind: 'S', s: 'x' })));`, "refuses ==; use ===, which doesn't coerce"},
		// #9xam9ds's shape in .ts: B's kind is the whole open Kind, so a B can hold Kind.A's 1 and pass isA's
		// comparison. .a refuses the body; in .ts the predicate is checked, and the read it would narrow is
		// refused as an open enum refinement, so the lie never reaches a field read (Node prints text1).
		// open enum union tag: .a stops earlier at an unproven type predicate; its .ts side is enumTagSwingRows' "TestCheckedPredicatePendingContracts/open_enum_union_tag".
		// A false branch over a tag that can lie has no view to read through (#k1t2wp9). Its uses never reach the
		// call's own false-direction NotYet: a refined use is refused as an open enum refinement, and an open
		// member's domain stops at the call first. These pin that no false-side use is admitted. wide, an A whose
		// kind is chosen at run time, keeps A open (closedKinds, enum_tag_closed_kind.go).
		// open tag false read: .a stops earlier at an unproven type predicate; its .ts side is enumTagSwingRows' "TestCheckedPredicatePendingContracts/open_tag_false_read".
		// open tag false pass: .a stops earlier at an unproven type predicate; its .ts side is enumTagSwingRows' "TestCheckedPredicatePendingContracts/open_tag_false_pass".
		{"open tag false domain", `enum Kind { A = 1, B = 2, C = 3 } interface A { readonly kind: Kind.A; readonly a: number } interface B { readonly kind: Kind.B | Kind.C; readonly b: string } type N = A | B; function isA(n: N): n is A { return n.kind === Kind.A; } function f(n: N): void { if (!isA(n)) console.log(n.b); } f({ kind: Kind.B, b: 'text' });`, "checked predicate membership over an open tag domain"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			lowerInput := lowerTypeScriptAssertionSource
			if probe.name == "overload in .a" {
				lowerInput = lowerSource
			}
			_, err := lowerInput(t, probe.source)
			if err == nil || !strings.Contains(err.Error(), probe.diagnostic) {
				t.Fatalf("want pending/refused %q, got %v", probe.diagnostic, err)
			}
		})
	}
}

// Checked .ts copies that must stop as NotYet at the call, each beside the Node output of its
// stored .a witness.
func TestCheckedPredicateUnreadShapesArePending(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct{ name, nodeOut, what, where string }{
		// Neither the direction walk nor the checker's narrowType reads through an array literal or
		// an element access, so the walk can't say which branch of this condition rests on the call:
		// a condition shape it doesn't read stops here, never as a call with no false check.
		{"false_element_condition", "1\n", "a checked predicate result read by an ArrayLiteralExpression inside a condition, which its direction walk doesn't read", "6:36"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			path, err := filepath.Abs("testdata/predicates_checked/" + probe.name + ".a")
			if err != nil {
				t.Fatal(err)
			}
			runner, err := filepath.Abs("../../oracle/node.mjs")
			if err != nil {
				t.Fatal(err)
			}
			var out, diagnostic bytes.Buffer
			command := exec.Command("node", "--disable-warning=ExperimentalWarning", runner, path)
			command.Stdout, command.Stderr = &out, &diagnostic
			if err := command.Run(); err != nil || out.String() != probe.nodeOut || diagnostic.Len() != 0 {
				t.Fatalf("source Node: %v stdout %q stderr %q", err, out.String(), diagnostic.String())
			}
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			_, err = lowerTypeScriptAssertionSource(t, string(source))
			var notYet *NotYet
			if !errors.As(err, &notYet) || notYet.What != probe.what || !strings.HasSuffix(notYet.Where, "main.ts:"+probe.where) {
				t.Fatalf("want %q pending at the call, got %v", probe.what, err)
			}
		})
	}
}

// A checked predicate's answer passed to a call or a new is read wherever it stands (#6fas8b6, Lower's
// ruling of Oct 29): the checker narrows nothing through an argument, and an assertion of that
// parameter narrows the true side only, which the call checks. Each stands under a condition, as in
// tsc's getDeclaredExpandoInitializer, and lowers. Mutant: the argument's return removed stops each as
// read by a CallExpression or a NewExpression inside a condition.
func TestCheckedPredicateArgumentIsRead(t *testing.T) {
	t.Parallel()
	prelude := `interface Expression { readonly kind: 'E'; readonly e: number } interface Statement { readonly kind: 'S'; readonly s: string } type Node = Expression | Statement; const kinds: string[] = ['S']; function isS(n: Node): n is Statement { return kinds.includes(n.kind); } `
	for _, probe := range []struct{ name, source string }{
		{"call", `function keep(flag: boolean): boolean { return flag; } function f(n: Node, ready: boolean): boolean { return ready && keep(isS(n)); } console.log(String(f({ kind: 'S', s: 'x' }, true)));`},
		{"new", `class Box { constructor(readonly flag: boolean) {} } function f(n: Node, ready: boolean): boolean { if (ready || new Box(isS(n)).flag) { return true; } return false; } console.log(String(f({ kind: 'E', e: 1 }, false)));`},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			program, err := lowerTypeScriptAssertionSource(t, prelude+probe.source)
			if err != nil {
				t.Fatal(err)
			}
			if program.PredicateChecks.Checked == 0 {
				t.Fatalf("no checked predicate call: %+v", program.PredicateChecks)
			}
		})
	}
}

// A checked predicate's answer as a conditional's branch is read wherever the conditional stands
// (#tpym95j): the checker narrows nothing by a conditional's value, so only a flow condition inside the
// branch can carry the answer, and the direction walk reads those. decorated is tsc's nodeCanBeDecorated,
// a branch in an && operand; symbol is isValidESSymbolDeclaration, a call under && in a branch of an ||
// operand, with a read after the || where both answers merge; alias and condition put the conditional in a
// const and an if; false_read reads the false answer under || inside the branch, so its false side is
// checked. merged_read is the one road where a call's answer survives the conditional: each branch's false
// answer ends at a never call, so the read after the conditional is narrowed by both branches' true answers
// through the binder's post label, and nothing reads the false side (Lower's should on #tpym95j). Each
// lowers, and its false side is unobservable or checked as the row says. Mutants (in
// predicates-conditional-branch.mutants.md): the branch's return removed stops each row as read by a
// ConditionalExpression inside a condition; the return taken for every parent kind lowers
// TestCheckedPredicateUnreadShapesArePending's false_element_condition.
func TestCheckedPredicateConditionalBranchIsRead(t *testing.T) {
	t.Parallel()
	prelude := `interface Expression { readonly kind: 'E'; readonly e: number } interface Statement { readonly kind: 'S'; readonly s: string } type Node = Expression | Statement; const kinds: string[] = ['S']; function isS(n: Node): n is Statement { return kinds.includes(n.kind); } function isE(n: Node): n is Expression { return !kinds.includes(n.kind); } `
	for _, probe := range []struct{ name, source, function, falseSide string }{
		{"decorated", `function f(n: Node, ready: boolean, legacy: boolean): boolean { return ready && (legacy ? isS(n) : isE(n) && n.e > 0); } console.log(String(f({ kind: 'E', e: 1 }, true, false)));`, "isE", "unobservable"},
		{"symbol", `function f(n: Node, m: Node): boolean { return (isS(n) ? n.s.length > 0 && isE(m) : false) || m.kind === 'S'; } console.log(String(f({ kind: 'S', s: 'x' }, { kind: 'E', e: 1 })));`, "isE", "unobservable"},
		{"alias", `function f(n: Node, flag: boolean): string { const ok = flag ? isS(n) : false; if (ok) { return n.kind; } return 'none'; } console.log(f({ kind: 'S', s: 'x' }, true));`, "isS", "unobservable"},
		{"condition", `function f(n: Node, flag: boolean): string { if (flag ? isS(n) : false) { return n.kind; } return 'none'; } console.log(f({ kind: 'E', e: 1 }, true));`, "isS", "unobservable"},
		{"false_read", `function f(n: Node, flag: boolean): number { if (flag ? isS(n) || n.e > 0 : false) { return 1; } return 0; } console.log(String(f({ kind: 'E', e: 1 }, true)));`, "isS", "checked"},
		{"merged_read", `function fail(): never { throw new Error('not a statement'); } function f(n: Node, flag: boolean): string { const v = flag ? (isS(n) || fail()) : (isS(n) || fail()); return n.s + String(v); } console.log(f({ kind: 'S', s: 'x' }, true));`, "isS", "unobservable"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			program, err := lowerTypeScriptAssertionSource(t, prelude+probe.source)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, site := range program.PredicateChecks.Sites {
				if site.Function != probe.function {
					continue
				}
				for _, direction := range site.Directions {
					if direction.Direction == "false" {
						found = true
						if direction.Status != probe.falseSide {
							t.Fatalf("%s at %s: false side %s, want %s", site.Function, site.Where, direction.Status, probe.falseSide)
						}
					}
				}
			}
			if !found {
				t.Fatalf("no false side recorded for %s: %+v", probe.function, program.PredicateChecks.Sites)
			}
		})
	}
}

func TestCheckedPredicateTypelessNonAssertionIsNotYet(t *testing.T) {
	t.Parallel()
	loaded, err := load.Load([]string{writeAgreementSource(t, "main.a", "const value = true;\n")})
	if err != nil {
		t.Fatal(err)
	}
	program, err := Lower(context.Background(), loaded)
	if err != nil {
		t.Fatal(err)
	}
	declaration, ok := program.Main[0].(ir.Declare)
	if !ok {
		t.Fatalf("want a lowered declaration, got %#v", program.Main[0])
	}
	node := loaded.Files()[0].Statements.Nodes[0]
	for _, probe := range []struct {
		name     string
		result   ir.Expression
		falseToo bool
	}{
		{"non-nil result", declaration.Value, false},
		{"false direction", nil, true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			l := &lowering{program: loaded, result: program}
			statements, err := l.checkedPredicateCheck(node, node, declaration.Value, nil, nil, probe.result, probe.falseToo, nil, func(string) string { return "condition check" })
			var notYet *NotYet
			if !errors.As(err, &notYet) || notYet.What != "a checked predicate without a reifiable target" || notYet.Where != loaded.Where(node) {
				t.Fatalf("want located typeless predicate NotYet, got %v", err)
			}
			if statements != nil {
				t.Fatalf("typeless non-asserts caller received checks: %#v", statements)
			}
		})
	}
}
