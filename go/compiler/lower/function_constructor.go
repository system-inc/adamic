package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/fresh"
)

// tsc builds its nodes with function constructors handed out by objectAllocator `as any` (utilities.ts's
// Node, Token and Identifier, `function Node(this: Mutable<Node>, kind, pos, end)`, newed by baseNodeFactory.ts
// and the parser through a cache filled from a getter). Adamic's ruling on #837zjkt lowers that road, and no
// other:
//
//  1. A function constructor becomes a synthesized class. Its layout is its body's this writes, in body order,
//     and its body is the class's constructor, so the new lowers to a call of it (functionConstructorEligible,
//     buildFunctionConstructor). It has a class of its own and a static identity class, which is what the
//     constructor value is at run time.
//  2. The `as any` on a getter's operand, or the `typeof F & ReturnType<...>` adaptation 41 writes in its place
//     (allocatorIntersectionCast), is erased only as a road to a new callee: the arrow body of an allocator
//     literal's getter (allocatorGetterShape). Its value is a fresh object of the static identity
//     class, made by nothing else. Every other use of an any keeps its refusal; this one's stops are deferred
//     (deferAnyRoad) and given back when the road doesn't close.
//  3. The callee is proven by reach once lowering is done (checkFunctionConstructorRoads): every allocation
//     reaching a new's constructor value is one of its candidate function constructors, and an unknown reach
//     is NotYet at the new. newClassValue dispatches over the candidates by their identity classes.
//  4. The value is born as a checked view of the construct signature's return type, so every read through it
//     is checked. In .a the whole road stays refused.
//  5. A constructor whose prototype the program reads or writes is no candidate: that use makes it not new-only
//     (closedKindNewOnlyFunctions), so its cast keeps its refusal.
//  6. The allocator is sealed: a program that writes, aliases or hands on the allocator object, as
//     setObjectAllocator's Object.assign does when it's called, turns every such new NotYet.
//  7. The instance's layout follows its construction window (layFunctionConstructorWindows, #w8nanzw (B)):
//     a field every path writes before the object is seen stays present from the allocation, and a layout
//     holding one some path skips reserves every field Absent, each an own key at its first write.

// functionConstructor is a function declaration lowered as a synthesized class: its declaration, the type its
// this is declared as, its this writes in body order, its place in functionConstructorRoads' order, and once
// built, its class, its static identity class and its constructor function, -1 until then.
type functionConstructor struct {
	declaration *ast.Node
	thisType    *checker.Type
	writes      []*ast.Node
	index       int
	class       int
	static      int
	constructor int
}

// allocatorRoads is the program's admitted roads, found once: each eligible function constructor some
// admitted getter cast names, in the order the program's files name them, and the casts, getter arrows and
// allocator literals that road admits.
type allocatorRoads struct {
	constructors map[*ast.Symbol]*functionConstructor
	ordered      []*functionConstructor
	casts        map[*ast.Node]*functionConstructor
	arrows       map[*ast.Node]*functionConstructor
	literals     map[*ast.Node]bool
}

// functionConstructorNew is a new lowered through newClassValue with a function constructor among its candidates:
// the new, its dispatch function, whose first argument is the constructor value, and the candidates by their
// index in functionConstructorRoads' order.
type functionConstructorNew struct {
	node       *ast.Node
	dispatch   int
	candidates []int
}

// anyRoad is a stop an admitted road deferred: the cast's own refusal, or a relation's any, and whether it's the
// cast's, which is the stop main gave before the road was admitted.
type anyRoad struct {
	node *ast.Node
	stop error
	cast bool
}

// allocatorGetterArrowOf is the arrow an admitted cast is the expression body of.
func allocatorGetterArrowOf(cast *ast.Node) *ast.Node {
	site := cast
	for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
		site = site.Parent
	}
	return site.Parent
}

// functionConstructorWrites appends to writes every `this.name` target a function constructor's statements
// write, in source order across every branch, and is false when a statement is one eligibility refuses. It
// admits a `this.name = value` whose value doesn't hold this, and an if whose condition doesn't hold this, each
// branch a block of such statements or one of them. buildFunctionConstructor keeps each field's first write,
// and the window lays the order a path runs them in.
func functionConstructorWrites(statements []*ast.Node, writes []*ast.Node) ([]*ast.Node, bool) {
	gathered := writes
	for _, statement := range statements {
		switch statement.Kind {
		case ast.KindExpressionStatement:
			assignment := ast.SkipParentheses(statement.AsExpressionStatement().Expression)
			if assignment.Kind != ast.KindBinaryExpression ||
				assignment.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken {
				return nil, false
			}
			target := ast.SkipParentheses(assignment.AsBinaryExpression().Left)
			if target.Kind != ast.KindPropertyAccessExpression ||
				ast.SkipParentheses(target.AsPropertyAccessExpression().Expression).Kind != ast.KindThisKeyword ||
				!ast.IsIdentifier(target.Name()) {
				return nil, false
			}
			if containsThis(assignment.AsBinaryExpression().Right) {
				return nil, false
			}
			gathered = append(gathered, target)
		case ast.KindIfStatement:
			branching := statement.AsIfStatement()
			if containsThis(branching.Expression) {
				return nil, false
			}
			for _, branch := range []*ast.Node{branching.ThenStatement, branching.ElseStatement} {
				if branch == nil {
					continue
				}
				inside := []*ast.Node{branch}
				if branch.Kind == ast.KindBlock {
					inside = branch.AsBlock().Statements.Nodes
				}
				var admitted bool
				if gathered, admitted = functionConstructorWrites(inside, gathered); !admitted {
					return nil, false
				}
			}
		default:
			return nil, false
		}
	}
	return gathered, true
}

// allocatorGetterCall is, for a call through an allocator's getter, `allocator.getX()` with no arguments, never
// ?. or bound, the allocator's local and the index of the function constructor its getter's identity object is
// of, by allocators' fields. The callee is taken apart by ir.MethodCallee, so a getter call a narrowing or a
// non-null assertion checks is one too. It reads the callee's property spelling, never its targets: the graph
// can't bound a call through a property (ClosureTargets is Unknown there), and the allocator's seal is what
// names the getter that runs.
func allocatorGetterCall(value ir.Expression, allocators map[int]map[string]int) (int, int, bool) {
	receiver, name, ok := propertyClosureCall(value)
	if !ok {
		return 0, 0, false
	}
	constructor, isField := allocators[receiver][name]
	return receiver, constructor, isField
}

func propertyClosureCall(value ir.Expression) (int, string, bool) {
	call, isCall := value.(ir.CallClosure)
	if !isCall || len(call.Arguments) != 0 || call.Optional || call.Bound {
		return 0, "", false
	}
	property, _, isMethod := ir.MethodCallee(call.Closure)
	if !isMethod || property.Optional {
		return 0, "", false
	}
	read, isRead := property.Object.(ir.Read)
	return read.Local, property.Name, isRead
}

// functionConstructorUnsealed is the NotYet a new through an allocator the program writes, aliases or hands on
// takes: what reaches its constructor value isn't known.
const functionConstructorUnsealed = "a new of a function constructor through an allocator the program writes, aliases or hands on, so what reaches its constructor isn't known"

// windowLayout is a function constructor's instance fields laid by its construction window, and the first field
// no write inside the window stores, empty when the window writes every one. The fields stay as built, each
// present from the allocation, only where every path writes every field before the object is seen and in the
// fields' own order: then nothing looks before the writes, and Object.keys reads the layout's order, which is
// the first-write order every path took. Otherwise every field is reserved Absent
// (Adamic.md#shapes.optional-field-presence and Adamic.md#shapes.factory-unwritten-fields), so each becomes an own key
// as its first write runs, in the order the writes run, as V8's do, and a slot a path skipped stays absent, invisible
// to keys, in, spread and JSON.stringify, and stops the checked view's read where Node reads undefined. A field some
// path skips can't keep the present placeholder: a number slot's zero would read where Node reads undefined, and in and
// Object.keys would see it. Every field goes Absent, not only the skipped one, since a present slot is an own key from
// the allocation, ahead of a field written before it.
func windowLayout(fields []ir.Field, window fresh.Window) ([]ir.Field, string) {
	settled := window.Settled
	names := make([]string, 0, len(fields))
	for _, field := range fields {
		switch window.Writes(field.Name) {
		case fresh.WindowUnwritten:
			return nil, field.Name
		case fresh.WindowSomePaths:
			settled = false
		}
		names = append(names, field.Name)
	}
	if settled && slices.Equal(names, window.Order) {
		return fields, ""
	}
	laid := make([]ir.Field, 0, len(fields))
	for _, field := range fields {
		field.Absent, field.Uninitialized = true, true
		laid = append(laid, field)
	}
	return laid, ""
}
