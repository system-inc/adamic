package oracle

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func init() {
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{"go/tests/oracle/testdata/json_shorthand.a", true, false})
}

func TestJsonStringifyShorthand(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs("testdata/json_shorthand.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	truth := onNode(test, path)
	got, binary := natively(test, program)
	for name, run := range map[string]run{
		"sanitized":  got,
		"release":    released(test, program),
		"JavaScript": onJavaScriptBackend(test, program),
	} {
		if difference := disagreement(truth, run); difference != "" {
			test.Errorf("%s: %s; Node %q, got %q; stderr %q", name, difference, truth.stdout, run.stdout, run.stderr)
		}
	}
	if leaked := leaks(test, program, binary); leaked != "" {
		test.Fatal(leaked)
	}
}

func TestJsonStringifyShorthandWrongBindingMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs("testdata/json_shorthand.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	outer := -1
	for index, local := range program.Locals {
		if local.Name == "status" && local.Function < 0 {
			outer = index
			break
		}
	}
	if outer < 0 {
		test.Fatal("outer binding missing")
	}
	changed := false
	for _, function := range program.Functions {
		if function.Name != "report" {
			continue
		}
		returned, isReturn := function.Body[0].(ir.Return)
		if !isReturn {
			test.Fatalf("report opens with %T, not its return", function.Body[0])
		}
		coalesced, isCoalesce := returned.Value.(ir.Coalesce)
		if !isCoalesce {
			test.Fatalf("report returns %T, not a coalesce", returned.Value)
		}
		stringified, isStringify := coalesced.Value.(ir.JsonStringify)
		if !isStringify {
			test.Fatalf("report coalesces %T, not JSON.stringify", coalesced.Value)
		}
		literal, isLiteral := stringified.Value.(ir.ObjectLiteral)
		if !isLiteral {
			test.Fatalf("report stringifies %T, not an object literal", stringified.Value)
		}
		literal.Fields[0].Value = ir.Read{Local: outer, Of: ir.String}
		changed = true
	}
	if !changed {
		test.Fatal("shorthand mutation site missing")
	}
	truth := onNode(test, path)
	got, binary := natively(test, program)
	if got.exitCode != 0 || len(got.stderr) != 0 {
		test.Fatalf("mutant failed outside comparison: %+v", got)
	}
	if leaked := leaks(test, program, binary); leaked != "" {
		test.Fatal(leaked)
	}
	if difference := disagreement(truth, got); difference != "stdout differs" {
		test.Fatalf("mutant caught by %q", difference)
	}
	if difference := disagreement(truth, onJavaScriptBackend(test, program)); difference != "stdout differs" {
		test.Fatalf("JavaScript mutant caught by %q", difference)
	}
	test.Logf("Node %q; wrong binding %q", truth.stdout, got.stdout)
}
