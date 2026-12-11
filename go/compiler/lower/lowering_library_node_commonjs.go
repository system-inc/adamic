package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// nodeCommonJsUseRefusal names __filename and __dirname, and the requires the meter tracks: of
// crypto, and of a computed module path called with a spread. It refuses the nodes the generic
// NotYet would, at the same positions, so a site counts as it did: a call's node and its callee's
// carry one reason at one place. A require that lowers (nodeCommonJSRequireThrows), and a read of
// __filename or __dirname where they're bound, is found with no refusal. Any other require gives
// found false and keeps node:module.require.
func (lowering *lowering) nodeCommonJsUseRefusal(node *ast.Node) (bool, error) {
	switch lowering.nodeLibraryMember(node) {
	case nodeFilenameMember, nodeDirnameMember:
		if !lowering.nodeCommonJsModuleValuesBound(node) {
			return true, lowering.notYet(node, nodeCommonJsModuleValues)
		}
		return true, lowering.nodeCommonJsModuleValueRefusal(node)
	case nodeRequireMember:
	default:
		return false, nil
	}
	call := node
	if node.Kind != ast.KindCallExpression {
		call = nodeGlobalsCall(node)
	}
	if call == nil || len(call.AsCallExpression().Arguments.Nodes) == 0 {
		return false, nil
	}
	if nodeCommonJsRequireThrows(call) || nodeInspectorRequireThrows(call) {
		return true, nil
	}
	argument := nodeCommonJsRequireArgument(call)
	if argument.Kind != ast.KindStringLiteral && argument.Kind != ast.KindNoSubstitutionTemplateLiteral {
		return true, lowering.notYet(node, nodeRequireMember+
			" of a computed module path called with a spread or a second argument"+
			nodeCommonJsLoading+
			" (fix: pass the module path as its one argument)")
	}
	if argument.Text() == "crypto" {
		return true, lowering.notYet(node, nodeRequireMember+
			`("`+
			argument.Text()+
			`")`+
			nodeCommonJsLoading+
			" (fix: import it with an import declaration)")
	}
	return false, nil
}

// nodeCommonJsModuleValuesBound says whether __filename and __dirname are bound where node is:
// only in a build that declares one bundled image (ModuleFormatCommonJSBundle), a build input
// lowered.Options keys, and only in a .ts file, since a .a file is an ES module whatever the build
// declares (Adamic's ruling, Nov 6, #redxes2). Bound, every module of the program gets the image's
// two values, its real path and its directory, as every module of tsc's _tsc.js gets the bundle's
// (Adamic's ruling on #0ta3dk9), never a path of its own. Everywhere else they keep
// nodeCommonJSModuleValues' NotYet. It's the one place the format and the file are judged, so the
// refusal and the lowering can't disagree.
func (lowering *lowering) nodeCommonJsModuleValuesBound(node *ast.Node) bool {
	return lowering.moduleFormat == ModuleFormatCommonJsBundle &&
		strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".ts")
}

// nodeCommonJsModuleValueRefusal judges a use of __filename or __dirname where they're bound. Only a
// read of the name itself lowers. A CommonJS module's two are its wrapper's locals, never the global
// object's, so a read through globalThis is undefined on Node and stays NotYet, as does a write,
// which reaches one module or every module the bundle wraps, as the bundle was made. The name of a
// property access is judged as its access.
func (lowering *lowering) nodeCommonJsModuleValueRefusal(node *ast.Node) error {
	name := lowering.nodeLibraryMember(node)
	if node.Parent != nil && node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
		return lowering.notYet(node.Parent, name+" through a receiver"+nodeCommonJsModuleValueShape)
	}
	if !ast.IsIdentifier(node) {
		return lowering.notYet(node, name+" through a receiver"+nodeCommonJsModuleValueShape)
	}
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if ast.IsAssignmentTarget(outer) || outer.Parent != nil && outer.Parent.Kind == ast.KindDeleteExpression {
		return lowering.notYet(node, name+" written"+nodeCommonJsModuleValueShape)
	}
	return nil
}

// nodeCommonJsModuleValue lowers a read of __filename to the running image's real path and of
// __dirname to its directory, where they're bound. The refusal visitor has judged every other use,
// and it's judged again here, so a use the visitor never saw can't lower.
func (lowering *lowering) nodeCommonJsModuleValue(node *ast.Node) (ir.Expression, bool, error) {
	if !ast.IsIdentifier(node) {
		return nil, false, nil
	}
	operation := ""
	switch lowering.nodeLibraryMember(node) {
	case nodeFilenameMember:
		operation = "filename"
	case nodeDirnameMember:
		operation = "dirname"
	default:
		return nil, false, nil
	}
	if !lowering.nodeCommonJsModuleValuesBound(node) {
		return nil, true, lowering.notYet(node, nodeCommonJsModuleValues)
	}
	if nodeCommonJsModuleValueRefusalError := lowering.nodeCommonJsModuleValueRefusal(
		node,
	); nodeCommonJsModuleValueRefusalError != nil {
		return nil, true, nodeCommonJsModuleValueRefusalError
	}
	return ir.ProcessCall{Operation: operation, Of: ir.String}, true, nil
}

// nodeCommonJsRequireRoot is the require call a value's evaluation starts with, when it's one that
// lowers: node itself, or the receiver its member accesses and calls are made on, through
// parentheses, assertions and a non-null. The require throws before anything after it in the chain
// is evaluated, so the whole chain lowers as its throw. Nil for any other node.
func (lowering *lowering) nodeCommonJsRequireRoot(node *ast.Node) *ast.Node {
	at := node
	for {
		switch at.Kind {
		case ast.KindCallExpression:
			if lowering.nodeLibraryMember(at) == nodeRequireMember {
				if !nodeCommonJsRequireThrows(at) && !(at == node && nodeInspectorRequireThrows(at)) {
					return nil
				}
				return at
			}
		case ast.KindParenthesizedExpression, ast.KindAsExpression, ast.KindTypeAssertionExpression,
			ast.KindSatisfiesExpression, ast.KindNonNullExpression, ast.KindPropertyAccessExpression,
			ast.KindElementAccessExpression:
		default:
			return nil
		}
		at = at.Expression()
	}
}

// nodeCommonJsRequireValue lowers a value whose evaluation starts with a require that lowers. A
// require of source-map-support is the host's MODULE_NOT_FOUND, with Node's name, code and the
// first line of its message (host_require_missing). A computed require evaluates its argument, then
// throws an Error naming the path. Either way the value is never had: as a statement it's
// undefined, as gc's call is, and anywhere else a placeholder of the value's type that the throw
// keeps from being read. A value typed with require's own any has no type to hold, so its placeholder
// is held as the slot it's written into holds it (sys.ts:1619's `module: require(modulePath)`), and
// with no such slot it's NotYet as before.
func (lowering *lowering) nodeCommonJsRequireValue(node *ast.Node) (ir.Expression, bool, error) {
	call := lowering.nodeCommonJsRequireRoot(node)
	if call == nil {
		return nil, false, nil
	}
	effects := ir.Effects{Result: ir.Undefined{}}
	if outer := nodeGlobalsOuter(node); outer.Parent == nil || outer.Parent.Kind != ast.KindExpressionStatement {
		var of ir.Type
		if slot := lowering.slotType(
			node,
		); slot != nil && lowering.checker.GetTypeAtLocation(node).Flags()&checker.TypeFlagsAny != 0 {
			if held, known := lowering.representation(slot); known && held != ir.Weak {
				of = held
			}
		}
		if of == 0 {
			typed, typeOfError := lowering.typeOf(node)
			if typeOfError != nil {
				return nil, true, typeOfError
			}
			of = typed
		}
		effects.Result = placeholderZero(of)
	}
	if nodeInspectorRequireThrows(call) {
		effects.Body = append(
			effects.Body,
			ir.Evaluate{Value: ir.NodeFsFile{Operation: "host_inspector_unavailable", Of: ir.Number}},
		)
		return effects, true, nil
	}
	if argument := nodeCommonJsRequireArgument(
		call,
	); argument.Kind == ast.KindStringLiteral || argument.Kind == ast.KindNoSubstitutionTemplateLiteral {
		missing := ir.NodeFsFile{
			Operation: "host_require_missing",
			Arguments: []ir.Expression{ir.StringConstant{Index: lowering.constant(argument.Text())}},
			Of:        ir.Number,
		}
		effects.Body = append(effects.Body, ir.Evaluate{Value: missing})
		return effects, true, nil
	}
	// The path is evaluated as written, wrappers and all: a non-null assertion may carry a check.
	argument := call.AsCallExpression().Arguments.Nodes[0]
	path, expressionError := lowering.expression(argument)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if path.Type() != ir.String {
		return nil, true, lowering.notYet(argument, nodeRequireMember+
			" of a computed module path that isn't a string"+
			nodeCommonJsLoading+
			" (fix: pass the module path as a string)")
	}
	index := len(lowering.result.Functions)
	parameter := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "modulePath", Type: ir.String, Function: index},
	)
	failure := ir.MakeError{Message: ir.Concat{Parts: []ir.Expression{
		ir.StringConstant{Index: lowering.constant(nodeJavaScriptModuleOpening)},
		ir.Read{Local: parameter, Of: ir.String},
		ir.StringConstant{Index: lowering.constant(nodeJavaScriptModuleClosing)},
	}}}
	lowering.result.Functions = append(lowering.result.Functions, ir.Function{
		Name:       "require_javascript",
		Parameters: []int{parameter},
		Body:       []ir.Statement{ir.Throw{Value: failure}},
	})
	effects.Body = append(effects.Body, ir.Evaluate{Value: ir.Call{Function: index, Arguments: []ir.Expression{path}}})
	return effects, true, nil
}
