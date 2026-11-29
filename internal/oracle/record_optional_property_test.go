package oracle

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/lower"
)

func TestRecordOptionalProperty(t *testing.T) {
	t.Parallel()
	const wrongType = "field read failed: value?.name is not a string; expected string, found number, which a computed-key or index-signature write may have stored"
	for _, test := range []struct {
		file, stdout, prototype string
		notYet, at              string
	}{
		{file: "read.a", stdout: "missing\nset\nmissing\n"},
		{file: "null_receiver.ts", stdout: "missing\nset\nmissing\n"},
		// The continuing form stops in recordAccess ("optional record indexing and optional record property reads outside the one-step path stay stopped") until #15kcz6y joins it to main's guard.
		{file: "chain.ts", stdout: "undefined\n3\n", notYet: "optional record property access", at: ":7:20"},
		{file: "missing_required.ts", stdout: "missing\ncaught\n", notYet: "optional record property access", at: ":14:28"},
		{file: "receiver_once.ts", stdout: "set\n1\nmissing\n2\n"},
		{file: "wrong_type.ts", stdout: "3\n"},
		{file: "stop_prototype.ts", stdout: "function\n", prototype: "toString"},
		{file: "stop_constructor.ts", stdout: "function\n", prototype: "constructor"},
		{file: "stop_proto.ts", stdout: "object\n", prototype: "__proto__"},
		{file: "stop_index.ts", stdout: "missing\n"},
	} {
		t.Run(test.file, func(t *testing.T) {
			t.Parallel()
			path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/record_optional_property", test.file))
			if err != nil {
				t.Fatal(err)
			}
			truth := onNode(t, path)
			if truth.exitCode != 0 || string(truth.stdout) != test.stdout || len(truth.stderr) != 0 {
				t.Fatalf("Node: exit %d stdout %q stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, err := lowered(t, path)
			switch {
			case test.prototype != "":
				var refusal *lower.Refused
				if !errors.As(err, &refusal) || refusal.What != "record key "+test.prototype+" names an Object.prototype member" || refusal.Fix != "use own keys" {
					t.Fatalf("want the own-key refusal, got %v", err)
				}
				return
			case test.notYet != "":
				var notYet *lower.NotYet
				if !errors.As(err, &notYet) || notYet.What != test.notYet || notYet.Where != path+test.at {
					t.Fatalf("want NotYet %q at %s, got %v", test.notYet, path+test.at, err)
				}
				return
			case test.file == "stop_index.ts":
				var notYet *lower.NotYet
				if !errors.As(err, &notYet) || !strings.Contains(err.Error(), "optional record indexing") {
					t.Fatalf("want optional record indexing NotYet, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, backend := range []struct {
				name string
				got  run
			}{{"release", released(t, program)}, {"JavaScript", onJavaScriptBackend(t, program)}} {
				if test.file == "wrong_type.ts" {
					if backend.got.exitCode != 70 || len(backend.got.stdout) != 0 || !strings.Contains(string(backend.got.stderr), wrongType) {
						t.Fatalf("%s: want the declared-key read stop (the OptionsBase row in docs/rulings.md), got exit %d stdout %q stderr %q", backend.name, backend.got.exitCode, backend.got.stdout, backend.got.stderr)
					}
					continue
				}
				if diff := disagreement(truth, backend.got); diff != "" {
					t.Fatalf("%s: %s, exit %d stdout %q stderr %q", backend.name, diff, backend.got.exitCode, backend.got.stdout, backend.got.stderr)
				}
			}
		})
	}
}

func TestRecordOptionalPropertyCheckedNarrow(t *testing.T) {
	t.Parallel()
	const message = "optional record read of a value that isn't a record: the receiver's null and undefined test didn't run"
	path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/record_optional_property/null_receiver.ts"))
	if err != nil {
		t.Fatal(err)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}

	narrows := 0
	var saved ir.Read
	walk := func(rewrite func(ir.Expression) ir.Expression) {
		mutateStringExpressions(reflect.ValueOf(&program.Main).Elem(), rewrite)
		mutateStringExpressions(reflect.ValueOf(&program.Functions).Elem(), rewrite)
	}
	walk(func(value ir.Expression) ir.Expression {
		narrow, ok := value.(ir.Narrow)
		if !ok || narrow.To != ir.Record {
			return value
		}
		narrows++
		saved, ok = narrow.Value.(ir.Read)
		if !ok || saved.Of != ir.Union || program.Locals[saved.Local].Name != "optional_record_receiver" || !narrow.Checked || narrow.Message != message {
			t.Fatalf("want a checked narrow of the saved union receiver with message %q, got %+v", message, narrow)
		}
		return value
	})
	if narrows != 1 {
		t.Fatalf("got %d record narrows, want one", narrows)
	}

	// Force only the saved receiver's guard open for this test.
	guard := ir.Unary{Operator: ir.Not, Operand: ir.Binary{
		Operator: ir.Or, Left: ir.IsUndefined{Value: saved}, Right: ir.IsNull{Value: saved},
	}}
	forced := 0
	walk(func(value ir.Expression) ir.Expression {
		branch, ok := value.(ir.Conditional)
		if ok && reflect.DeepEqual(branch.Condition, guard) {
			branch.Condition = ir.BooleanConstant{Value: true}
			forced++
			return branch
		}
		return value
	})
	if forced != 1 {
		t.Fatalf("forced %d receiver guards, want one", forced)
	}
	for _, backend := range []struct {
		name string
		got  run
	}{{"release", released(t, program)}, {"JavaScript", onJavaScriptBackend(t, program)}} {
		got := backend.got
		t.Logf("%s: exit %d stdout %q stderr %q", backend.name, got.exitCode, got.stdout, got.stderr)
		if got.exitCode != 70 || len(got.stdout) != 0 || string(got.stderr) != "adamic: panic: "+message+"\n" {
			t.Errorf("%s: want exit 70 and the checked narrow message", backend.name)
		}
	}
}
