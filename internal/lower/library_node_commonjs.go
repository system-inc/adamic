package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// __filename, __dirname and require are what Node gives a CommonJS module. An Adamic program is an
// ES module unless its build declares one bundled image of CommonJS modules, and an ES module has
// none of them. Each is NotYet under a reason of its own, so the meter names who owns it (#redxes2);
// none is registered. Two requires tsc makes inside a try lower as the throw its catch sees instead
// (Adamic's ruling, Nov 3): of source-map-support, and of a computed module path. __filename and
// __dirname read in a .ts file of a build that declares one bundled image lower as the running
// image's path and its directory (nodeCommonJSModuleValuesBound).
const (
	nodeFilenameMember = "node:module.__filename"
	nodeDirnameMember  = "node:module.__dirname"
	nodeRequireMember  = "node:module.require"
)

// nodeCommonJsModuleValues is the one reason for __filename and __dirname, so the meter counts them together.
const nodeCommonJsModuleValues = "node:module.__filename and __dirname: CommonJS module values with no ES-module or reproducible native answer yet (fix: pass the module's path in from where the program is started)"

// nodeCommonJsLoading is what each named require's reason says after naming it.
const nodeCommonJsLoading = ": CommonJS loading with no ES-module answer yet"

// nodeSourceMapSupport is the one module a literal require lowers for. tsc 6.0.3 ships no
// dependencies, so in its installed layout Node answers its require with MODULE_NOT_FOUND, and
// that's the answer native gives (installed-layout in internal/oracle's ruled divergences).
const nodeSourceMapSupport = "source-map-support"

// nodeCommonJsModuleValueShape is what a reason for __filename or __dirname used other than by a read
// of its own name says after naming it, in a file where they're bound.
const nodeCommonJsModuleValueShape = ": CommonJS module values are bound only for a read of the name itself (fix: read __filename or __dirname by name and keep the path in a variable of the program's own)"

// nodeJavaScriptModuleOpening and nodeJavaScriptModuleClosing are the message a computed require
// throws with, around the path it was given, in Diagnostics' words (#redxes2): which load failed, the
// limit, and the one fix. Stock Node would load the module; native can't run JavaScript
// (no-javascript-plugins).
const (
	nodeJavaScriptModuleOpening = "Cannot load JavaScript module '"
	nodeJavaScriptModuleClosing = "': a native Adamic program can't run JavaScript; run it on Node to load modules at run time"
)

// nodeCommonJsRequireArgument is a require call's first argument as it's judged: past the
// parentheses, assertions and non-nulls that leave its value as it is, so a literal wrapped in one
// (`require("source-map-support" as string)`) is the literal it wraps, never a computed path.
func nodeCommonJsRequireArgument(call *ast.Node) *ast.Node {
	return ast.SkipOuterExpressions(call.AsCallExpression().Arguments.Nodes[0], ast.OEKAll)
}

// nodeCommonJsRequireThrows says whether a require call lowers as the throw Adamic ruled for it: a
// literal require of source-map-support, or a require of a path computed as the program runs. Every
// other literal require stays refused, so this is never a way to load code.
func nodeCommonJsRequireThrows(call *ast.Node) bool {
	arguments := call.AsCallExpression().Arguments.Nodes
	if len(arguments) != 1 {
		return false
	}
	argument := nodeCommonJsRequireArgument(call)
	switch argument.Kind {
	case ast.KindSpreadElement:
		return false
	case ast.KindStringLiteral, ast.KindNoSubstitutionTemplateLiteral:
		return argument.Text() == nodeSourceMapSupport
	}
	return true
}

// Inspector has no runtime value on the configured no-inspector host. Keep this
// literal-only rule separate from the form-scoped Modelled require audit. Member
// chains are not admitted: their independent inspector bindings belong to head 2.
func nodeInspectorRequireThrows(call *ast.Node) bool {
	if len(call.AsCallExpression().Arguments.Nodes) != 1 {
		return false
	}
	argument := nodeCommonJsRequireArgument(call)
	if argument.Kind != ast.KindStringLiteral && argument.Kind != ast.KindNoSubstitutionTemplateLiteral {
		return false
	}
	switch argument.Text() {
	case "inspector", "node:inspector", "inspector/promises":
		return true
	}
	return false
}
