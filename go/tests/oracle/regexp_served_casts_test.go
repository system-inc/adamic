package oracle

import (
	"context"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"path/filepath"
	"testing"
)

// Erasing the RegExp type before the cast must not expose a prototype value,
// a wrong presence answer or a receiverless call. Existing cast and opaque-host
// rules stop these roads before any backend runs, on main and the served head.
var regexpErasedCastRows = []struct{ name, path, stdout, diagnostic string }{
	{
		"unknown_value_as_a",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_value_as.a",
		"function\n",
		":5:11: Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast, narrow a discriminated union by its tag (`if (shape.kind !== 'Circle') panic('why')`), downcast along nominal class ancestry, or move the file to `.ts`, where a member cast is checked (adamic/no-unchecked-cast)",
	},
	{
		"unknown_value_as_ts",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_value_as.ts",
		"function\n",
		":5:11: Adamic 0.1 refuses a cast the runtime can't check: a cast from unknown to Maybe; narrow it first with a type predicate or a typeof and in test, then cast from what they prove (adamic/no-unchecked-cast)",
	},
	{
		"unknown_presence_as_a",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_presence_as.a",
		"false\n",
		":5:11: Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast, narrow a discriminated union by its tag (`if (shape.kind !== 'Circle') panic('why')`), downcast along nominal class ancestry, or move the file to `.ts`, where a member cast is checked (adamic/no-unchecked-cast)",
	},
	{
		"unknown_presence_as_ts",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_presence_as.ts",
		"false\n",
		":5:11: Adamic 0.1 refuses a cast the runtime can't check: a cast from unknown to Maybe; narrow it first with a type predicate or a typeof and in test, then cast from what they prove (adamic/no-unchecked-cast)",
	},
	{
		"unknown_call_as_a",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_call_as.a",
		"true\n",
		":5:11: Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast, narrow a discriminated union by its tag (`if (shape.kind !== 'Circle') panic('why')`), downcast along nominal class ancestry, or move the file to `.ts`, where a member cast is checked (adamic/no-unchecked-cast)",
	},
	{
		"unknown_call_as_ts",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_call_as.ts",
		"true\n",
		":5:11: Adamic 0.1 refuses a cast the runtime can't check: a cast from unknown to Maybe; narrow it first with a type predicate or a typeof and in test, then cast from what they prove (adamic/no-unchecked-cast)",
	},
	{
		"field_value_as_a",
		"go/tests/oracle/testdata/regexp_served_casts/field_value_as.a",
		"function\n",
		":5:11: Adamic 0.1 refuses optional property test in Maybe absent from structural source object, which can hide fields; declare test on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
	{
		"field_value_as_ts",
		"go/tests/oracle/testdata/regexp_served_casts/field_value_as.ts",
		"function\n",
		":5:11: Adamic 0.1 refuses optional property test in Maybe absent from structural source object, which can hide fields; declare test on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
	{
		"field_presence_as_a",
		"go/tests/oracle/testdata/regexp_served_casts/field_presence_as.a",
		"false\n",
		":5:11: Adamic 0.1 refuses optional property test in Maybe absent from structural source object, which can hide fields; declare test on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
	{
		"field_presence_as_ts",
		"go/tests/oracle/testdata/regexp_served_casts/field_presence_as.ts",
		"false\n",
		":5:11: Adamic 0.1 refuses optional property test in Maybe absent from structural source object, which can hide fields; declare test on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
	{
		"field_call_as_a",
		"go/tests/oracle/testdata/regexp_served_casts/field_call_as.a",
		"true\n",
		":5:11: Adamic 0.1 refuses optional property test in Maybe absent from structural source object, which can hide fields; declare test on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
	{
		"field_call_as_ts",
		"go/tests/oracle/testdata/regexp_served_casts/field_call_as.ts",
		"true\n",
		":5:11: Adamic 0.1 refuses optional property test in Maybe absent from structural source object, which can hide fields; declare test on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
	{
		"unknown_value_angle_a",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_value_angle.a",
		"function\n",
		":4:20: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"unknown_value_angle_ts",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_value_angle.ts",
		"function\n",
		":4:20: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"unknown_presence_angle_a",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_presence_angle.a",
		"false\n",
		":4:20: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"unknown_presence_angle_ts",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_presence_angle.ts",
		"false\n",
		":4:20: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"unknown_call_angle_a",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_call_angle.a",
		"true\n",
		":4:20: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"unknown_call_angle_ts",
		"go/tests/oracle/testdata/regexp_served_casts/unknown_call_angle.ts",
		"true\n",
		":4:20: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"field_value_angle_a",
		"go/tests/oracle/testdata/regexp_served_casts/field_value_angle.a",
		"function\n",
		":4:33: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"field_value_angle_ts",
		"go/tests/oracle/testdata/regexp_served_casts/field_value_angle.ts",
		"function\n",
		":4:33: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"field_presence_angle_a",
		"go/tests/oracle/testdata/regexp_served_casts/field_presence_angle.a",
		"false\n",
		":4:33: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"field_presence_angle_ts",
		"go/tests/oracle/testdata/regexp_served_casts/field_presence_angle.ts",
		"false\n",
		":4:33: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"field_call_angle_a",
		"go/tests/oracle/testdata/regexp_served_casts/field_call_angle.a",
		"true\n",
		":4:33: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
	{
		"field_call_angle_ts",
		"go/tests/oracle/testdata/regexp_served_casts/field_call_angle.ts",
		"true\n",
		":4:33: stage 0 can't lower an opaque host or collection value viewed as unknown or object (dynamic property metadata) yet",
	},
}

func TestRegExpErasedCastStops(test *testing.T) {
	test.Parallel()
	for _, row := range regexpErasedCastRows {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, row.path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := execute(
				test,
				"node",
				"--disable-warning=ExperimentalWarning",
				filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
				path,
			)
			if difference := disagreement(run{stdout: []byte(row.stdout)}, truth); difference != "" {
				test.Fatalf("Node: %s: %+v", difference, truth)
			}
			checked, stopError := load.Load([]string{path})
			if stopError == nil {
				_, stopError = lower.Lower(context.Background(), checked)
			}
			if stopError == nil || stopError.Error() != path+row.diagnostic {
				test.Fatalf("want exact stop %q, got %v", row.diagnostic, stopError)
			}
		})
	}
}
