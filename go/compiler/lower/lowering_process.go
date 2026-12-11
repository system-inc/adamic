package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

func (lowering *lowering) processPath(node *ast.Node) string {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind == ast.KindAsExpression {
		return lowering.processPath(unwrapped.AsAsExpression().Expression)
	}
	if ast.IsIdentifier(unwrapped) {
		symbol := lowering.symbol(unwrapped)
		if symbol != nil && symbol.Name() == "process" && len(symbol.Declarations()) > 0 && (load.IsPrelude(
			ast.GetSourceFileOfNode(symbol.Declarations()[0]),
		) || load.IsNodeLibrary(ast.GetSourceFileOfNode(symbol.Declarations()[0]))) {
			return "process"
		}
		if path := lowering.nodeProcessPath(unwrapped); path == "process" || strings.HasPrefix(path, "process.") {
			return path
		}
		return ""
	}
	if unwrapped.Kind == ast.KindPropertyAccessExpression {
		access := unwrapped.AsPropertyAccessExpression()
		if path := lowering.processPath(access.Expression); path != "" {
			// A ?. link equals . only for an implemented host receiver whose corrected
			// declaration proves presence; casts and flow narrowing supply no host axiom.
			if access.QuestionDotToken == nil || lowering.processPathPresent(access.Expression, path) {
				return path + "." + unwrapped.Name().Text()
			}
		}
	}
	if unwrapped.Kind == ast.KindElementAccessExpression {
		access := unwrapped.AsElementAccessExpression()
		// Optional element links remain stopped; this admission is for property links only.
		if access.QuestionDotToken == nil && access.ArgumentExpression.Kind == ast.KindStringLiteral {
			if path := lowering.processPath(access.Expression); path != "" {
				return path + "." + access.ArgumentExpression.Text()
			}
		}
	}
	return ""
}

// processPathPresent uses the existing implementation registry and the declared Node type,
// after host_axioms.json corrections. Unknown paths and optional members stay closed.
func (lowering *lowering) processPathPresent(node *ast.Node, path string) bool {
	unwrapped := node
	for {
		unwrapped = ast.SkipParentheses(unwrapped)
		if unwrapped.Kind != ast.KindAsExpression {
			break
		}
		unwrapped = unwrapped.AsAsExpression().Expression
	}
	if path == "process" {
		return true // processPath already proved the official host binding.
	}
	symbol := lowering.nodeLibrarySymbol(unwrapped)
	if symbol == nil || !implementedNodeMembers[nodeLibraryName(symbol)] ||
		symbol.Flags()&ast.SymbolFlagsOptional != 0 {
		return false
	}
	declared := lowering.checker.GetTypeOfSymbol(symbol)
	return declared.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsTypeParameter|
		checker.TypeFlagsVoid|checker.TypeFlagsNever) == 0 &&
		lowering.checker.GetNonNullableType(declared) == declared
}

func (lowering *lowering) isProcessExit(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	return unwrapped.Kind == ast.KindCallExpression &&
		lowering.processPath(unwrapped.AsCallExpression().Expression) == "process.exit"
}

// processValue handles only complete supported operations. Intermediate objects cannot escape
// into ordinary object storage, whose slots could not model this live external state.
func (lowering *lowering) processValue(node *ast.Node) (ir.Expression, bool, error) {
	unwrapped := ast.SkipParentheses(node)
	if value, known, nodeStdoutWriteError := lowering.nodeStdoutWrite(unwrapped); known {
		return value, known, nodeStdoutWriteError
	}
	if value, known, nodeStdoutIsTtyReadError := lowering.nodeStdoutIsTtyRead(unwrapped); known {
		return value, known, nodeStdoutIsTtyReadError
	}
	if value, known, nodePlatformReadError := lowering.nodePlatformRead(unwrapped); known {
		return value, known, nodePlatformReadError
	}
	if value, known, nodeProcessValueError := lowering.nodeProcessValue(unwrapped); known {
		return value, known, nodeProcessValueError
	}
	if value, known, nodeEnvironmentReadError := lowering.nodeEnvironmentRead(unwrapped); known {
		return value, known, nodeEnvironmentReadError
	}
	if lowering.isProcessExit(unwrapped) {
		arguments := unwrapped.AsCallExpression().Arguments.Nodes
		if len(arguments) > 1 {
			return nil, true, lowering.notYet(unwrapped, "process.exit with more than one argument")
		}
		code := ir.Expression(ir.ProcessCall{Operation: "exitCode", Of: ir.MaybeNumber})
		if len(arguments) == 1 {
			value, expressionError := lowering.expression(arguments[0])
			if expressionError != nil {
				return nil, true, expressionError
			}
			code = fit(value, ir.MaybeNumber)
			if code.Type() != ir.MaybeNumber {
				return nil, true, lowering.notYet(arguments[0], "process.exit with a nonnumeric code")
			}
		}
		return ir.ProcessCall{Operation: "exit", Arguments: []ir.Expression{code}, Of: ir.Number}, true, nil
	}
	if unwrapped.Kind == ast.KindBinaryExpression {
		binary := unwrapped.AsBinaryExpression()
		if lowering.processPath(binary.Left) == "process.exitCode" {
			if binary.OperatorToken.Kind != ast.KindEqualsToken {
				return nil, true, lowering.notYet(unwrapped, "a compound process.exitCode assignment")
			}
			value, expressionError := lowering.expression(binary.Right)
			if expressionError != nil {
				return nil, true, expressionError
			}
			code := fit(value, ir.MaybeNumber)
			if code.Type() != ir.MaybeNumber {
				return nil, true, lowering.notYet(binary.Right, "process.exitCode with a nonnumeric code")
			}
			call := ir.ProcessCall{Operation: "setExitCode", Arguments: []ir.Expression{code}, Of: ir.MaybeNumber}
			if value.Type() == ir.Object {
				return ir.Void{Value: call, Of: ir.Object}, true, nil
			}
			return fit(call, value.Type()), true, nil
		}
	}
	path := lowering.processPath(unwrapped)
	switch path {
	case "process.exitCode":
		// Writes to this live status are restricted to the numeric form above.
		// The wider Node declaration also admits strings and null, which this unit refuses.
		call := ir.Expression(ir.ProcessCall{Operation: "exitCode", Of: ir.MaybeNumber})
		if to, known := lowering.representation(
			lowering.checker.GetTypeAtLocation(unwrapped),
		); known && to == ir.Number {
			call = fit(call, to)
		}
		return call, true, nil
	case "":
		return nil, false, nil
	default:
		return nil, true, lowering.notYet(unwrapped, path+" as a value (use its supported process operation directly)")
	}
}
