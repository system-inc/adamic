package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
)

// nonNull uses the same nullish test and terminal panic as ?? panic(...).
// Recover presence checks from nullable loads, but keep a checked union narrowing
// in its result representation. Calls may invalidate the original narrowing.
func (lowering *lowering) nonNull(node *ast.Node) (ir.Expression, error) {
	operand := node.AsNonNullExpression().Expression
	value, expressionError := lowering.expression(operand)
	if expressionError != nil {
		return nil, expressionError
	}
	return lowering.nonNullValue(node, value)
}

// nonNullHeld is value with every Unwrap and Defined around it taken off: a narrow and a narrowing call keep
// their representation and checks.
func nonNullHeld(value ir.Expression) ir.Expression {
	held := value
	for {
		switch narrowed := held.(type) {
		case ir.Unwrap:
			held = narrowed.Value
		case ir.Defined:
			held = narrowed.Value
		default:
			return held
		}
	}
}

// nonNullValue also checks an already-held assignment target read, and a cast that only removes undefined or
// null (presentCast), whose node is the cast: its operand is the cast's, read the same way.
func (lowering *lowering) nonNullValue(node *ast.Node, value ir.Expression) (ir.Expression, error) {
	operand := node.Expression()
	var typeOfError error
	stored := nonNullHeld(value)
	weakOperand := false
	if target, ok := stored.(ir.WeakTarget); ok {
		// A narrowed Weak may have cleared since the narrowing. This assertion owns
		// the terminal check and its diagnostic, rather than the generic Weak load.
		target.Present = false
		stored, weakOperand = target, true
	}
	if property, ok := stored.(ir.Property); ok &&
		ast.SkipParentheses(operand).Kind == ast.KindPropertyAccessExpression {
		if symbol := lowering.checker.GetSymbolAtLocation(ast.SkipParentheses(operand).Name()); symbol != nil {
			if declared, known := lowering.representation(lowering.checker.GetTypeOfSymbol(symbol)); known {
				property.Of = declared
				stored = property
			}
		}
	}
	of, typeOfError := lowering.typeOf(node)
	flags := lowering.checker.GetTypeAtLocation(operand).Flags()
	if typeOfError != nil && (flags == checker.TypeFlagsUndefined || flags == checker.TypeFlagsNull) {
		of = ir.Object
		if contextual := lowering.slotType(node); contextual != nil {
			if representation, known := lowering.representation(contextual); known {
				of = representation
			}
		}
		if of.IsMaybe() {
			of = of.Present()
		}
		if of == ir.Weak {
			of = ir.Object
		}
		if of == ir.Number || of == ir.Boolean {
			stored = ir.MaybeOf{Of: ir.Maybe(of)}
		} else {
			stored = ir.Undefined{Of: of}
		}
		typeOfError = nil
	}
	if typeOfError != nil {
		return nil, typeOfError
	}
	// A checked narrowing helper can already return a plain scalar. Its result
	// has no nullish representation and must never receive a pointer test.
	if stored.Type() == ir.Number || stored.Type() == ir.Boolean {
		lowering.recordNonNullCheck(node, true)
		return stored, nil
	}
	proven := lowering.checker.GetTypeAtLocation(operand)
	if !weakOperand &&
		!lowering.includesUndefined(proven) &&
		!lowering.includesNull(proven) &&
		!lowering.narrowedAway(ast.SkipParentheses(operand)) &&
		!stored.Type().IsMaybe() {
		if stored.Type() == ir.Union && of != ir.Union {
			lowering.recordNonNullCheck(node, true)
			return ir.Narrow{Value: stored, To: of}, nil
		}
		lowering.recordNonNullCheck(node, true)
		return stored, nil
	}
	file := ast.GetSourceFileOfNode(node)
	text := file.Text()[scanner.GetTokenPosOfNode(node, file, false):node.End()]
	words := "non-null assertion failed at " + lowering.program.Where(node) + ": " + text + " is null or undefined"
	if node.Kind == ast.KindAsExpression {
		// A cast fails in every cast's words, naming the source and the type it claimed, never a ! the program
		// didn't write (Adamic, #b5w3ycg: every cast's failure reads one way, and a negative witness's column
		// carries where).
		source := lowering.concrete(lowering.checker.GetTypeAtLocation(node.Expression()))
		target := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
		words = lowering.castFailure(source, target)
	}
	message := ir.StringConstant{Index: lowering.constant(words)}
	result := ir.Expression(ir.Coalesce{Value: stored, Panic: message, Of: stored.Type().Present()})
	if result.Type() == ir.Union && of != ir.Union {
		result = ir.Narrow{Value: result, To: of}
	}
	lowering.recordNonNullCheck(node, false)
	return result, nil
}

func (lowering *lowering) checkedAssertionSource(node *ast.Node) bool {
	return strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".ts")
}

func (lowering *lowering) recordNonNullCheck(node *ast.Node, proven bool) {
	counts := &lowering.result.NonNullChecks
	if proven {
		counts.Proven++
	} else {
		counts.Checked++
	}
	counts.Sites = append(
		counts.Sites,
		ir.NonNullCheck{Where: lowering.program.Where(node), Expression: sourceExpression(node), Proven: proven},
	)
}
