package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// The global object as a value is not yet (#00qn5az head 3, Adamic's ruling): any expression whose type
// is typeof globalThis, or may be (a union or intersection holding it, a type parameter constrained to it;
// globalObject), or that reads or calls a member of it whose result may be it (globalObjectResult:
// globalThis.valueOf()), whatever name reaches it (globalThis, Node's global, globalThis.globalThis, in
// parentheses), is admitted only as the receiver of a property or element access, which a read, a member
// call and a write all are, and a write there is judged by rule 50 (hostBindingGlobalThisRefusal) against
// the host-binding table. typeof of the object is admitted only where a comparison with a literal string
// is all that reads it. Every other use stops here, one not-yet: an alias, an argument (Reflect.set,
// Object.assign, Object.defineProperty), an initializer, a return, a spread, a widening to object, {} or
// a record view, an element of a container, a condition, a comparison.
//
// It isn't refused: passing the global object around is valid JavaScript Node runs, and no type hatch.
// But a value of it can install a global, Reflect.set(globalThis, "onProfilerEvent", f) above all, and
// an Absent host binding folds typeof to "undefined" natively while Node then says "function": a silent
// divergence. So lifting any part of this stop has to answer the host-binding fold first (#00qn5az,
// documentation/rulings.md's entry "A `.ts` file's ambient value declaration is a host binding";
// lowering_host_bindings.go). TestGlobalObjectAsAValueIsNotYet pins every road it closes today.
//
// The rule runs at ordinal 60, before every rule but rule 50, and judges a node's children as well as the
// node itself, so it speaks at the parent's visit: ahead of recordStorageView (2000), which stops a record
// view at the declaration that holds the value, and of nodeLibraryRefusal (800) and namespaceRefusal
// (2100), which meet global and globalThis on their own visits; "reading globalThis" is lowering's, after
// every rule. Unknown reach fails closed: every expression is judged by its type, whatever its kind, save
// the kinds whose type can never be the global object's.

// globalObjectValueStop is what the global object as a value stops as.
const globalObjectValueStop = "the global object as a value (only a property read's or member call's receiver is admitted)"

// globalObject reports whether an expression's type may be typeof globalThis, whatever name the
// expression reads it by: the checker's own globalThis symbol is that type's symbol. It fails closed
// (globalObjectType): a union or intersection holding the global object, and a type parameter whose
// constraint is it, may be the global object too, though the type itself has no such symbol (Compiler's
// read of b5a2f3f3).
func (lowering *lowering) globalObject(node *ast.Node) bool {
	global := lowering.checker.GetGlobalSymbol("globalThis", ast.SymbolFlagsModule, nil)
	return global != nil &&
		lowering.globalObjectType(lowering.checker.GetTypeAtLocation(node), global, map[*checker.Type]bool{})
}

// globalObjectOperand reports whether an expression may evaluate to an operand of it that is the global
// object, where the checker's type for the whole no longer says so: (flag ? globalThis : other) is other's
// type alone when other's is a supertype of typeof globalThis (both carry process), since a conditional's
// union is reduced by subtype. So the arms of ?:, the operands of ||, && and ??, the right of a comma or an
// assignment, and what a cast or a non-null assertion holds are each judged as the global object too.
func (lowering *lowering) globalObjectOperand(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	var operands []*ast.Node
	switch unwrapped.Kind {
	case ast.KindConditionalExpression:
		operands = []*ast.Node{
			unwrapped.AsConditionalExpression().WhenTrue,
			unwrapped.AsConditionalExpression().WhenFalse,
		}
	case ast.KindBinaryExpression:
		binary := unwrapped.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindBarBarToken, ast.KindAmpersandAmpersandToken, ast.KindQuestionQuestionToken:
			operands = []*ast.Node{binary.Left, binary.Right}
		case ast.KindCommaToken, ast.KindEqualsToken:
			operands = []*ast.Node{binary.Right}
		}
	case ast.KindAsExpression, ast.KindSatisfiesExpression, ast.KindNonNullExpression, ast.KindTypeAssertionExpression:
		operands = []*ast.Node{unwrapped.Expression()}
	}
	for _, operand := range operands {
		if lowering.globalObject(operand) || lowering.globalObjectOperand(operand) {
			return true
		}
	}
	return false
}

// globalObjectType reports whether a type is the global object's, a union or intersection any member
// of which is, or an instantiable type (a type parameter, an indexed access, a conditional) whose base
// constraint is.
// Mutates: seen is the walk's record of the types it has judged, shared down the recursion so a type that
// holds itself ends the walk.
func (lowering *lowering) globalObjectType(proven *checker.Type, global *ast.Symbol, seen map[*checker.Type]bool) bool {
	if proven == nil || seen[proven] {
		return false
	}
	seen[proven] = true
	if proven.Symbol() == global {
		return true
	}
	if proven.Flags()&checker.TypeFlagsUnionOrIntersection != 0 {
		for _, member := range proven.Types() {
			if lowering.globalObjectType(member, global, seen) {
				return true
			}
		}
	}
	if proven.Flags()&checker.TypeFlagsInstantiable != 0 {
		return lowering.globalObjectType(lowering.checker.GetBaseConstraintOfType(proven), global, seen)
	}
	return false
}

// globalObjectValueRefusal stops the first use of the global object as a value among node's children,
// then node itself, which a walk that starts at node (refuseNode) reaches with no parent's visit first.
func (lowering *lowering) globalObjectValueRefusal(node *ast.Node) error {
	var stop error
	node.ForEachChild(func(child *ast.Node) bool {
		stop = lowering.globalObjectValueUse(child)
		return stop != nil
	})
	if stop != nil {
		return stop
	}
	return lowering.globalObjectValueUse(node)
}

// globalObjectValueUse is the stop for a node that is the global object used as a value, or nil.
func (lowering *lowering) globalObjectValueUse(node *ast.Node) error {
	parent := node.Parent
	if parent == nil || globalObjectAdmitted(node) {
		return nil
	}
	if parent.Kind == ast.KindShorthandPropertyAssignment && parent.Name() == node {
		// { globalThis } puts the value in an object; the name is no expression of its own to the checker.
		global := lowering.checker.GetGlobalSymbol("globalThis", ast.SymbolFlagsModule, nil)
		value := lowering.checker.GetShorthandAssignmentValueSymbol(parent)
		if global != nil &&
			value != nil &&
			(value == global || lowering.checker.GetTypeOfSymbolAtLocation(value, node).Symbol() == global) {
			return lowering.notYet(node, globalObjectValueStop)
		}
		return nil
	}
	if !ast.IsExpressionNode(node) ||
		ast.IsPartOfTypeNode(node) ||
		inTypeQuery(node) ||
		parent.Kind == ast.KindPropertyAccessExpression && parent.AsPropertyAccessExpression().Name() == node {
		return nil
	}
	switch node.Kind {
	case ast.KindStringLiteral, ast.KindNoSubstitutionTemplateLiteral, ast.KindNumericLiteral, ast.KindBigIntLiteral,
		ast.KindRegularExpressionLiteral, ast.KindTrueKeyword, ast.KindFalseKeyword, ast.KindNullKeyword,
		ast.KindTemplateExpression, ast.KindTypeOfExpression, ast.KindVoidExpression, ast.KindDeleteExpression,
		ast.KindPrefixUnaryExpression, ast.KindPostfixUnaryExpression, ast.KindObjectLiteralExpression,
		ast.KindArrayLiteralExpression, ast.KindArrowFunction, ast.KindFunctionExpression, ast.KindClassExpression:
		// Their type is a primitive, or an object or function they make: never the global object.
		// ThisKeyword is deliberately not among them: a this parameter may be typeof globalThis.
		return nil
	}
	if !lowering.globalObject(node) && !lowering.globalObjectResult(node) {
		return nil
	}
	return lowering.notYet(node, globalObjectValueStop)
}

// globalObjectResult reports whether node reads or calls a member of the global object whose result may
// be the global object again, though its type no longer says so: globalThis.valueOf() is the global object
// typed Object, and Reflect.set(globalThis.valueOf(), "onProfilerEvent", f) installs a global on Node as
// Reflect.set(globalThis, ...) does (Language's attack on c379e7e1). No list of members that hand back
// their receiver is kept, since the next one would fail open: a read or call through any receiver the
// global object reaches counts whenever typeof globalThis is assignable to its result's type (Object,
// object, {}, unknown, any, a union holding one). A void or primitive result (global.gc(), toString()) or
// a member typed as something the global object isn't (console, process, Object) is untouched.
func (lowering *lowering) globalObjectResult(node *ast.Node) bool {
	member := node
	if node.Kind == ast.KindCallExpression {
		member = ast.SkipParentheses(node.AsCallExpression().Expression)
	}
	var receiver *ast.Node
	switch member.Kind {
	case ast.KindPropertyAccessExpression:
		receiver = member.AsPropertyAccessExpression().Expression
	case ast.KindElementAccessExpression:
		receiver = member.AsElementAccessExpression().Expression
	default:
		return false
	}
	receiver = ast.SkipParentheses(receiver)
	if !lowering.globalObject(receiver) && !lowering.globalObjectResult(receiver) {
		return false
	}
	global := lowering.checker.GetGlobalSymbol("globalThis", ast.SymbolFlagsModule, nil)
	return global != nil && lowering.checker.IsTypeAssignableTo(
		lowering.checker.GetTypeOfSymbol(global),
		lowering.checker.GetTypeAtLocation(node),
	)
}

// inTypeQuery reports whether node names a value only for a type: `typeof globalThis` written as a type,
// which the checker counts as an expression but which nothing runs.
func inTypeQuery(node *ast.Node) bool {
	parent := node.Parent
	for parent != nil && (parent.Kind == ast.KindQualifiedName || parent.Kind == ast.KindPropertyAccessExpression) {
		parent = parent.Parent
	}
	return parent != nil && parent.Kind == ast.KindTypeQuery
}

// globalObjectAdmitted reports whether what consumes a value of the global object is one of the uses
// admitted: the receiver of a property or element access, parentheses (judged as the value itself, by
// their own consumer), and typeof whose answer only a comparison with a literal string reads.
func globalObjectAdmitted(value *ast.Node) bool {
	parent := value.Parent
	switch parent.Kind {
	case ast.KindPropertyAccessExpression:
		return parent.AsPropertyAccessExpression().Expression == value
	case ast.KindElementAccessExpression:
		return parent.AsElementAccessExpression().Expression == value
	case ast.KindParenthesizedExpression:
		return true
	case ast.KindTypeOfExpression:
		outer := parent
		for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
			outer = outer.Parent
		}
		comparison := outer.Parent
		if comparison == nil || comparison.Kind != ast.KindBinaryExpression {
			return false
		}
		binary := comparison.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken:
		default:
			return false
		}
		other := binary.Right
		if other == outer {
			other = binary.Left
		}
		other = ast.SkipParentheses(other)
		return other.Kind == ast.KindStringLiteral || other.Kind == ast.KindNoSubstitutionTemplateLiteral
	}
	return false
}

func init() {
	refusalRules.register(60, "globalObjectValueRefusal", (*lowering).globalObjectValueRefusal)
}
