package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// A narrowing outlives a call. The checker narrows undefined out of a variable at a check (if
// (chain !== undefined)) or an assignment, and keeps the narrowing across a call that assigns the
// variable again, since it doesn't look inside the call:
//
//	let chain: Link | undefined = { value: 1 };
//	function drop(): void { chain = undefined; }
//	if (chain !== undefined) { drop(); console.log(`${chain.value}`); }
//
// Node throws a TypeError there, and native read through a null pointer; with a number | undefined,
// Node computed with undefined (NaN) and native printed a number that was never there. So a read
// used as the present type is checked, the same in both backends. Observations and slots that
// accept undefined keep the value as it is.

// narrowedAway reports whether node, a variable or a field, reads a value whose declared type has
// undefined in it while its type here doesn't. Array reads may also be past the current end.
func (lowering *lowering) narrowedAway(node *ast.Node) bool {
	if node.Kind == ast.KindElementAccessExpression {
		receiver := lowering.checker.GetNonNullableType(
			lowering.checker.GetTypeAtLocation(node.AsElementAccessExpression().Expression),
		)
		if lowering.isArrayType(receiver) {
			// Even T[] can read undefined after pop, or at an index past its end.
			return !lowering.includesUndefined(lowering.checker.GetTypeAtLocation(node))
		}
	}
	at := node
	if node.Kind == ast.KindPropertyAccessExpression {
		at = node.Name()
	}
	symbol := lowering.checker.GetSymbolAtLocation(at)
	if symbol == nil {
		return false
	}
	declared, here := lowering.checker.GetTypeOfSymbol(symbol), lowering.checker.GetTypeAtLocation(node)
	return (lowering.includesUndefined(declared) && !lowering.includesUndefined(here)) ||
		(lowering.includesNull(declared) && !lowering.includesNull(here))
}

// defined checks a reference the checker narrowed undefined out of. Read through a property next,
// it throws the TypeError JavaScript throws there, word for word; anywhere else, panics with Adamic's
// own words, since JavaScript would go on with undefined in a place typed not to hold it.
func (lowering *lowering) defined(node *ast.Node, value ir.Expression) ir.Expression {
	if !value.Type().IsReference() ||
		value.Type() == ir.Union ||
		!lowering.narrowedAway(node) ||
		lowering.acceptsUndefined(node) ||
		optionalReceiver(node) {
		return value
	}
	null := false
	at := node
	if node.Kind == ast.KindPropertyAccessExpression {
		at = node.Name()
	}
	symbol := lowering.checker.GetSymbolAtLocation(at)
	if symbol != nil {
		null = lowering.includesNull(lowering.checker.GetTypeOfSymbol(symbol))
	}
	absent := "undefined"
	if null {
		absent = "null"
	}
	message := absent + " where the checker narrowed it away: a call since the narrowing put it back"
	at = node
	for at.Parent != nil && at.Parent.Kind == ast.KindParenthesizedExpression {
		at = at.Parent
	}
	if parent := at.Parent; parent != nil &&
		parent.Kind == ast.KindPropertyAccessExpression &&
		parent.AsPropertyAccessExpression().Expression == at {
		if written := parent.Parent; written != nil &&
			written.Kind == ast.KindBinaryExpression &&
			written.AsBinaryExpression().Left == parent &&
			written.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
			// object.name = value: JavaScript evaluates the value first and throws at the write, so
			// the check is the write's own (native checks the object there; JavaScript throws).
			return value
		}
		message = "TypeError: Cannot read properties of " + absent + " (reading '" + parent.Name().Text() + "')"
	}
	if parent := at.Parent; parent != nil &&
		parent.Kind == ast.KindElementAccessExpression &&
		parent.AsElementAccessExpression().Expression == at {
		key := ast.SkipParentheses(parent.AsElementAccessExpression().ArgumentExpression)
		if key.Kind == ast.KindNumericLiteral || key.Kind == ast.KindStringLiteral {
			message = "TypeError: Cannot read properties of " + absent + " (reading '" + key.Text() + "')"
		}
	}
	checked := ir.Defined{Value: value, Message: message, Null: null}
	if symbol != nil && lowering.onlyAbsent(lowering.checker.GetTypeOfSymbol(symbol)) {
		// In a generic instance whose T holds only undefined or null, the checker still narrowed T by its
		// constraint (T extends string | undefined is a string past === undefined), so the read is never
		// here: the check always stops, and what follows it is a loud trap held as the narrowed type, never
		// the missing object the declaration is (#rnbvya6), which C would refuse to return from a string
		// function. A trap, not a zero value, so a present value some hatch let into such a T stops loudly
		// (Adamic.md#shapes.view-field-write), as lowering_never_read.go's trusted never read does.
		if narrowed, known := lowering.representation(
			lowering.checker.GetTypeAtLocation(node),
		); known && narrowed != value.Type() && narrowed != ir.Union {
			message := "unreachable read of " +
				strings.Join(strings.Fields(sourceExpression(node)), " ") +
				" at " +
				lowering.program.Where(node) +
				", never past its check: this instance's type holds only " +
				absent
			function := len(lowering.result.Functions)
			lowering.result.Functions = append(lowering.result.Functions, ir.Function{
				Name: "never_read", Returns: narrowed,
				Body: []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}}},
			})
			return ir.Comma{Left: checked, Right: ir.Call{Function: function, Returns: narrowed}}
		}
	}
	return checked
}

// onlyAbsent reports whether declared, as this instance makes it, holds no value but undefined or null.
func (lowering *lowering) onlyAbsent(declared *checker.Type) bool {
	concrete := lowering.concrete(declared)
	members := []*checker.Type{concrete}
	if concrete.Flags()&checker.TypeFlagsUnion != 0 {
		members = concrete.Types()
	}
	for _, member := range members {
		if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull|checker.TypeFlagsVoid) == 0 {
			return false
		}
	}
	return true
}

// comparedWithUndefined reports whether node is one side of === or !== with undefined on the other:
// asking whether it's there must see undefined as it is, with no check and no unwrapping.
func comparedWithUndefined(written *ast.Node) bool {
	node, parent := written, written.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		node, parent = parent, parent.Parent
	}
	if parent == nil || parent.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := parent.AsBinaryExpression()
	if operator := binary.OperatorToken.Kind; operator != ast.KindEqualsEqualsEqualsToken &&
		operator != ast.KindExclamationEqualsEqualsToken {
		return false
	}
	other := binary.Right
	if binary.Right == node {
		other = binary.Left
	}
	other = ast.SkipParentheses(other)
	return other.Kind == ast.KindNullKeyword || (other.Kind == ast.KindIdentifier && other.Text() == "undefined")
}

// acceptsUndefined reports when a read is observed as it is, rather than relied on as present.
// Parentheses don't change its use. The contextual type describes the receiving slot, including
// a parameter, return, initializer or assignment that can keep undefined.
func (lowering *lowering) acceptsUndefined(written *ast.Node) bool {
	if comparedWithUndefined(written) {
		return true
	}
	node := written
	for node.Parent != nil && node.Parent.Kind == ast.KindParenthesizedExpression {
		node = node.Parent
	}
	if parent := node.Parent; parent != nil {
		switch parent.Kind {
		case ast.KindTypeOfExpression, ast.KindTemplateSpan:
			return true
		case ast.KindBinaryExpression:
			binary := parent.AsBinaryExpression()
			if binary.OperatorToken.Kind == ast.KindQuestionQuestionToken && binary.Left == node {
				return true
			}
		case ast.KindConditionalExpression:
			conditional := parent.AsConditionalExpression()
			if conditional.WhenTrue == node || conditional.WhenFalse == node {
				return lowering.acceptsUndefined(parent)
			}
		case ast.KindPropertyAccessExpression:
			access := parent.AsPropertyAccessExpression()
			if access.Expression == node && access.QuestionDotToken != nil {
				return true
			}
		case ast.KindElementAccessExpression:
			access := parent.AsElementAccessExpression()
			if access.Expression == node && access.QuestionDotToken != nil {
				return true
			}
		}
	}
	contextual := lowering.slotType(node)
	return contextual != nil && lowering.includesUndefined(contextual)
}

// optionalReceiver recognizes the operand tested by ?. before a property, element or call.
// Parentheses around that operand do not change which value the optional operation tests.
// The optional operation must see an absent value itself, rather than a narrowing check stopping it.
func optionalReceiver(written *ast.Node) bool {
	node, parent := written, written.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		node, parent = parent, parent.Parent
	}
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindPropertyAccessExpression:
		access := parent.AsPropertyAccessExpression()
		return access.Expression == node && access.QuestionDotToken != nil
	case ast.KindElementAccessExpression:
		access := parent.AsElementAccessExpression()
		return access.Expression == node && access.QuestionDotToken != nil
	case ast.KindCallExpression:
		call := parent.AsCallExpression()
		return call.Expression == node && call.QuestionDotToken != nil
	}
	return false
}
