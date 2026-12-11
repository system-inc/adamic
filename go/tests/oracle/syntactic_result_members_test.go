package oracle

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// TestSyntacticResultMembers holds 99-seats-scout24-syntactic-result-member-construction to Node: built member by
// member, the overloads' every road lowers and agrees on both backends, and the old cast still stops at its words.
func TestSyntacticResultMembers(test *testing.T) {
	test.Parallel()
	test.Run("construct", func(test *testing.T) {
		test.Parallel()
		program, path := castFixture(test, "syntactic_result_members/construct.ts")
		node := onNode(test, path)
		const want = "true true\ntrue true\ntrue true\ntrue false\n"
		if node.exitCode != 0 || string(node.stdout) != want || len(node.stderr) != 0 {
			test.Fatalf("Node: exit %d, stdout %q, stderr %q", node.exitCode, node.stdout, node.stderr)
		}
		native, _ := natively(test, program)
		for backend, actual := range map[string]run{
			"native":     native,
			"JavaScript": onJavaScriptBackend(test, program),
		} {
			if difference := disagreement(node, actual); difference != "" {
				test.Errorf("%s: %s", backend, difference)
			}
		}
	})
	test.Run("cast", func(test *testing.T) {
		test.Parallel()
		path, absolutePathError := filepath.Abs(
			filepath.Join(repository, "go/tests/oracle/testdata/syntactic_result_members/cast.ts"),
		)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		_, loweredError := lowered(test, path)
		var refusal *lower.Refused
		const what = "a cast the runtime can't check: a cast from { type: TypeNode | undefined; reportFallback: boolean; } to SyntacticResult, whose member { type: TypeNode; reportFallback: true; } can't be seen as { type: TypeNode | undefined; reportFallback: boolean; }, which can write TypeNode | undefined where TypeNode is read"
		if !errors.As(loweredError, &refusal) || refusal.Where != path+":12:12" || refusal.What != what {
			test.Fatalf("cast: got %v, want refusal at 12:12: %s", loweredError, what)
		}
		test.Log(loweredError)
	})
}
