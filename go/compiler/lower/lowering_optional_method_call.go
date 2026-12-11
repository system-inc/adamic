package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// optionalMethodCall lowers node when it's object?.method?.(...) or object.method?.(...) on an optional
// method the program declares, or callback?.(...) on a function value (optionalValueSignature); handled
// is false for any other call, which lowers as it always has.
func (lowering *lowering) optionalMethodCall(node *ast.Node) (optionalMethod, bool, error) {
	signature := lowering.optionalMethodSignature(node)
	if signature == nil {
		if signature = lowering.optionalValueSignature(node); signature != nil {
			return lowering.optionalValueCall(node, signature)
		}
		return optionalMethod{}, false, nil
	}
	lowered, callClosureError := lowering.callClosure(node)
	if callClosureError != nil {
		return optionalMethod{}, true, callClosureError
	}
	call, isCall := lowered.(ir.CallClosure)
	if !isCall {
		return optionalMethod{}, true, lowering.notYet(node, optionalCallNotYet)
	}
	// ir.MethodCallee, so a narrowed callee ('m' in o, then o.m?.()) is the same method call: the emitters
	// test the call's own ?. on what the lookup finds before the narrowing's check (#6na4x1b).
	property, _, isMethod := ir.MethodCallee(call.Closure)
	if !isMethod || property.Object.Type() != ir.Object || !optionalMethodResult(call.Returns) {
		return optionalMethod{}, true, lowering.notYet(node, optionalCallNotYet)
	}
	if lowering.checker.GetReturnTypeOfSignature(signature).Flags()&checker.TypeFlagsVoid != 0 {
		// The checker can type an optional call of a void method void | undefined, which callClosure
		// reads as an object's result. The method gives back nothing to read, and a read of the call is
		// refused as a read of a void value, so it's a void call.
		call.Returns = 0
	}
	call.Optional = true
	return optionalMethod{call: call}, true, nil
}

// optionalMethodSignature is the one call signature of the method node calls when node is
// object?.method?.(...) or object.method?.(...), written so, with no parentheses around the callee and
// a receiver that isn't itself in an optional chain, on a method the program declares in an interface or
// an object type, as a method signature or a field holding a function, marked ?, that can't be null. A
// union's member has a declaration in each type it's read through, as tsc's moduleNameResolver.ts reads
// host?.getGlobalTypingsCacheLocation?.() on ModuleResolutionHost | ModuleSpecifierResolutionHost
// (#cdpxjmb); each is held to what a lone one is, and their one call signature is the call's, since
// the call looks the method up by its name on whichever object is there. It's nil for any other call,
// and for the root of a chain optionalChain guards, whose call is a plain one.
func (lowering *lowering) optionalMethodSignature(node *ast.Node) *checker.Signature {
	call := node.AsCallExpression()
	if !lowering.questionDot(node) || call.Expression.Kind != ast.KindPropertyAccessExpression {
		return nil
	}
	receiver := call.Expression.AsPropertyAccessExpression().Expression
	if receiver.Flags&ast.NodeFlagsOptionalChain != 0 || ast.SkipParentheses(receiver).Kind == ast.KindSuperKeyword {
		return nil
	}
	method := lowering.checker.GetSymbolAtLocation(call.Expression)
	if method == nil || method.Flags()&ast.SymbolFlagsOptional == 0 || len(method.Declarations()) == 0 {
		return nil
	}
	for _, declaration := range method.Declarations() {
		if (declaration.Kind != ast.KindMethodSignature && declaration.Kind != ast.KindPropertySignature) ||
			!ast.HasQuestionToken(declaration) ||
			load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
			return nil
		}
	}
	if len(method.Declarations()) > 1 &&
		lowering.unionFieldStorageDiffers(
			lowering.checker.GetTypeAtLocation(receiver),
			call.Expression.Name().Text(),
		) != "" {
		// Members of the union that store the method in different representations can't be read at one
		// (#svtsk2x), so the call keeps optionalCall's stop.
		return nil
	}
	declared := lowering.checker.GetTypeOfSymbol(method)
	if lowering.includesNull(declared) {
		return nil
	}
	signatures := lowering.checker.GetSignaturesOfType(
		lowering.checker.GetNonNullableType(declared),
		checker.SignatureKindCall,
	)
	if len(signatures) != 1 {
		return nil
	}
	return signatures[0]
}

// optionalValueSignature is the one call signature of the function value node calls when node is
// callback?.(...), written so, with no parentheses around the callee, on an identifier naming a
// parameter or a variable (captured or not), whose type holds undefined and no null, and whose other
// members are one function type with one call signature and no construct signature. It's nil for any
// other call: a field's o.f?.() is optionalMethodSignature's, and an element, a chain, a call's result,
// a null-holding or a union callee stay optionalCall's NotYet. The root of a chain optionalChain guards,
// make?.().x, is a plain call: the guard holds the callee.
func (lowering *lowering) optionalValueSignature(node *ast.Node) *checker.Signature {
	call := node.AsCallExpression()
	if !lowering.questionDot(node) || call.Expression.Kind != ast.KindIdentifier {
		return nil
	}
	symbol := lowering.symbol(call.Expression)
	if symbol == nil || symbol.Flags()&ast.SymbolFlagsVariable == 0 || len(symbol.Declarations()) == 0 {
		return nil
	}
	declared := lowering.checker.GetTypeAtLocation(call.Expression)
	if lowering.includesNull(declared) || !lowering.includesUndefined(declared) {
		return nil
	}
	present := lowering.checker.GetNonNullableType(declared)
	if present.Flags()&checker.TypeFlagsUnion != 0 ||
		len(lowering.checker.GetSignaturesOfType(present, checker.SignatureKindConstruct)) != 0 {
		return nil
	}
	signatures := lowering.checker.GetSignaturesOfType(present, checker.SignatureKindCall)
	if len(signatures) != 1 {
		return nil
	}
	return signatures[0]
}

// optionalValueCall lowers callback?.(...) once optionalValueSignature has said it qualifies: the call
// as callClosure lowers it, held as a plain function value and marked Optional, with its result's
// undefined given a place (optionalMethodResult) and a void callback's call made a void call.
func (lowering *lowering) optionalValueCall(
	node *ast.Node,
	signature *checker.Signature,
) (optionalMethod, bool, error) {
	lowered, callClosureError := lowering.callClosure(node)
	if callClosureError != nil {
		return optionalMethod{}, true, callClosureError
	}
	call, isCall := lowered.(ir.CallClosure)
	if !isCall ||
		call.Bound ||
		call.Direct > 0 ||
		call.Closure.Type() != ir.Closure ||
		!optionalMethodResult(call.Returns) {
		return optionalMethod{}, true, lowering.notYet(node, optionalCallNotYet)
	}
	if _, _, isMethod := ir.MethodCallee(call.Closure); isMethod {
		return optionalMethod{}, true, lowering.notYet(node, optionalCallNotYet)
	}
	if lowering.checker.GetReturnTypeOfSignature(signature).Flags()&checker.TypeFlagsVoid != 0 {
		call.Returns = 0
	}
	call.Optional = true
	return optionalMethod{call: call}, true, nil
}
