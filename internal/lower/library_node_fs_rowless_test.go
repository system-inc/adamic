package lower

import (
	"errors"
	"strings"
	"testing"
)

// nodeFSRealpathClosureGuard is nodeFSDirectoryClosureABI's own words.
const nodeFSRealpathClosureGuard = "node:fs.realpathSync function value outside one string argument and string result"

// nodeFSRowlessShapes are the calls nodeFSDirectoryClosureABI refuses, each made through a generic parameter whose
// type names its type parameter, so the call is keyed by the parameter's instantiated type, which resolveCountTypes
// never counts and FunctionTypeTargets holds no row for, as tsc's forEachChild calls a ForEachChildFunction<X>
// (#wavembw, J-b15tndj). %s is the function value passed.
var nodeFSRowlessShapes = []struct{ name, source string }{
	{"two arguments", "type Two<T> = (path: string, extra?: T) => string;\nfunction callTwo<T>(f: Two<T>, extra: T): string {\n\treturn f('.', extra);\n}\nconsole.log(callTwo<'hex'>(%s, 'hex'));\n"},
	{"spread", "type Spread<T> = (path: string, ...rest: T[]) => string;\nfunction callSpread<T>(f: Spread<T>, rest: T[]): string {\n\treturn f('.', ...rest);\n}\nconsole.log(callSpread<'hex'>(%s, ['hex']));\n"},
	{"non-string result", "type Shown<T> = (path: string) => T;\nfunction callShown<T>(f: Shown<T>): T {\n\treturn f('.');\n}\nconst shown = callShown<string | number>(%s);\nconsole.log(typeof shown, String(shown));\n"},
}

// nodeFSRowlessStops lowers each program as main.ts and wants nodeFSDirectoryClosureABI's stop at where. An empty
// where is a position not yet measured, which only the words are held to.
func nodeFSRowlessStops(t *testing.T, programs []struct{ name, source, where string }) {
	t.Helper()
	for _, one := range programs {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			_, err := lowerSourceAs(t, one.source, ".ts")
			var gap *NotYet
			if !errors.As(err, &gap) || gap.What != nodeFSRealpathClosureGuard {
				t.Fatalf("want nodeFSDirectoryClosureABI's stop, %q, got %v", nodeFSRealpathClosureGuard, err)
			}
			if one.where != "" && gap.Where != one.where {
				t.Fatalf("stop at %s, want %s", gap.Where, one.where)
			}
		})
	}
}

// A realpathSync host closure that reaches a call keyed by a generic parameter's instantiated type is judged by the
// guard as any other call: the key has no row, so every host is a possible target, and the call's shape stops it
// (#wavembw). With the row read as the nil it is, no host was judged there.
func TestNodeFSRealpathRowlessCallStopsAtTheGuard(t *testing.T) {
	t.Parallel()
	const imports = "import { realpathSync } from 'node:fs';\n"
	nodeFSRowlessStops(t, []struct{ name, source, where string }{
		// TODO(Lower): each where from J-755r2pj's ROW lines.
		{"two arguments", imports + strings.Replace(nodeFSRowlessShapes[0].source, "%s", "realpathSync", 1), ""},
		{"spread", imports + strings.Replace(nodeFSRowlessShapes[1].source, "%s", "realpathSync", 1), ""},
		{"non-string result", imports + strings.Replace(nodeFSRowlessShapes[2].source, "%s", "realpathSync", 1), ""},
	})
}

// The same calls through a non-generic parameter, whose type is counted and has a row, stop as they did before the
// rowless case was judged (#wavembw).
func TestNodeFSRealpathRowedCallStopsAsBefore(t *testing.T) {
	t.Parallel()
	const imports = "import { realpathSync } from 'node:fs';\n"
	nodeFSRowlessStops(t, []struct{ name, source, where string }{
		// TODO(Lower): each where, and the words if a control stops elsewhere, from J-755r2pj's ROW lines.
		{"two arguments", imports + "function callTwo(f: (path: string, extra?: 'hex') => string, extra: 'hex'): string {\n\treturn f('.', extra);\n}\nconsole.log(callTwo(realpathSync, 'hex'));\n", ""},
		{"spread", imports + "function callSpread(f: (path: string, ...rest: 'hex'[]) => string, rest: 'hex'[]): string {\n\treturn f('.', ...rest);\n}\nconsole.log(callSpread(realpathSync, ['hex']));\n", ""},
		{"non-string result", imports + "function callShown(f: (path: string) => string | number): string | number {\n\treturn f('.');\n}\nconst shown = callShown(realpathSync);\nconsole.log(typeof shown, String(shown));\n", ""},
	})
}

// A program with no realpathSync host through the same generic roads still lowers: a rowless call refuses only
// where a host closure exists to be its target (#wavembw).
func TestNodeFSRowlessCallWithoutAHostLowers(t *testing.T) {
	t.Parallel()
	const own = "const own = (path: string, ...rest: unknown[]): string => `${path}:${rest.length}`;\n"
	for _, shape := range nodeFSRowlessShapes {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()
			if _, err := lowerSourceAs(t, own+strings.Replace(shape.source, "%s", "own", 1), ".ts"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
