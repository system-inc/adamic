package oracle

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/lower"
)

func TestRecordOptionalProperty(test *testing.T) {
	test.Parallel()
	const wrongType = "field read failed: value?.name is not a string; expected string, found number, which a computed-key or index-signature write may have stored"
	for _, testCase := range []struct {
		file, stdout, prototype string
		notYet, at              string
	}{
		{file: "read.a", stdout: "missing\nset\nmissing\n"},
		{file: "null_receiver.ts", stdout: "missing\nset\nmissing\n"},
		// The continuing form stops in recordAccess ("optional record indexing and optional record property reads
		// outside the one-step path stay stopped") until #15kcz6y joins it to main's guard.
		{file: "chain.ts", stdout: "undefined\n3\n", notYet: "optional record property access", at: ":7:20"},
		{
			file:   "missing_required.ts",
			stdout: "missing\ncaught\n",
			notYet: "optional record property access",
			at:     ":14:28",
		},
		{file: "receiver_once.ts", stdout: "set\n1\nmissing\n2\n"},
		{file: "wrong_type.ts", stdout: "3\n"},
		{file: "stop_prototype.ts", stdout: "function\n", prototype: "toString"},
		{file: "stop_constructor.ts", stdout: "function\n", prototype: "constructor"},
		{file: "stop_proto.ts", stdout: "object\n", prototype: "__proto__"},
		{file: "stop_index.ts", stdout: "missing\n"},
	} {
		test.Run(testCase.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/record_optional_property", testCase.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || string(truth.stdout) != testCase.stdout || len(truth.stderr) != 0 {
				test.Fatalf("Node: exit %d stdout %q stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			switch {
			case testCase.prototype != "":
				var refusal *lower.Refused
				if !errors.As(loweredError, &refusal) ||
					refusal.What != "record key "+testCase.prototype+" names an Object.prototype member" ||
					refusal.Fix != "use own keys" {
					test.Fatalf("want the own-key refusal, got %v", loweredError)
				}
				return
			case testCase.notYet != "":
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) ||
					notYet.What != testCase.notYet ||
					notYet.Where != path+testCase.at {
					test.Fatalf("want NotYet %q at %s, got %v", testCase.notYet, path+testCase.at, loweredError)
				}
				return
			case testCase.file == "stop_index.ts":
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) ||
					!strings.Contains(loweredError.Error(), "optional record indexing") {
					test.Fatalf("want optional record indexing NotYet, got %v", loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			for _, backend := range []struct {
				name string
				got  run
			}{{"release", released(test, program)}, {"JavaScript", onJavaScriptBackend(test, program)}} {
				if testCase.file == "wrong_type.ts" {
					if backend.got.exitCode != 70 ||
						len(backend.got.stdout) != 0 ||
						!strings.Contains(string(backend.got.stderr), wrongType) {
						test.Fatalf(
							"%s: want the declared-key read stop (the OptionsBase row in documentation/rulings.md), got exit %d stdout %q stderr %q",
							backend.name,
							backend.got.exitCode,
							backend.got.stdout,
							backend.got.stderr,
						)
					}
					continue
				}
				if diff := disagreement(truth, backend.got); diff != "" {
					test.Fatalf(
						"%s: %s, exit %d stdout %q stderr %q",
						backend.name,
						diff,
						backend.got.exitCode,
						backend.got.stdout,
						backend.got.stderr,
					)
				}
			}
		})
	}
}

func TestRecordOptionalPropertyCheckedNarrow(test *testing.T) {
	test.Parallel()
	const message = "optional record read of a value that isn't a record: the receiver's null and undefined test didn't run"
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/record_optional_property/null_receiver.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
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
		if !ok ||
			saved.Of != ir.Union ||
			program.Locals[saved.Local].Name != "optional_record_receiver" ||
			!narrow.Checked ||
			narrow.Message != message {
			test.Fatalf("want a checked narrow of the saved union receiver with message %q, got %+v", message, narrow)
		}
		return value
	})
	if narrows != 1 {
		test.Fatalf("got %d record narrows, want one", narrows)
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
		test.Fatalf("forced %d receiver guards, want one", forced)
	}
	for _, backend := range []struct {
		name string
		got  run
	}{{"release", released(test, program)}, {"JavaScript", onJavaScriptBackend(test, program)}} {
		got := backend.got
		test.Logf("%s: exit %d stdout %q stderr %q", backend.name, got.exitCode, got.stdout, got.stderr)
		if got.exitCode != 70 || len(got.stdout) != 0 || string(got.stderr) != "adamic: panic: "+message+"\n" {
			test.Errorf("%s: want exit 70 and the checked narrow message", backend.name)
		}
	}
}
