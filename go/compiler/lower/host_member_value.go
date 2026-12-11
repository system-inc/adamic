package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// hostMemberValue is a read recv.m, as a value, of a method a program's interface or type literal
// declares (hostMemberReadable), which lowering let through where main stops it and checkHostMemberValues
// judges once lowering is done: read is the property access, object its receiver as lowering read it, or
// nil while lowering hasn't, and stop main's refusal of a method read as a value, unchanged. tsc saves its
// host's methods so before it patches them (program.ts:543, `const originalReadFile = host.readFile`),
// and calls or restores what it saved (#fj0vqtf wave 2). The deferral may only admit: every road that
// doesn't end in a value checkHostMemberValues admits ends in stop, but for a use outside the closed list,
// whose stop is checkHostMemberValues' own.
type hostMemberValue struct {
	read   *ast.Node
	object ir.Expression
	stop   error
}

// hostMemberValueJudge is what checkHostMemberValues judges one value's uses with: the value, the graph
// and stores checkHostMemberWrites built, the functions the member may hold as closures (known false where
// that can't be bounded), and the const bindings of the value already followed.
type hostMemberValueJudge struct {
	value     hostMemberValue
	graph     *allocationFlowGraph
	stores    map[int]ir.SetProperty
	functions []int
	known     bool
	seen      map[*ast.Symbol]bool
}

// hostMemberValueNamed is how a stop at a use of judge's value names it.
func hostMemberValueNamed(judge *hostMemberValueJudge) string {
	return sourceExpression(judge.value.read) + ", a method read as a value,"
}

// hostMemberValueOther names a use outside the closed list, held the use through any parentheses.
func hostMemberValueOther(held *ast.Node) string {
	if held.Kind == ast.KindShorthandPropertyAssignment {
		return "stored in an object's field"
	}
	if held.Parent == nil {
		return "used other than called"
	}
	switch parent := held.Parent; parent.Kind {
	case ast.KindCallExpression:
		if parent.AsCallExpression().Expression == held {
			return "called through ?."
		}
		return "passed as an argument"
	case ast.KindNewExpression:
		return "passed as an argument or constructed"
	case ast.KindReturnStatement, ast.KindArrowFunction:
		return "returned"
	case ast.KindPropertyAssignment:
		return "stored in an object's field"
	case ast.KindArrayLiteralExpression:
		return "stored in an array"
	case ast.KindExportSpecifier:
		return "exported"
	case ast.KindBinaryExpression:
		switch parent.AsBinaryExpression().OperatorToken.Kind {
		case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken, ast.KindEqualsEqualsToken,
			ast.KindExclamationEqualsToken:
			return "compared"
		}
	}
	return "used other than called"
}

// hostMemberOneSite is Compiler's one-site rule, which a restore and a .call of a host member value both
// answer to: a function reads its this's fields as its own literal's types, which another literal of one
// layout and one representation needn't share (a Circle at a.r, a Square at b.r), so the value goes only
// where every site, source's, the value read's reach, and target's, the object it's handed to as this, is
// one and the same. It gives that site, read's first, and whether every site is it. A side whose known
// reach holds no site at all has no literal to compare, so it fails closed: no program is known to reach
// that, and none is pinned.
func hostMemberOneSite(source, target ir.AllocationSet) (int, bool) {
	if len(source.Sites) == 0 || len(target.Sites) == 0 {
		return 0, false
	}
	site := source.Sites[0]
	for _, other := range append(append([]int{}, source.Sites...), target.Sites...) {
		if other != site {
			return site, false
		}
	}
	return site, true
}

// hostMemberLayoutMisfit says why hostMemberLayout didn't admit, by the field it gave.
func hostMemberLayoutMisfit(field string) string {
	if field == "" {
		return "whose function uses this other than to read or write its fields"
	}
	return "whose function reads this." + field + ", which the objects it's called on don't all hold at one place"
}
