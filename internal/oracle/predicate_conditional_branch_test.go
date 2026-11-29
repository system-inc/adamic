package oracle

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A checked predicate's answer as a conditional's branch, in tsc's two shapes (#tpym95j): branches.ts
// lowers, checks its calls, and agrees with Node on sanitized native and the JavaScript backend. Mutant:
// the branch's return removed in checkedPredicateUnclassifiedUse stops it at isS's call as read by a
// ConditionalExpression inside a condition.
func TestPredicateConditionalBranchAgrees(t *testing.T) {
	t.Parallel()
	path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/predicate_conditional_branch/branches.ts"))
	if err != nil {
		t.Fatal(err)
	}
	truth := onNode(t, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 || len(truth.stdout) == 0 {
		t.Fatalf("Node: %+v", truth)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	if program.PredicateChecks.Checked == 0 {
		t.Fatalf("no checked predicate call: %+v", program.PredicateChecks)
	}
	sanitized, _ := nativelyUncached(t, program)
	for _, got := range []run{sanitized, onJavaScriptBackend(t, program)} {
		if difference := disagreement(truth, got); difference != "" {
			t.Fatal(difference)
		}
	}
}

// predicateConditionalBranchLie is branches.ts's falseRead with isS lying on false, saying no to a
// Statement. It's written to the test's own directory, since the admission delta reads
// internal/oracle/testdata and would count the ruled stop as a disagreement with Node.
const predicateConditionalBranchLie = `interface Expression {
    readonly kind: "E";
    readonly e: number;
}
interface Statement {
    readonly kind: "S";
    readonly s: string;
}
type Node = Expression | Statement;
const kinds: string[] = ["T"];
function isS(n: Node): n is Statement {
    return kinds.includes(n.kind);
}
function falseRead(n: Node, flag: boolean): number {
    if (flag ? isS(n) || n.e > 0 : false) {
        return 1;
    }
    return 0;
}
const statement: Node = { kind: "S", s: "x" };
console.log(String(falseRead(statement, true)));
`

// The lie reads isS's false answer inside the conditional's branch, at n.e, so the lie stops at isS's own
// false check, with the located message, on both backends, where Node prints 0. It pins that letting the
// branch through never drops a false check the branch itself reads.
func TestPredicateConditionalBranchFalseLieStops(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "false_lie.ts")
	if err := os.WriteFile(path, []byte(predicateConditionalBranchLie), 0o644); err != nil {
		t.Fatal(err)
	}
	if difference := disagreement(run{stdout: []byte("0\n")}, onNode(t, path)); difference != "" {
		t.Fatal("source Node: " + difference)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	where := ""
	for _, site := range program.PredicateChecks.Sites {
		if site.Function == "isS" {
			where = site.Where
		}
	}
	if where == "" {
		t.Fatalf("no check at isS's call: %+v", program.PredicateChecks.Sites)
	}
	want := run{stderr: []byte(fmt.Sprintf("adamic: panic: predicate isS at %s false branch: source Node, target Statement\n", where)), exitCode: 70}
	sanitized, _ := nativelyUncached(t, program)
	for _, got := range []run{sanitized, onJavaScriptBackend(t, program)} {
		if difference := disagreement(want, got); difference != "" {
			t.Fatal(difference)
		}
	}
}
