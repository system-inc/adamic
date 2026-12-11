package oracle

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

var regexpServedValueRows = []struct{ name, path, stdout, diagnostic string }{
	{
		"logical_null",
		"go/tests/oracle/testdata/regexp_served_values/logical_null.a",
		"null\n",
		":6:24: stage 0 can't lower String conversion of an object, array, map or function (ToPrimitive is not lowered) yet",
	},
	{
		"logical_undefined",
		"go/tests/oracle/testdata/regexp_served_values/logical_undefined.a",
		"undefined\n",
		":6:24: stage 0 can't lower String conversion of an object, array, map or function (ToPrimitive is not lowered) yet",
	},
	{
		"logical_null_narrowed",
		"go/tests/oracle/testdata/regexp_served_values/logical_null_narrowed.a",
		"null\n",
		":6:20: stage 0 can't lower a presence test of optional member test that lowering didn't leave as one field read yet",
	},
	{
		"logical_undefined_narrowed",
		"go/tests/oracle/testdata/regexp_served_values/logical_undefined_narrowed.a",
		"undefined\n",
		":6:20: stage 0 can't lower a presence test of optional member test that lowering didn't leave as one field read yet",
	},
	{
		"host_handle",
		"go/tests/oracle/testdata/regexp_served_values/host_handle.a",
		"false\n",
		":4:14: stage 0 can't lower process.stdout._handle seen as M, which names test where the runtime's stdout handle holds only setBlocking yet",
	},
	{
		"host_stats_reach",
		"go/tests/oracle/testdata/regexp_served_values/host_stats_reach.a",
		"false\n",
		":3:20: Adamic 0.1 refuses optional property size in M absent from structural source RegExp, which can hide fields; declare size on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
	{
		"no_relation_presence",
		"go/tests/oracle/testdata/regexp_served_values/no_relation_presence.a",
		"false\ntrue\nhas test\n1\ntrue\nfalse\nundefined\n",
		"",
	},
	{
		"mapped_trigger",
		"go/tests/oracle/testdata/regexp_served_values/mapped_trigger.a",
		"true\n",
		":4:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{"other_key", "go/tests/oracle/testdata/regexp_served_values/other_key.a", "a\n", ""},
	{
		"record_dot",
		"go/tests/oracle/testdata/regexp_served_values/record_dot.a",
		"function\n",
		":6:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"record_key",
		"go/tests/oracle/testdata/regexp_served_values/record_key.a",
		"function\n",
		":6:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"alias",
		"go/tests/oracle/testdata/regexp_served_values/alias.a",
		"function\n",
		":7:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{"also_call", "go/tests/oracle/testdata/regexp_served_values/also_call.a", "true\ntrue\n", ""},
	{
		"also_presence",
		"go/tests/oracle/testdata/regexp_served_values/also_presence.a",
		"false\nhas test\ntrue\nno test\n",
		"",
	},
	{
		"also_value",
		"go/tests/oracle/testdata/regexp_served_values/also_value.a",
		"function\n",
		":9:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"array",
		"go/tests/oracle/testdata/regexp_served_values/array.a",
		"function\n",
		":7:15: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"assign",
		"go/tests/oracle/testdata/regexp_served_values/assign.a",
		"missing\n",
		":6:1: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"before",
		"go/tests/oracle/testdata/regexp_served_values/before.a",
		"function\ntrue\n",
		":5:15: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"class_field",
		"go/tests/oracle/testdata/regexp_served_values/class_field.a",
		"function\n",
		":6:12: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"class_presence",
		"go/tests/oracle/testdata/regexp_served_values/class_presence.a",
		"true\ntruthy\ntrue\ntruthy\nfalse\n",
		":10:24: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"destructuring",
		"go/tests/oracle/testdata/regexp_served_values/destructuring.a",
		"function\n",
		":5:7: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"element",
		"go/tests/oracle/testdata/regexp_served_values/element.a",
		"function\n",
		":5:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"entries",
		"go/tests/oracle/testdata/regexp_served_values/entries.a",
		"0\n",
		":5:20: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"generic",
		"go/tests/oracle/testdata/regexp_served_values/generic.a",
		"function\n",
		":5:15: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"logical_assignment",
		"go/tests/oracle/testdata/regexp_served_values/logical_assignment.a",
		"function\n",
		":5:12: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"object_literal",
		"go/tests/oracle/testdata/regexp_served_values/object_literal.a",
		"function\n",
		":5:21: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"optional_view",
		"go/tests/oracle/testdata/regexp_served_values/optional_view.a",
		"function\n",
		":7:15: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"over_stop",
		"go/tests/oracle/testdata/regexp_served_values/over_stop.a",
		"true\n",
		":6:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{"plain", "go/tests/oracle/testdata/regexp_served_values/plain.a", "true\n", ""},
	{
		"presence",
		"go/tests/oracle/testdata/regexp_served_values/presence.a",
		"false\ntrue\ntruthy\nfalse\ntrue\ntrue\nfalse\nfalsy\ntrue\nundefined\n",
		"",
	},
	{"presence_narrowed", "go/tests/oracle/testdata/regexp_served_values/presence_narrowed.a", "true\n", ""},
	{
		"receiver_any",
		"go/tests/oracle/testdata/regexp_served_values/receiver_any.a",
		"true\n",
		":5:15: Adamic 0.1 refuses a value of type any: any has no proven type; type it unknown and narrow it where it's read, or give it its real type",
	},
	{
		"receiver_intersection",
		"go/tests/oracle/testdata/regexp_served_values/receiver_intersection.a",
		"function\n",
		":6:7: stage 0 can't lower a value of type Both, an intersection whose field test is a function, which its record storage doesn't hold yet",
	},
	{
		"receiver_parameter",
		"go/tests/oracle/testdata/regexp_served_values/receiver_parameter.a",
		"function\n",
		":6:15: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{"receiver_regexp", "go/tests/oracle/testdata/regexp_served_values/receiver_regexp.a", "true\n", ""},
	{
		"receiver_union",
		"go/tests/oracle/testdata/regexp_served_values/receiver_union.a",
		"function\n",
		":6:15: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"receiver_unknown",
		"go/tests/oracle/testdata/regexp_served_values/receiver_unknown.a",
		"true\n",
		":3:54: error TS18046: 'v' is of type 'unknown'.",
	},
	{
		"record",
		"go/tests/oracle/testdata/regexp_served_values/record.a",
		"true\n",
		":6:38: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"reflect",
		"go/tests/oracle/testdata/regexp_served_values/reflect.a",
		"function\n",
		":5:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"spread",
		"go/tests/oracle/testdata/regexp_served_values/spread.a",
		"missing\n",
		":5:13: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"union",
		"go/tests/oracle/testdata/regexp_served_values/union.a",
		"function\n",
		":6:15: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"values",
		"go/tests/oracle/testdata/regexp_served_values/values.a",
		"0\n",
		":5:20: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"variable",
		"go/tests/oracle/testdata/regexp_served_values/variable.a",
		"function\n",
		":5:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"whole_assign",
		"go/tests/oracle/testdata/regexp_served_values/whole_assign.a",
		"true\n",
		":7:1: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"whole_destructuring",
		"go/tests/oracle/testdata/regexp_served_values/whole_destructuring.a",
		"true\n",
		":6:7: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"whole_destructuring_other",
		"go/tests/oracle/testdata/regexp_served_values/whole_destructuring_other.a",
		"1\n",
		":6:7: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"whole_entries",
		"go/tests/oracle/testdata/regexp_served_values/whole_entries.a",
		"1\n",
		":6:20: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"whole_reflect",
		"go/tests/oracle/testdata/regexp_served_values/whole_reflect.a",
		"true\n",
		":6:20: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"whole_spread",
		"go/tests/oracle/testdata/regexp_served_values/whole_spread.a",
		"true\n",
		":6:16: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"whole_values",
		"go/tests/oracle/testdata/regexp_served_values/whole_values.a",
		"1\n",
		":6:20: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"detached",
		"go/tests/oracle/testdata/regexp_structural/detached.a",
		"TypeError: Method RegExp.prototype.test called on incompatible receiver undefined\n",
		":5:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
}

func init() {
	for _, row := range regexpServedValueRows {
		if row.diagnostic == "" {
			fixtures = append(fixtures, struct {
				path            string
				lowers, checked bool
			}{row.path, true, false})
		}
	}
}

// Emptying the served table reds TestRegExpStructuralMethods/method and /optional.
// Removing the value stop reds detached and record here. Judging by a recorded view type
// again reds also_value: the second view lowers and native prints missing. Whole readers
// use the same program-wide rule, including an unrelated object's own test.
func TestRegExpServedValueRoads(test *testing.T) {
	test.Parallel()
	for _, row := range regexpServedValueRows {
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
			checked, loadError := load.Load([]string{path})
			if row.diagnostic != "" {
				stopError := loadError
				if stopError == nil {
					_, stopError = lower.Lower(context.Background(), checked)
				}
				if stopError == nil || stopError.Error() != path+row.diagnostic {
					test.Fatalf("want exact stop %q, got %v", row.diagnostic, stopError)
				}
				return
			}
			if loadError != nil {
				test.Fatal(loadError)
			}
			program, lowerError := lower.Lower(context.Background(), checked)
			if lowerError != nil {
				test.Fatal(lowerError)
			}
			native, binary := nativelyUncached(test, program)
			for name, got := range map[string]run{
				"sanitized":  native,
				"release":    released(test, program),
				"javascript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(truth, got); difference != "" {
					test.Errorf(
						"%s: %s: exit %d stdout %q stderr %q",
						name,
						difference,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if report := leaksUncached(test, program, binary); report != "" {
				test.Error(report)
			}
		})
	}
}
