package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// nodeFileSystemRealpathClosureGuard is nodeFSDirectoryClosureABI's own words.
const nodeFileSystemRealpathClosureGuard = "node:fs.realpathSync function value outside one string argument and string result"

// nodeFileSystemRowlessHostSource holds realpathSync as a const, the one road a realpathSync host closure is admitted
// by. Its declaration's initializer is where the hand-built host record below points.
const nodeFileSystemRowlessHostSource = "import { realpathSync } from 'node:fs';\nconst resolve = realpathSync;\nconsole.log(resolve('.'));\n"

// nodeFileSystemRowlessKey is a function type id no count target has, a key FunctionTypeTargets holds no row for unless
// a test gives it one.
const nodeFileSystemRowlessKey = 1 << 30

// nodeFileSystemRowlessLowering is a lowering holding a realpathSync host wrapper, function 0, whose body is exactly
// the host call nodeFSDirectoryClosureABI looks for, with a closure record for it, and function 1, which calls its
// parameter, a function value ClosureTargets can't bound, keyed by nodeFsRowlessKey with two arguments. rows is
// FunctionTypeTargets. It gives the lowering and the host record's node.
func nodeFileSystemRowlessLowering(test *testing.T, rows map[int][]int) (*lowering, *ast.Node) {
	test.Helper()
	program, check, _ := viewedElementsProgram(
		test,
		writeAgreementSource(test, "main.ts", nodeFileSystemRowlessHostSource),
	)
	host := countTypeClassesFind(program.Files()[0], func(node *ast.Node) bool {
		return ast.IsIdentifier(node) &&
			node.Text() == "realpathSync" &&
			node.Parent != nil &&
			node.Parent.Kind == ast.KindVariableDeclaration
	})
	if host == nil {
		test.Fatal("the fixture holds no const initialized with realpathSync")
	}
	result := &ir.Program{
		Strings: []string{"."},
		Locals:  []ir.Local{{Name: "path", Type: ir.String, Function: 0}, {Name: "f", Type: ir.Closure, Function: 1}},
		Functions: []ir.Function{
			{
				Name:       "node_realpath",
				Parameters: []int{0},
				Returns:    ir.String,
				Closure:    true,
				MayThrow:   true,
				Body: []ir.Statement{ir.Return{Value: ir.NodeHostCall{
					Module:    "node:fs",
					Member:    "realpathSync",
					Arguments: []ir.Expression{ir.Read{Local: 0, Of: ir.String}},
					Returns:   ir.String,
					Throws:    true,
				}}},
			},
			{
				Name:       "callTwo",
				Parameters: []int{1},
				Returns:    ir.String,
				Body: []ir.Statement{ir.Return{Value: ir.CallClosure{
					Closure:      ir.Read{Local: 1, Of: ir.Closure},
					Arguments:    []ir.Expression{ir.StringConstant{Index: 0}, ir.StringConstant{Index: 0}},
					FunctionType: nodeFileSystemRowlessKey,
					Returns:      ir.String,
				}}},
			},
		},
		FunctionTypeTargets: rows,
	}
	lowering := &lowering{program: program, checker: check, result: result, this: -1, functionIndex: -1}
	lowering.closureRecords = []closureRecord{{proven: check.GetTypeAtLocation(host), function: 0, node: host}}
	// A parameter's read is a value ClosureTargets can't bound, so the guard reads the call's key (#wavembw).
	returned, isReturn := result.Functions[1].Body[0].(ir.Return)
	if !isReturn {
		test.Fatal("callTwo's body doesn't start with its return")
	}
	if !result.ClosureTargets(returned.Value).Unknown {
		test.Fatal("ClosureTargets bounds the call through a parameter, so the guard never reads its key")
	}
	return lowering, host
}

// A realpathSync host closure is judged at a call ClosureTargets can't bound whose key has no FunctionTypeTargets
// row, such as a generic parameter's instantiated type, which resolveCountTypes never counts: every host is a possible
// target there, so the call's two arguments stop it with the guard's words, at the host (#wavembw, J-b15tndj). No
// source reaches this today (J-755r2pj: every road realpathSync is passed by stops earlier, at
// nodeRealpathReferenceRefusal), so the lowering is built by hand.
func TestNodeFileSystemRealpathRowlessCallStopsAtTheGuard(test *testing.T) {
	test.Parallel()
	lowering, host := nodeFileSystemRowlessLowering(test, nil)
	nodeFileSystemDirectoryClosureAbiError := lowering.nodeFileSystemDirectoryClosureAbi()
	var gap *NotYet
	if !errors.As(nodeFileSystemDirectoryClosureAbiError, &gap) || gap.What != nodeFileSystemRealpathClosureGuard {
		test.Fatalf(
			"want nodeFSDirectoryClosureABI's stop, %q, got %v",
			nodeFileSystemRealpathClosureGuard,
			nodeFileSystemDirectoryClosureAbiError,
		)
	}
	if where := lowering.program.Where(host); gap.Where != where {
		test.Fatalf("stop at %s, want the host's %s", gap.Where, where)
	}
}

// A present row stays what the guard reads: one that excludes the host gives the call no host to judge, so the same
// call doesn't stop, and one that holds it stops it as the rowless call does (#wavembw).
func TestNodeFileSystemRealpathRowedCallReadsItsRow(test *testing.T) {
	test.Parallel()
	excluded, _ := nodeFileSystemRowlessLowering(test, map[int][]int{nodeFileSystemRowlessKey: {1}})
	nodeFileSystemDirectoryClosureAbiError := excluded.nodeFileSystemDirectoryClosureAbi()
	if nodeFileSystemDirectoryClosureAbiError != nil {
		test.Fatalf("a row without the host stopped the call: %v", nodeFileSystemDirectoryClosureAbiError)
	}
	held, _ := nodeFileSystemRowlessLowering(test, map[int][]int{nodeFileSystemRowlessKey: {0}})
	var gap *NotYet
	if nodeFileSystemDirectoryClosureAbiError := held.nodeFileSystemDirectoryClosureAbi(); !errors.As(
		nodeFileSystemDirectoryClosureAbiError,
		&gap,
	) || gap.What != nodeFileSystemRealpathClosureGuard {
		test.Fatalf(
			"a row holding the host: want nodeFSDirectoryClosureABI's stop, %q, got %v",
			nodeFileSystemRealpathClosureGuard,
			nodeFileSystemDirectoryClosureAbiError,
		)
	}
}

// What protects a rowless call from source today: realpathSync passed through a generic parameter stops where it's
// passed, at nodeRealpathReferenceRefusal, before any call through the parameter is judged (J-755r2pj measured the
// words and the position). A loosening of that rule shows here, and the guard's rowless arm is what's left.
func TestNodeFileSystemRealpathThroughAGenericParameterStopsWhereItIsPassed(test *testing.T) {
	test.Parallel()
	const source = "import { realpathSync } from 'node:fs';\ntype Two<T> = (path: string, extra?: T) => string;\nfunction callTwo<T>(f: Two<T>, extra: T): string {\n\treturn f('.', extra);\n}\nconsole.log(callTwo<'hex'>(realpathSync, 'hex'));\n"
	const words = "can't lower node:fs.realpathSync.native as a value is admitted only as a const called with one path; this use is passed as an argument"
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var gap *NotYet
	if !errors.As(lowerSourceAsError, &gap) || !strings.Contains(lowerSourceAsError.Error(), words) {
		test.Fatalf("want nodeRealpathReferenceRefusal's stop, %q, got %v", words, lowerSourceAsError)
	}
	if !strings.HasSuffix(gap.Where, "main.ts:6:28") {
		test.Fatalf("stop at %s, want main.ts:6:28, where realpathSync is passed", gap.Where)
	}
}

// A program with no realpathSync host, a user closure called through a generic parameter with a spread, still
// lowers: a rowless call refuses only where a host closure exists to be its target (#wavembw, J-755r2pj, where it
// lowered and agreed with Node).
func TestNodeFileSystemRowlessCallWithoutAHostLowers(test *testing.T) {
	test.Parallel()
	const source = "const own = (path: string, ...rest: unknown[]): string => `${path}:${rest.length}`;\ntype Spread<T> = (path: string, ...rest: T[]) => string;\nfunction callSpread<T>(f: Spread<T>, rest: T[]): string {\n\treturn f('.', ...rest);\n}\nconsole.log(callSpread<'hex'>(own, ['hex']));\n"
	if _, lowerSourceAsError := lowerSourceAs(test, source, ".ts"); lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
}
