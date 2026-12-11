package oracle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

var regexpStructuralSideRows = []struct{ name, stdout, diagnostic string }{
	{
		"copy",
		"TypeError: Method RegExp.prototype.exec called on incompatible receiver #<Object>\n",
		":3:7: error TS2375: Type '{ test: ((text: string) => boolean) | undefined; }' is not assignable to type 'Maybe' with 'exactOptionalPropertyTypes: true'. Consider adding 'undefined' to the types of the target's properties.\n  Types of property 'test' are incompatible.\n    Type '((text: string) => boolean) | undefined' is not assignable to type '(text: string) => boolean'.\n      Type 'undefined' is not assignable to type '(text: string) => boolean'.",
	},
	{
		"call",
		"true\n",
		":5:20: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{"bind", "true\n", ":5:20: stage 0 can't lower a call through ?. (an optional call) yet"},
	{
		"apply",
		"true\n",
		":5:20: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"typeof",
		"function\n",
		":5:20: stage 0 can't lower a presence test of optional member test whose receiver may hold a value the program didn't build as a plain object literal (no reaching allocation established; untracked source ir.RegExpNew) yet",
	},
	{
		"identity",
		"true\n",
		":5:20: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{"optional_last_index", "true\nfalse\ntrue\n", ""},
	{"required_last_index", "true\nfalse\ntrue\n", ""},
	{"array", "true\n", ":5:13: stage 0 can't lower an array of boolean | undefined yet"},
	{"generic", "true\n", ""},
	{"narrowed", "true\n", ""},
	{
		"impostor",
		"undefined\nno test\n",
		":2:20: error TS2353: Object literal may only specify known properties, and 'source' does not exist in type 'Maybe'.",
	},
	{
		"copy_narrowed",
		"TypeError: Method RegExp.prototype.exec called on incompatible receiver #<Object>\n",
		":5:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"impostor_undefined",
		"undefined\nno test\n",
		":5:18: Adamic 0.1 refuses a value of type { source: string; flags: string; lastIndex: number; test: undefined; } seen as Maybe, which can write ((text: string) => boolean) | undefined where undefined is read; make the wider type readonly (readonly T[], ReadonlyMap, readonly fields), which can't write; or copy the value ([...items], { ...item }) (adamic/invariant-mutable)",
	},
	{"array_string", "true\n", ""},
	{"impostor_readonly", "undefined\nno test\n", ""},
	{
		"required_bound",
		"true\n",
		":5:11: stage 0 can't lower test read as a value, in a program where a RegExp reaches a view naming test, which Adamic can't give a receiver to yet",
	},
	{
		"subclass_required",
		"true\n",
		":4:9: stage 0 can't lower a computed class base; name the base class directly yet",
	},
	{
		"subclass_optional",
		"has test\ntrue\n",
		":4:9: stage 0 can't lower a computed class base; name the base class directly yet",
	},
	{
		"override_required",
		"false\n",
		":4:9: stage 0 can't lower a computed class base; name the base class directly yet",
	},
	{
		"override_optional",
		"has test\nfalse\n",
		":14:5: Adamic 0.1 refuses a value of type R seen as Maybe, whose method test becomes a writable field: a write of ((text: string) => boolean) | undefined would replace a method of type (_text: string) => boolean; make test readonly in the type it's seen as (readonly test: ...), or declare it there as a method, which isn't written (adamic/invariant-mutable)",
	},
	{
		"task_passed_maybe",
		"true,true\n",
		":6:25: Adamic 0.1 refuses parallelMap items are not shareable: Maybe.test is a mutable field; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{
		"task_captured_maybe",
		"true,true\n",
		":7:46: Adamic 0.1 refuses task capture 'v' is not shareable: v.test is a mutable field; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{
		"task_readonly_maybe",
		"true,true\n",
		":7:46: Adamic 0.1 refuses task capture 'v' is not shareable: v.test is a function whose captures are not known; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{
		"task_passed_tester",
		"true,true\n",
		":6:47: Adamic 0.1 refuses parallelMap work writes state another task can reach: work calls a method whose complete dispatch hierarchy isn't proven; keep work and everything it calls pure; write only task locals and fresh objects",
	},
	{
		"task_captured_tester",
		"true,true\n",
		":7:46: Adamic 0.1 refuses parallelMap work writes state another task can reach: work calls a method whose complete dispatch hierarchy isn't proven; keep work and everything it calls pure; write only task locals and fresh objects",
	},
	{
		"task_readonly_tester",
		"true,true\n",
		":7:46: Adamic 0.1 refuses task capture 'v' is not shareable: v.test is a function whose captures are not known; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{
		"task_actual",
		"true,true\n",
		":10:44: Adamic 0.1 refuses task capture 'r' is not shareable: r has a type the compiler cannot see the whole of; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{
		"task_passed_maybe_global",
		"true,true\n",
		":6:25: Adamic 0.1 refuses parallelMap items are not shareable: Maybe.test is a mutable field; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{
		"task_captured_maybe_global",
		"true,false\n",
		":7:46: Adamic 0.1 refuses task capture 'v' is not shareable: v.test is a mutable field; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{
		"task_readonly_maybe_global",
		"true,false\n",
		":7:46: Adamic 0.1 refuses task capture 'v' is not shareable: v.test is a function whose captures are not known; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{
		"task_passed_tester_global",
		"true,true\n",
		":6:47: Adamic 0.1 refuses parallelMap work writes state another task can reach: work calls a method whose complete dispatch hierarchy isn't proven; keep work and everything it calls pure; write only task locals and fresh objects",
	},
	{
		"task_captured_tester_global",
		"true,false\n",
		":7:46: Adamic 0.1 refuses parallelMap work writes state another task can reach: work calls a method whose complete dispatch hierarchy isn't proven; keep work and everything it calls pure; write only task locals and fresh objects",
	},
	{
		"task_readonly_tester_global",
		"true,false\n",
		":7:46: Adamic 0.1 refuses task capture 'v' is not shareable: v.test is a function whose captures are not known; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{
		"task_actual_global",
		"true,false\n",
		":10:44: Adamic 0.1 refuses task capture 'r' is not shareable: r has a type the compiler cannot see the whole of; make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)",
	},
	{"task_identity", "true,true\ntrue\ntrue\n", ""},
	{"task_identity_global", "true,true\ntrue\nfalse\n", ""},
}

func init() {
	for _, row := range regexpStructuralSideRows {
		if row.diagnostic == "" {
			fixtures = append(fixtures, struct {
				path            string
				lowers, checked bool
			}{regexpStructuralSidePath(row.name), true, false})
		}
	}
}

func regexpStructuralSidePath(name string) string {
	return "go/tests/oracle/testdata/regexp_structural_side/" + name + ".a"
}

// Each road is held to Node, or to its exact checker or lowering stop. The raw source runner
// also observes checker-rejected programs: the ordinary cached Node runner checks their imports.
// Subclass allocation and stateful task calls keep their existing named stops. Identity-only
// tasks carry the opaque value without reading lastIndex; main calls test after map completion.
// Copied, bound and identity reads now keep the served-view value stop; calls and task
// identity comparisons keep their measured behavior without handing out a prototype function.
func TestRegExpStructuralSideRoads(test *testing.T) {
	test.Parallel()
	for _, row := range regexpStructuralSideRows {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, regexpStructuralSidePath(row.name)))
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

func TestRegExpClosureEntryStaysDirect(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile(filepath.Join(repository, "go/compiler/javascript/javascript.go"))
	if readError != nil {
		test.Fatal(readError)
	}
	const direct = "const adamicCall = (closure, values) => closure.code(closure, values);"
	if !strings.Contains(string(source), direct) {
		test.Fatal("the ordinary closure entry must not inspect RegExp.prototype.test")
	}
}
