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
func TestPredicateConditionalBranchAgrees(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "internal/oracle/testdata/predicate_conditional_branch/branches.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 || len(truth.stdout) == 0 {
		test.Fatalf("Node: %+v", truth)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	if program.PredicateChecks.Checked == 0 {
		test.Fatalf("no checked predicate call: %+v", program.PredicateChecks)
	}
	sanitized, _ := nativelyUncached(test, program)
	for _, got := range []run{sanitized, onJavaScriptBackend(test, program)} {
		if difference := disagreement(truth, got); difference != "" {
			test.Fatal(difference)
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
func TestPredicateConditionalBranchFalseLieStops(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "false_lie.ts")
	if writeError := os.WriteFile(path, []byte(predicateConditionalBranchLie), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if difference := disagreement(run{stdout: []byte("0\n")}, onNode(test, path)); difference != "" {
		test.Fatal("source Node: " + difference)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	where := ""
	for _, site := range program.PredicateChecks.Sites {
		if site.Function == "isS" {
			where = site.Where
		}
	}
	if where == "" {
		test.Fatalf("no check at isS's call: %+v", program.PredicateChecks.Sites)
	}
	want := run{stderr: []byte(
		fmt.Sprintf("adamic: panic: predicate isS at %s false branch: source Node, target Statement\n", where),
	), exitCode: 70}
	sanitized, _ := nativelyUncached(test, program)
	for _, got := range []run{sanitized, onJavaScriptBackend(test, program)} {
		if difference := disagreement(want, got); difference != "" {
			test.Fatal(difference)
		}
	}
}
