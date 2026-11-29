package oracle

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/internal/lower"
)

func TestSyntacticResultMembers(t *testing.T) {
	t.Run("construct", func(t *testing.T) {
		program, path := castFixture(t, "syntactic_result_members/construct.ts")
		node := onNode(t, path)
		const want = "true true\ntrue true\ntrue true\ntrue false\n"
		if node.exitCode != 0 || string(node.stdout) != want || len(node.stderr) != 0 {
			t.Fatalf("Node: exit %d, stdout %q, stderr %q", node.exitCode, node.stdout, node.stderr)
		}
		native, _ := natively(t, program)
		for backend, actual := range map[string]run{"native": native, "JavaScript": onJavaScriptBackend(t, program)} {
			if difference := disagreement(node, actual); difference != "" {
				t.Errorf("%s: %s", backend, difference)
			}
		}
	})
	t.Run("cast", func(t *testing.T) {
		path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/syntactic_result_members/cast.ts"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = lowered(t, path)
		var refusal *lower.Refused
		const what = "a cast the runtime can't check: a cast from { type: TypeNode | undefined; reportFallback: boolean; } to SyntacticResult, whose member { type: TypeNode; reportFallback: true; } can't be seen as { type: TypeNode | undefined; reportFallback: boolean; }, which can write TypeNode | undefined where TypeNode is read"
		if !errors.As(err, &refusal) || refusal.Where != path+":12:12" || refusal.What != what {
			t.Fatalf("cast: got %v, want refusal at 12:12: %s", err, what)
		}
		t.Log(err)
	})
}
