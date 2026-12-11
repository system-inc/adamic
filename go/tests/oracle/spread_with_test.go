package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// spreadWithAgreeing are the literals #xy74m5x stopped that lower to adamic_object_spread_with (#k7g6f9h): an
// overwrite of another kind than the source's slot, one the source's type makes optional, and one it doesn't
// declare, with the width a { readonly a: number } may hold beside it. Each is held to its pinned output and to
// Node, through Object.keys, JSON.stringify, for-in and a later read where the program prints them. graph marks
// Memory's three graph-program pins, whose counted build must also end with nothing held in a region.
var spreadWithAgreeing = []struct {
	path, want string
	graph      bool
}{
	{
		"spread_with/width_extra.ts",
		"a,extra,k\n{\"a\":1,\"extra\":2,\"k\":5}\n1 5\n{\"a\":1,\"extra\":2,\"k\":5}\n",
		false,
	},
	{
		"spread_with/kind_change.ts",
		"k,label\n{\"k\":\"ten\",\"label\":\"one\"}\nstring ten one\n{\"k\":5,\"n\":2}\nnumber 7\n",
		false,
	},
	{
		"spread_with/optional_absent.ts",
		"a,z,k\n{\"a\":1,\"z\":3,\"k\":\"set\"}\n1 set 3\na,k,z\n{\"a\":1,\"k\":\"set\",\"z\":3}\n1 set 3\n",
		false,
	},
	{
		"spread_with/resolver_245.ts",
		"path,extension,packageId,resolvedUsingTsExtension,originalPath\n/b.ts .ts undefined /c.ts false\npath,extension,packageId,originalPath,resolvedUsingTsExtension\n/b.ts .ts undefined /c.ts false\npath,extension,packageId,resolvedUsingTsExtension\n/a.ts .ts undefined undefined false\n",
		false,
	},
	{
		"spread_with/resolver_279.ts",
		"resolvedModule,failedLookupLocations,affectingLocations,resolutionDiagnostics\n{\"resolvedModule\":{\"resolvedFileName\":\"/a.ts\"},\"failedLookupLocations\":[\"/x\",\"/y\"],\"resolutionDiagnostics\":[{\"messageText\":\"m\"}]}\nresolvedModule,alternateResult,failedLookupLocations,affectingLocations,resolutionDiagnostics\n{\"alternateResult\":\"/alt\",\"failedLookupLocations\":[\"/y\"],\"resolutionDiagnostics\":[{\"messageText\":\"m\"}]}\nmissing\n",
		false,
	},
	{"spread_with/uniform.ts", "10 0 7 1\n", false},
	{"spread_with/effect_order.ts", "1 2 5\n", false},
	{"spread_with/backstop_plain.ts", "{\"tag\":2,\"k\":1}\nend\n", false},
	{"spread_with/backstop_class.ts", "x,y,k\n{\"x\":1,\"y\":2,\"k\":1}\nend\n", false},
	{"spread_with/graph_member.ts", "b a b a\n", true},
	{"spread_with/graph_fresh.ts", "b fresh b\n", true},
	{"spread_with/graph_string.ts", "xx a xx\n", true},
	// #xy74m5x's own rows, which its stop held until a spread built its own layout.
	{"spread_overwrite/number_present.ts", "undefined\n", false},
	{"spread_overwrite/optional_string.ts", "true\nundefined\ntrue\nundefined\n", false},
	{"spread_overwrite/optional_number.ts", "true\nundefined\ntrue\nundefined\n", false},
	{"spread_overwrite/width.ts", "1 5\n", false},
	{"spread_overwrite/width_method.ts", "1 5\n", false},
	{"typed_presence/copied-empty-object.ts", "undefined\nundefined\n", false},
	// A source that may be undefined: the primitive makes undefined an empty source, as Node's { ...undefined } is.
	{"spread_overwrite/number_source.ts", "undefined\nundefined\n", false},
	{"typed_presence/65-leading-overwrite.ts", "true\nundefined\ntrue\nundefined\n", false},
	// A class whose accessors are all on its prototype: Node's spread copies own enumerable keys only, so the
	// accessor is never copied, natively either (#vjvcnnj's narrowing).
	{"spread_with/accessor_type.ts", "t 1\n", false},
	{"spread_with/accessor_getter.ts", "t 1\n20\n", false},
	{"spread_with/accessor_setter.ts", "true\ng 1\n", false},
}

// Each SpreadWith literal lowers and agrees with Node natively, released and sanitized with the leak check, on the
// counted build with its counts balanced, and on the JavaScript backend. Its C calls adamic_object_spread_with, so
// a row can't pass through the copy it replaced, and a graph row is a graph program that adopts the result.
func TestSpreadWithAgrees(test *testing.T) {
	test.Parallel()
	for _, pin := range spreadWithAgreeing {
		test.Run(pin.path, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", pin.path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || string(truth.stdout) != pin.want {
				test.Fatalf(
					"Node: exit %d, stdout %q, want %q, stderr %q",
					truth.exitCode,
					truth.stdout,
					pin.want,
					truth.stderr,
				)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			code := native.C(program)
			if !strings.Contains(code, "adamic_object_spread_with(") {
				test.Fatal("the C never calls adamic_object_spread_with")
			}
			if pin.graph && (len(program.GraphTypes) == 0 || !strings.Contains(code, "adamic_graph_adopt_owned(")) {
				test.Fatalf("not a graph program that adopts: %d graph types", len(program.GraphTypes))
			}
			test.Run("native", func(test *testing.T) {
				test.Parallel()
				got := releasedUncached(test, program)
				if difference := disagreement(truth, got); difference != "" {
					test.Errorf("%s: exit %d, stdout %q, stderr %q", difference, got.exitCode, got.stdout, got.stderr)
				}
			})
			test.Run("sanitized", func(test *testing.T) {
				test.Parallel()
				got, leaked, comparable := nativelyCheckingLeaks(test, program, true)
				if leaked != "" {
					test.Errorf("leaks: %s", leaked)
				}
				if !comparable {
					return
				}
				if difference := disagreement(truth, got); difference != "" {
					test.Errorf("%s: exit %d, stdout %q, stderr %q", difference, got.exitCode, got.stdout, got.stderr)
				}
			})
			test.Run("counted", func(test *testing.T) {
				test.Parallel()
				binary := filepath.Join(test.TempDir(), "counted")
				if buildError := native.Build(code, binary, native_runtime.Options{Count: true}); buildError != nil {
					test.Fatal(buildError)
				}
				got := execute(test, binary)
				if report := leak_check.Unbalanced(leakRun(got)); report != "" {
					test.Errorf("counts: %s", report)
				}
				if string(got.stdout) != pin.want {
					test.Errorf("got stdout %q", got.stdout)
				}
				match := leak_check.CountsLine.FindSubmatch(got.stderr)
				if match == nil {
					return
				}
				test.Logf("counts: allocations %s, frees %s, in regions %s", match[1], match[2], match[6])
				if pin.graph && string(match[6]) != "0" {
					test.Errorf("in regions %s at exit, want 0", match[6])
				}
			})
			test.Run("javascript", func(test *testing.T) {
				test.Parallel()
				got := onJavaScriptBackend(test, program)
				if difference := disagreement(truth, got); difference != "" {
					test.Errorf("%s: exit %d, stdout %q, stderr %q", difference, got.exitCode, got.stdout, got.stderr)
				}
			})
		})
	}
}

// What keeps its stop, each where and in the words it stops: a SpreadWith literal whose source may hold an accessor
// as an own key, an object literal's, stops by the accessor registry, since adamic_object_spread_with passes over
// an accessor that Node's spread runs and copies (spreadAccessorClass); and one whose source's view may hold a
// library type's storage, an array or a typed array, is refused by checkLibrarySpreads; a Map or a Set stops earlier,
// where it's passed into a collection view its spread uses past its members (#8vcnjma); and a Node host value or a
// function (#ppkjh2p) stops where it's passed to a plain object type, so those storages never reach the run-time stop
// (TestSpreadWithSourceBackstop). If a stop
// goes missing, the program is run natively under the sanitizers and its run is part of the failure.
func TestSpreadWithStops(test *testing.T) {
	test.Parallel()
	const accessor = "which adamic_object_spread_with doesn't copy yet (#vjvcnnj)"
	const library = "an object spread through a view that may hold library class "
	const collection = "passed into the parameter source, which its function uses other than by size, has, keys, forEach and clear (#8vcnjma)"
	// An accessor row's words end the stop's, naming what reaches it. A refused row is checkLibrarySpreads' Refused,
	// every other a NotYet.
	for _, pin := range []struct {
		file, node, at, words string
		ends, refused         bool
	}{
		{
			"spread_with/accessor_literal.ts",
			"l 1\n3\n",
			"...source",
			accessor + ", an object literal with accessors among them",
			true,
			false,
		},
		{
			"spread_with/backstop_array.ts",
			"{\"length\":2,\"k\":1}\n{\"0\":1,\"1\":2,\"k\":1}\n",
			"...source",
			library + "Array",
			false,
			true,
		},
		{
			"spread_with/backstop_typed_array.ts",
			"{\"length\":2,\"k\":1}\n{\"0\":0,\"1\":0,\"k\":1}\n",
			"...source",
			library + "Uint8Array",
			false,
			true,
		},
		{"spread_with/backstop_map.ts", "{\"size\":2,\"k\":1}\n{\"k\":1}\n", "new Map<", collection, false, false},
		{"spread_with/backstop_set.ts", "{\"size\":2,\"k\":1}\n{\"k\":1}\n", "new Set<", collection, false, false},
		{
			"spread_with/backstop_host.ts",
			"number\nnumber\n",
			"process.memoryUsage())",
			"a host object of type MemoryUsage seen as",
			false,
			false,
		},
		{
			"spread_with/backstop_closure.ts",
			"{\"length\":2,\"k\":1}\n{\"k\":1}\nend\n",
			"(first: number",
			"a function value of type (first: number, second: number) => number seen as { readonly length: number; }, an object type without a call signature",
			false,
			false,
		},
	} {
		test.Run(pin.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", pin.file))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if disagreement(run{stdout: []byte(pin.node)}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			want, spreadOverwriteLocationError := spreadOverwriteLocation(path, pin.at)
			if spreadOverwriteLocationError != nil {
				test.Fatal(spreadOverwriteLocationError)
			}
			program, loweredError := lowered(test, path)
			if loweredError == nil {
				native, _ := natively(test, program)
				test.Fatalf(
					"lowered; want a stop at %s saying %q. Sanitized native: exit %d, stdout %q, stderr %q",
					want,
					pin.words,
					native.exitCode,
					native.stdout,
					native.stderr,
				)
			}
			if pin.refused {
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) ||
					refused.Where != want ||
					!strings.Contains(loweredError.Error(), pin.words) {
					test.Fatalf("got %v; want a refusal saying %q at %s", loweredError, pin.words, want)
				}
				return
			}
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) {
				test.Fatalf("want a NotYet, got %v", loweredError)
			}
			if notYet.Where != want ||
				!strings.Contains(loweredError.Error(), pin.words) ||
				pin.ends && !strings.HasSuffix(notYet.What, pin.words) {
				test.Fatalf("got %q at %s; want %q at %s", loweredError.Error(), notYet.Where, pin.words, want)
			}
		})
	}
}

// A SpreadWith literal's source stored as anything but a plain object or a class instance is the ruled run-time
// NotYet (Adamic on #k7g6f9h, under #7fg2fp3's form, a positive test on both backends): Node copies its own
// enumerable keys and runs on, and both backends print exactly Node's output up to the spread, then stop, exit 70,
// with ir.SpreadWithSourceStop whole. The storage lowering can't see at the spread is a tuple held in a union with a
// plain object type: seen alone as a plain object type a tuple stops where it's passed, and a length view would fit
// console.log's function type and be refused; the rest stop at compile time (TestSpreadWithStops). Native runs
// sanitized, ASan with UBSan, so a source read as an object's storage fails there loudly instead. backstop_plain.ts and
// backstop_class.ts, a plain object and an accessor-free class instance through such a type, agree
// (TestSpreadWithAgrees).
func TestSpreadWithSourceBackstop(test *testing.T) {
	test.Parallel()
	for _, pin := range []struct{ file, before, node string }{
		{"backstop_tuple.ts", "a,k 1\n", "0,1,k 1\nend\n"},
	} {
		test.Run(pin.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/spread_with", pin.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || string(truth.stdout) != pin.before+pin.node {
				test.Fatalf("Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			sanitized, _ := natively(test, program)
			stop := "adamic: panic: " + ir.SpreadWithSourceStop + "\n"
			for name, got := range map[string]run{
				"native":     sanitized,
				"javascript": onJavaScriptBackend(test, program),
			} {
				if got.exitCode != 70 || string(got.stdout) != pin.before || string(got.stderr) != stop {
					test.Errorf(
						"%s: exit %d, stdout %q, stderr %q; want exit 70, stdout %q, stderr %q",
						name,
						got.exitCode,
						got.stdout,
						got.stderr,
						pin.before,
						stop,
					)
				}
			}
		})
	}
}

// A read of a prototype getter's name from a SpreadWith literal's copy, or from a copy of that copy, stops as
// #7mjgxkc's copy reads do (spreadCopyRead): built is a Sized seen as Source, so inner = { ...built, extra: 1 } and
// { ...inner } each hold no weight though Source says they do (Memory's pin on #k7g6f9h). The copy of the copy is
// judged through its source, since its own spread sees inner's type, which holds extra and so no Sized
// (spreadWithSourceGetter). Mutant: the walk through a SpreadWith literal dropped lowers getter_copy_of_copy.ts.
func TestSpreadWithGetterReads(test *testing.T) {
	test.Parallel()
	for _, pin := range []struct{ file, stop string }{
		{
			"getter_spread_with.ts",
			"a read of weight from { ...built, extra: 1 }, a spread's copy of a Sized instance, whose weight is a getter on its prototype",
		},
		{
			"getter_copy_of_copy.ts",
			"a read of weight from { ...inner }, a spread's copy of a spread that copied a Sized instance, whose weight is a getter on its prototype",
		},
	} {
		test.Run(pin.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/spread_with", pin.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if disagreement(run{stdout: []byte("number\nundefined undefined\n")}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError == nil {
				native, _ := natively(test, program)
				test.Fatalf(
					"lowered; want a stop saying %q. Sanitized native: exit %d, stdout %q, stderr %q",
					pin.stop,
					native.exitCode,
					native.stdout,
					native.stderr,
				)
			}
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) || !strings.Contains(loweredError.Error(), pin.stop) {
				test.Fatalf("want a NotYet saying %q, got %v", pin.stop, loweredError)
			}
		})
	}
}

// The neighbors whose fields each land in the slot their spread brings keep the copy, as on main: no SpreadWith
// literal, so the census moves only the literals #xy74m5x stopped.
func TestSpreadWithLeavesNeighbors(test *testing.T) {
	test.Parallel()
	for _, file := range []string{"spread_overwrite/neighbors.ts", "spread_overwrite/string_source.ts"} {
		test.Run(file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", file))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			if strings.Contains(native.C(program), "adamic_object_spread_with(") {
				test.Error("a neighbor calls adamic_object_spread_with")
			}
		})
	}
}
