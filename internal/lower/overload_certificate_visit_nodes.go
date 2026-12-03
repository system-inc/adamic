package lower

import (
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/load"
)

// The guarded-array certificate (Lower's design (b) on #ytagqs5, with Language's two musts and Adamic's
// rulings there): an overload promising a NodeArray of its predicate's type, from an implementation typed
// NodeArray<Node>, served per call because the body checks every element of what it returns with the
// overload's own predicate in the statement right before the return. tsc's visitNodes overload 1 is the
// shape, its body as 99-apple-visit-nodes-guard adapts it (stage3/adapt):
//
//	function visitNodes<TIn extends Node, TInArray extends NodeArray<TIn> | undefined, TOut extends Node>(nodes: TInArray, visitor: Visitor | undefined, test: (node: Node) => node is TOut, start?: number, count?: number): NodeArray<TOut> | (TInArray & undefined);
//	function visitNodes(nodes: NodeArray<Node> | undefined, visitor: Visitor | undefined, test?: (node: Node) => boolean, start?: number, count?: number): NodeArray<Node> | undefined {
//	    if (nodes === undefined) {
//	        return nodes;
//	    }
//	    ...
//	        const updatedArray = factory.createNodeArray(updated, hasTrailingComma);
//	        setTextRangePosEnd(updatedArray, pos, end);
//	        if (test !== undefined) {
//	            for (const testedNode of updatedArray) {
//	                if (!test(testedNode)) Debug.fail("False expression: ...");
//	            }
//	        }
//	        return updatedArray;
//	    ...
//	    if (test !== undefined) {
//	        for (const testedNode of nodes) {
//	            if (!test(testedNode)) Debug.fail("False expression: ...");
//	        }
//	    }
//	    return nodes;
//	}
//
// Every return is one of two arms (overloadGuardedArrayProof):
//
//  1. the array parameter itself, narrowed to undefined by the checker, as the first statement of the
//     branch `P === undefined` takes, which is the promise's `P & undefined` and nothing else (Lower's
//     condition 6);
//  2. R, a const or a parameter nothing writes, right after a for-of over R whose one statement is
//     `if (!test(x)) F(...)`, F a namespace member that never returns, so R reaches the return only when
//     the overload's own predicate said yes to each of its elements (condition 3).
//
// Each yes is the claim of the value the caller passed as the test, which predicateArguments makes prove
// itself or check itself: a named predicate proven by its body, a checked one's forwarder, or a predicate
// parameter forwarded as #jqf1drp's checked closure, so a lie stops at its own check (condition 2). That
// reading takes the test as exactly what the caller passed and present, so like the node-test proof
// (overload_parse_tree_node.go) the certificate is judged per call, at a direct entry only.
//
// A call is served by its reads (road B of #y533kt6, overload_certificate_visit_nodes_reads.go): its claim
// has a membership-only contract, and every read that uses an element as TOut, or as anything narrower than
// Node, checks that type's membership where it hands the element out, never calling test. So nothing need
// hold between a check and a read: a write through any view of the array or of an element, after its check
// or during a later one, is seen at the next keyed read. The program-wide conditions that held the checks'
// yes until the return are retired with it (Adamic's ruling on #y533kt6): no writable view of a NodeArray
// (condition 1), #3cee4gb's delayed-mutator refusal as this certificate's support (condition 7), and the
// claim's fields readonly in every view (condition 8). A claim the certificate names whose contract isn't
// membership-only, of which tsc holds none (the `MEMB` census on #y533kt6), stops at its call. What stays is
// that no getter of a field the membership reads is in the program (condition 4), since the read's check
// reads that field, and storage: the implementation's NodeArray<Node> is held as the call's NodeArray<TOut>
// is, read through nodeArrayLayoutOf (overloadCertificateSameHeld, condition 5). Any other entry is NotYet at
// certificate A's gate (overloadCertificateCall), which this certificate shares.

// overloadGuardedArrayWords opens every stop this certificate says at a call.
const overloadGuardedArrayWords = "a call to an overload whose NodeArray result is certified by its own element checks, "

// overloadGuardedArray is what the certificate reads from an overload: its predicate parameter, as
// predicateOverloadCallback names one, and the NodeArray member of the result it promises.
type overloadGuardedArray struct {
	test  predicateOverloadCallback
	array *checker.Type
}

// overloadGuardedArrayOf reads overload's guarded-array shape over implementation: a function declaration
// with a body, no binders of its own and only plain parameters; a promised result whose members are one
// NodeArray over readonly bases alone (overloadGuardedNodeArray) and undefined arms (overloadGuardedUndefinedArm);
// and exactly one required parameter typed as a function claiming `x is U` of one of its own parameters,
// U relating to that NodeArray's element, written as a function type so predicateArguments judges every
// argument passed for it (predicateContract), and whose implementation parameter the body never assigns.
func (lowering *lowering) overloadGuardedArrayOf(implementation, overload *ast.Node) (overloadGuardedArray, bool) {
	guarded := overloadGuardedArray{}
	if overload == nil || !overloadCertificateFunction(implementation) || len(implementation.TypeParameters()) != 0 {
		return guarded, false
	}
	outerMapper := lowering.typeMapper
	defer func() { lowering.typeMapper = outerMapper }()
	// The overload's own types, whoever asks, as overloadNodeTest reads them.
	lowering.typeMapper = nil
	served := implementation.Parameters()
	for _, parameter := range served {
		declaration := parameter.AsParameterDeclaration()
		if !ast.IsIdentifier(parameter.Name()) || declaration.Initializer != nil || declaration.DotDotDotToken != nil {
			return guarded, false // A default replaces what the caller passed, and a rest moves positions.
		}
	}
	promised := lowering.checker.GetReturnTypeOfSignature(lowering.checker.GetSignatureFromDeclaration(overload))
	members := []*checker.Type{promised}
	if promised.Flags()&checker.TypeFlagsUnion != 0 {
		members = promised.Types()
	}
	for _, member := range members {
		if _, undefinedArm := lowering.overloadGuardedUndefinedArm(member); undefinedArm {
			continue
		}
		if guarded.array != nil || !lowering.overloadGuardedNodeArray(member) {
			return guarded, false
		}
		guarded.array = member
	}
	if guarded.array == nil {
		return guarded, false
	}
	element := lowering.checker.GetIndexTypeOfType(guarded.array, lowering.checker.GetNumberType())
	if element == nil {
		return guarded, false
	}
	found := false
	for index, parameter := range overload.Parameters() {
		if index >= len(served) || parameter.AsParameterDeclaration().DotDotDotToken != nil {
			break // A rest takes any count of arguments, so no position past it says which is the test.
		}
		if !ast.IsIdentifier(parameter.Name()) || ast.HasQuestionToken(parameter) {
			continue
		}
		symbol := lowering.symbol(parameter.Name())
		signatures := lowering.checker.GetSignaturesOfType(
			lowering.censusCallableParameterType(symbol),
			checker.SignatureKindCall,
		)
		if len(signatures) != 1 {
			continue
		}
		claim := predicateOfSignature(lowering.checker, signatures[0])
		if claim == nil ||
			claim.Kind() != checker.TypePredicateKindIdentifier ||
			claim.Type() == nil ||
			claim.ParameterIndex() < 0 ||
			!lowering.censusRelated(claim.Type(), element) {
			continue
		}
		// The checked road (condition 2): a claim written as a function type is the one predicateArguments
		// holds every argument to, proven where it's passed or checked by its own forwarder or closure. A
		// claim reached through an alias is one predicateContract doesn't read, so nothing would judge what
		// the caller passed.
		if predicateContract(symbol) == nil {
			return overloadGuardedArray{}, false
		}
		actual := served[index]
		if lowering.predicateOverloadAssigned(implementation, lowering.symbol(actual.Name())) {
			continue
		}
		if found {
			return overloadGuardedArray{}, false // Two tests leave each call unsure which one it must pass.
		}
		guarded.test, found = predicateOverloadCallback{parameter: index, claimed: int(claim.ParameterIndex())}, true
	}
	return guarded, found
}

// overloadGuardedUndefinedArm is member's parts beside undefined when member is a promise's undefined arm:
// undefined itself, with no parts, or an intersection of undefined with other types, `TInArray & undefined`.
func (lowering *lowering) overloadGuardedUndefinedArm(member *checker.Type) ([]*checker.Type, bool) {
	if member.Flags()&checker.TypeFlagsUndefined != 0 {
		return nil, true
	}
	if member.Flags()&checker.TypeFlagsIntersection == 0 {
		return nil, false
	}
	parts, undefined := []*checker.Type{}, false
	for _, part := range member.Types() {
		if part.Flags()&checker.TypeFlagsUndefined != 0 {
			undefined = true
			continue
		}
		parts = append(parts, part)
	}
	return parts, undefined
}

// overloadGuardedNodeArray is whether proven is a NodeArray-shaped interface whose every library array base
// is ReadonlyArray: an interface reaching Array would be a writable view of its own elements, which the
// element checks can't hold to (condition 1).
func (lowering *lowering) overloadGuardedNodeArray(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsObject == 0 || lowering.isArrayType(proven) || checker.IsTupleType(proven) {
		return false
	}
	readonly, writable := lowering.overloadGuardedArrayBases(proven, map[*checker.Type]bool{})
	return readonly && !writable
}

// overloadGuardedArrayBases is whether proven's base-type chain, as nodeArrayBase walks it, reaches the
// library's ReadonlyArray, and whether it reaches its Array, walking every base rather than the first.
// Mutates: seen is the walk's record of the types it has met, shared down the bases so a base that leads back
// to itself ends the walk.
func (lowering *lowering) overloadGuardedArrayBases(
	proven *checker.Type,
	seen map[*checker.Type]bool,
) (readonly, writable bool) {
	if proven == nil || seen[proven] || proven.Flags()&checker.TypeFlagsObject == 0 {
		return false, false
	}
	seen[proven] = true
	if lowering.isLibraryType(proven, "ReadonlyArray") {
		return true, false
	}
	if lowering.isLibraryType(proven, "Array") {
		return false, true
	}
	target := proven
	if proven.ObjectFlags()&checker.ObjectFlagsReference != 0 && proven.Target() != nil {
		target = proven.Target()
	}
	if target.ObjectFlags()&checker.ObjectFlagsInterface == 0 {
		return false, false
	}
	for _, base := range lowering.checker.GetBaseTypes(target) {
		baseReadonly, baseWritable := lowering.overloadGuardedArrayBases(base, seen)
		readonly, writable = readonly || baseReadonly, writable || baseWritable
	}
	return readonly, writable
}

// overloadGuardedArrayProof is whether implementation serves overload's NodeArray result under the
// premise that a call passes its test: the body reads no arguments, holds no try, can't fall off its end,
// and every return in it, nested functions aside, is one of the two arms (overloadGuardedUndefinedReturn,
// overloadGuardedCheckedReturn). Anything else fails, and the overload stays refused for its result.
func (lowering *lowering) overloadGuardedArrayProof(implementation, overload *ast.Node) bool {
	guarded, found := lowering.overloadGuardedArrayOf(implementation, overload)
	if !found {
		return false
	}
	outerMapper := lowering.typeMapper
	defer func() { lowering.typeMapper = outerMapper }()
	lowering.typeMapper = nil
	statements := implementation.Body().AsBlock().Statements.Nodes
	if len(statements) == 0 || statements[len(statements)-1].Kind != ast.KindReturnStatement &&
		statements[len(statements)-1].Kind != ast.KindThrowStatement {
		return false // Falling off the end returns undefined, which no call whose array is present was promised.
	}
	// A body reading arguments can write a parameter by its position, and a finally runs its own code after
	// a return's value is read, between the checks and the caller.
	sloppy := false
	var scan func(node *ast.Node, nested bool)
	scan = func(node *ast.Node, nested bool) {
		if ast.IsIdentifier(node) && node.Text() == "arguments" || !nested && node.Kind == ast.KindTryStatement {
			sloppy = true
		}
		inner := nested || ast.IsFunctionLike(node)
		node.ForEachChild(func(child *ast.Node) bool {
			scan(child, inner)
			return false
		})
	}
	implementation.Body().ForEachChild(func(child *ast.Node) bool {
		scan(child, false)
		return false
	})
	if sloppy {
		return false
	}
	test := lowering.symbol(implementation.Parameters()[guarded.test.parameter].Name())
	promised := lowering.checker.GetReturnTypeOfSignature(lowering.checker.GetSignatureFromDeclaration(overload))
	proven := true
	var returns func(node *ast.Node)
	returns = func(node *ast.Node) {
		if !proven || ast.IsFunctionLike(node) {
			return // A nested function's return is its own result, not this call's.
		}
		if node.Kind == ast.KindReturnStatement &&
			!lowering.overloadGuardedReturn(implementation, overload, guarded, test, promised, node) {
			proven = false
			return
		}
		node.ForEachChild(func(child *ast.Node) bool {
			returns(child)
			return false
		})
	}
	implementation.Body().ForEachChild(func(child *ast.Node) bool {
		returns(child)
		return false
	})
	return proven
}

// overloadGuardedReturn is whether statement, a return in implementation's body, is one of the
// certificate's two arms: a name, declared once and never assigned anywhere in the body, nested functions
// included (predicateOverloadAssigned), returned either as the undefined arm or as a checked array.
func (lowering *lowering) overloadGuardedReturn(
	implementation, overload *ast.Node,
	guarded overloadGuardedArray,
	test *ast.Symbol,
	promised *checker.Type,
	statement *ast.Node,
) bool {
	expression := statement.AsReturnStatement().Expression
	if expression == nil {
		return false
	}
	returned := ast.SkipParentheses(expression)
	if !ast.IsIdentifier(returned) {
		return false
	}
	local := lowering.valueSymbol(returned)
	if local == nil || len(local.Declarations) != 1 || lowering.predicateOverloadAssigned(implementation, local) {
		return false
	}
	if lowering.overloadGuardedUndefinedReturn(implementation, overload, promised, statement, returned) {
		return true
	}
	return lowering.overloadGuardedCheckedReturn(implementation, guarded, test, statement, returned, local)
}

// overloadGuardedUndefinedReturn is the undefined arm (condition 6): returned is an implementation parameter,
// its type at the return narrowed by the checker to undefined alone, and the return is the first statement
// of the branch an if takes on `P === undefined` of that very parameter, so nothing runs between the test and
// the return. promised must hold `P & undefined` for the overload's own type of that parameter, or undefined
// itself: the value is the caller's argument, undefined, and only a call whose argument may be undefined is
// promised it. A return of anything else typed undefined, `return undefined` among them, isn't this arm.
func (lowering *lowering) overloadGuardedUndefinedReturn(
	implementation, overload *ast.Node,
	promised *checker.Type,
	statement, returned *ast.Node,
) bool {
	parameters := implementation.Parameters()
	index := lowering.overloadParameterIndex(parameters, returned)
	if index < 0 || index >= len(overload.Parameters()) {
		return false
	}
	narrowed := lowering.checker.GetTypeAtLocation(returned)
	if narrowed == nil ||
		narrowed.Flags()&checker.TypeFlagsUndefined == 0 ||
		narrowed.Flags()&checker.TypeFlagsUnion != 0 {
		return false
	}
	then := statement
	if statement.Parent != nil && statement.Parent.Kind == ast.KindBlock {
		if block := statement.Parent.AsBlock(); len(block.Statements.Nodes) == 0 ||
			block.Statements.Nodes[0] != statement {
			return false
		}
		then = statement.Parent
	}
	branch := then.Parent
	if branch == nil || branch.Kind != ast.KindIfStatement || branch.AsIfStatement().ThenStatement != then {
		return false
	}
	condition := ast.SkipParentheses(branch.AsIfStatement().Expression)
	if condition.Kind != ast.KindBinaryExpression ||
		condition.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsEqualsEqualsToken {
		return false
	}
	left, right := condition.AsBinaryExpression().Left, condition.AsBinaryExpression().Right
	if !(lowering.overloadParameterIndex(parameters, left) == index && lowering.overloadGuardedUndefined(right) ||
		lowering.overloadParameterIndex(parameters, right) == index && lowering.overloadGuardedUndefined(left)) {
		return false
	}
	given, _, rest, censusOverloadParameterError := lowering.censusOverloadParameter(overload.Parameters(), index)
	if censusOverloadParameterError != nil || rest || given == nil {
		return false
	}
	members := []*checker.Type{promised}
	if promised.Flags()&checker.TypeFlagsUnion != 0 {
		members = promised.Types()
	}
	for _, member := range members {
		parts, undefinedArm := lowering.overloadGuardedUndefinedArm(member)
		if !undefinedArm {
			continue
		}
		if len(parts) == 0 {
			return true
		}
		if len(parts) == 1 && checker.Checker_isTypeIdenticalTo(lowering.checker, parts[0], given) {
			return true
		}
	}
	return false
}

// overloadGuardedUndefined is whether node, past parentheses, names the global undefined.
func (lowering *lowering) overloadGuardedUndefined(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	return ast.IsIdentifier(unwrapped) && lowering.valueSymbol(unwrapped) == lowering.checker.GetUndefinedSymbol()
}

// overloadGuardedCheckedReturn is the checked arm (condition 3): local is a const declared in the body or one
// of its parameters, held as a NodeArray of the promised one's own interface, and the statement right before
// the return, in the same block, is the guard over it (overloadGuardedLoop). A label, a second statement or a
// write anywhere fails closed: the guard has to be the one statement between the last element check and the
// value the caller gets.
func (lowering *lowering) overloadGuardedCheckedReturn(
	implementation *ast.Node,
	guarded overloadGuardedArray,
	test *ast.Symbol,
	statement, returned *ast.Node,
	local *ast.Symbol,
) bool {
	declaration := local.Declarations[0]
	switch declaration.Kind {
	case ast.KindParameter:
		if declaration.Parent != implementation {
			return false
		}
	case ast.KindVariableDeclaration:
		if declaration.Parent == nil ||
			declaration.Parent.Flags&ast.NodeFlagsBlockScoped != ast.NodeFlagsConst ||
			ast.GetContainingFunction(declaration) != implementation {
			return false
		}
	default:
		return false
	}
	held := lowering.definedMembers(lowering.checker.GetTypeAtLocation(returned))
	if len(held) != 1 ||
		!lowering.overloadGuardedNodeArray(held[0]) ||
		held[0].Symbol() == nil ||
		held[0].Symbol() != guarded.array.Symbol() {
		return false
	}
	block := statement.Parent
	if block == nil || block.Kind != ast.KindBlock {
		return false
	}
	statements := block.AsBlock().Statements.Nodes
	position := slices.Index(statements, statement)
	if position < 1 {
		return false
	}
	return lowering.overloadGuardedLoop(implementation, guarded, test, statements[position-1], local)
}

// overloadGuardedLoop is whether guard is the element check over array: a for-of over array, no await, a
// const binding x, whose one statement is `if (!test(x)) F(...)` with no else, test the overload's own
// predicate parameter called with x where its claim reads (predicateOverloadCallTests), and F a call that
// never returns (overloadGuardedFails). tsc's form wraps the loop in `if (test !== undefined)` with no else,
// the loop its one statement; under the premise every served call keeps, that its test is passed and
// present, that branch is taken.
func (lowering *lowering) overloadGuardedLoop(
	implementation *ast.Node,
	guarded overloadGuardedArray,
	test *ast.Symbol,
	guard *ast.Node,
	array *ast.Symbol,
) bool {
	loop := guard
	if guard.Kind == ast.KindIfStatement {
		branch := guard.AsIfStatement()
		if branch.ElseStatement != nil || !lowering.overloadGuardedPresent(branch.Expression, test) {
			return false
		}
		loop = overloadGuardedOnly(branch.ThenStatement)
		if loop == nil {
			return false
		}
	}
	if loop.Kind != ast.KindForOfStatement {
		return false
	}
	iteration := loop.AsForInOrOfStatement()
	iterated := ast.SkipParentheses(iteration.Expression)
	if iteration.AwaitModifier != nil ||
		!ast.IsIdentifier(iterated) ||
		lowering.valueSymbol(iterated) != array ||
		iteration.Initializer == nil ||
		iteration.Initializer.Kind != ast.KindVariableDeclarationList {
		return false
	}
	bindings := iteration.Initializer.AsVariableDeclarationList().Declarations.Nodes
	if iteration.Initializer.Flags&ast.NodeFlagsBlockScoped != ast.NodeFlagsConst ||
		len(bindings) != 1 ||
		!ast.IsIdentifier(bindings[0].Name()) {
		return false
	}
	element := lowering.symbol(bindings[0].Name())
	check := overloadGuardedOnly(iteration.Statement)
	if check == nil || check.Kind != ast.KindIfStatement || check.AsIfStatement().ElseStatement != nil {
		return false
	}
	condition := ast.SkipParentheses(check.AsIfStatement().Expression)
	if condition.Kind != ast.KindPrefixUnaryExpression ||
		condition.AsPrefixUnaryExpression().Operator != ast.KindExclamationToken {
		return false
	}
	call := ast.SkipParentheses(condition.AsPrefixUnaryExpression().Operand)
	if call.Kind != ast.KindCallExpression ||
		call.AsCallExpression().QuestionDotToken != nil ||
		call.AsCallExpression().TypeArguments != nil {
		return false
	}
	callee := ast.SkipParentheses(call.AsCallExpression().Expression)
	if !ast.IsIdentifier(callee) ||
		lowering.valueSymbol(callee) != test ||
		!lowering.predicateOverloadCallTests(implementation, call, []predicateOverloadCallback{guarded.test}, element) {
		return false
	}
	failure := overloadGuardedOnly(check.AsIfStatement().ThenStatement)
	return failure != nil && lowering.overloadGuardedFails(failure)
}

// overloadGuardedOnly is statement itself, or the one statement of a block, or nil for a block of any other
// count.
func overloadGuardedOnly(statement *ast.Node) *ast.Node {
	if statement == nil || statement.Kind != ast.KindBlock {
		return statement
	}
	if statements := statement.AsBlock().Statements.Nodes; len(statements) == 1 {
		return statements[0]
	}
	return nil
}

// overloadGuardedPresent is whether condition, past parentheses, is `test !== undefined` or its mirror.
func (lowering *lowering) overloadGuardedPresent(condition *ast.Node, test *ast.Symbol) bool {
	comparison := ast.SkipParentheses(condition)
	if comparison.Kind != ast.KindBinaryExpression ||
		comparison.AsBinaryExpression().OperatorToken.Kind != ast.KindExclamationEqualsEqualsToken {
		return false
	}
	left, right := ast.SkipParentheses(
		comparison.AsBinaryExpression().Left,
	), ast.SkipParentheses(comparison.AsBinaryExpression().Right)
	names := func(node *ast.Node) bool { return ast.IsIdentifier(node) && lowering.valueSymbol(node) == test }
	return names(left) && lowering.overloadGuardedUndefined(right) ||
		names(right) && lowering.overloadGuardedUndefined(left)
}

// overloadGuardedFails is whether statement is a call that never returns: an expression statement calling a
// namespace's member, tsc's Debug.fail, with no ?., whose resolved signature's result is never, so the loop
// goes on, and the return is reached, only past a yes.
func (lowering *lowering) overloadGuardedFails(statement *ast.Node) bool {
	if statement.Kind != ast.KindExpressionStatement {
		return false
	}
	call := ast.SkipParentheses(statement.AsExpressionStatement().Expression)
	if call.Kind != ast.KindCallExpression || call.AsCallExpression().QuestionDotToken != nil {
		return false
	}
	callee := ast.SkipParentheses(call.AsCallExpression().Expression)
	if callee.Kind != ast.KindPropertyAccessExpression ||
		callee.AsPropertyAccessExpression().QuestionDotToken != nil ||
		!lowering.namespaceMember(callee) {
		return false
	}
	signature := lowering.checker.GetResolvedSignature(call)
	return signature != nil && lowering.checker.GetReturnTypeOfSignature(signature).Flags()&checker.TypeFlagsNever != 0
}

// overloadGuardedArrayCertified is whether censusOverload accepted overload by the guarded-array
// certificate, judged once per overload as overloadNodeTestCertified judges the node-test proof: an
// overload not yet judged, when its body passes the proof, is judged by running its set's census, which
// records the acceptance.
func (lowering *lowering) overloadGuardedArrayCertified(overload *ast.Node) (bool, error) {
	if overload == nil ||
		overload.Kind != ast.KindFunctionDeclaration ||
		overload.Body() != nil ||
		overload.Name() == nil {
		return false, nil
	}
	if certified, judged := lowering.overloadGuardedArrays[overload]; judged {
		return certified, nil
	}
	certified := false
	if implementation := lowering.censusImplementation(
		overload,
	); implementation != nil && lowering.overloadGuardedArrayProof(implementation, overload) {
		// Its own verdict, never its set's, as overloadCertified reads it (#4czdn4q).
		if overloadVerdictError := lowering.overloadVerdict(overload); overloadVerdictError != nil {
			return false, overloadVerdictError
		}
		certified = lowering.overloadGuardedArrays[overload]
	}
	lowering.noteOverloadGuardedArray(overload, certified)
	return certified, nil
}

// noteOverloadGuardedArray records whether census accepted overload by the guarded-array certificate.
func (lowering *lowering) noteOverloadGuardedArray(overload *ast.Node, certified bool) {
	if lowering.overloadGuardedArrays == nil {
		lowering.overloadGuardedArrays = map[*ast.Node]bool{}
	}
	lowering.overloadGuardedArrays[overload] = certified
}

// overloadGuardedArrayCall is nil when node, a direct call resolved to an overload the guarded-array
// certificate accepted, keeps the premises the certificate reads its body under, and NotYet at the call
// naming the first it doesn't keep. overloadCertificateCall asks it once the call's entry is direct, before
// the storage condition and before the callee or an argument is lowered.
func (lowering *lowering) overloadGuardedArrayCall(node, overload *ast.Node, resolved *checker.Signature) error {
	guarded, found := lowering.overloadGuardedArrayOf(lowering.censusImplementation(overload), overload)
	if !found {
		return lowering.notYet(node, overloadGuardedArrayWords+"whose test isn't found")
	}
	// The test is passed and present, so predicateArguments holds it to its claim at this call, and the
	// body's `test !== undefined` takes the branch that checks (condition 2).
	arguments := node.AsCallExpression().Arguments.Nodes
	if guarded.test.parameter >= len(arguments) || arguments[guarded.test.parameter].Kind == ast.KindSpreadElement {
		return lowering.notYet(node, overloadGuardedArrayWords+"made without its test")
	}
	passed := lowering.concrete(lowering.checker.GetTypeAtLocation(arguments[guarded.test.parameter]))
	if lowering.censusHasUndefined(passed) || passed.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return lowering.notYet(node, overloadGuardedArrayWords+"made with a test that may be absent")
	}
	// The claim at this call: its instance of TOut, and the element its predicate takes.
	target, _, why := lowering.overloadGuardedClaim(guarded, resolved)
	if why != "" {
		return lowering.notYet(node, overloadGuardedArrayWords+why)
	}
	fields, named := lowering.overloadGuardedMembership(target)
	if !named {
		return lowering.notYet(node, overloadGuardedArrayWords+
			"whose test's claim "+
			lowering.checker.TypeToString(target)+
			" reads fields the certificate can't name")
	}
	views := lowering.overloadGuardedViewsOf()
	// Condition 4: a getter answers each read afresh, so the yes a check read is no fact about the next read.
	// Judged by name across the program, which is wider than accessorReach and fails closed: a getter whose
	// name isn't known may have any name, so it stops every claim that reads a field.
	if getter := views.getters[""]; getter != nil && len(fields) != 0 {
		return lowering.notYet(
			node,
			overloadGuardedArrayWords+
				"in a program with a getter whose name isn't known, at "+
				lowering.program.Where(getter),
		)
	}
	for _, field := range fields {
		if getter := views.getters[field]; getter != nil {
			return lowering.notYet(node, overloadGuardedArrayWords+
				"whose test's claim reads "+
				field+
				", a getter's name at "+
				lowering.program.Where(getter))
		}
	}
	// Road B (overload_certificate_visit_nodes_reads.go): the claim's membership is checked at every keyed
	// read, so nothing need hold between the check and the read.
	served, overloadGuardedReadsServeError := lowering.overloadGuardedReadsServe(node, target)
	if overloadGuardedReadsServeError != nil || served {
		return overloadGuardedReadsServeError
	}
	return lowering.notYet(node, overloadGuardedArrayWords+
		"whose test's claim "+
		lowering.checker.TypeToString(target)+
		" has no membership its reads can check from its kind alone")
}

// overloadGuardedClaim is the claim at a direct call resolved to an overload of the certificate's shape: its
// instance of TOut and the element its predicate takes, read from resolved's own test parameter, or the words
// that say why there's none.
func (lowering *lowering) overloadGuardedClaim(
	guarded overloadGuardedArray,
	resolved *checker.Signature,
) (target, element *checker.Type, why string) {
	parameters := resolved.Parameters()
	if guarded.test.parameter >= len(parameters) {
		return nil, nil, "whose test isn't found"
	}
	signatures := lowering.checker.GetSignaturesOfType(
		lowering.withoutUndefined(lowering.checker.GetTypeOfSymbol(parameters[guarded.test.parameter])),
		checker.SignatureKindCall,
	)
	if len(signatures) != 1 {
		return nil, nil, "whose test isn't one function"
	}
	claim := predicateOfSignature(lowering.checker, signatures[0])
	takes := signatures[0].Parameters()
	if claim == nil || claim.Type() == nil || guarded.test.claimed >= len(takes) {
		return nil, nil, "whose test claims nothing"
	}
	return lowering.concrete(
		claim.Type(),
	), lowering.concrete(lowering.checker.GetTypeOfSymbol(takes[guarded.test.claimed])), ""
}

// overloadGuardedMembership is the fields a check of target reads, as predicateMembership reads them: none
// for a primitive or undefined, tested by typeof, kind for a member tagged by a kind literal, and none for a
// branded supertype, which is tested as an object while its views check each field where it's read. Any
// other member, a branded refinement or an untagged object among them, answers false, so the call is NotYet.
func (lowering *lowering) overloadGuardedMembership(target *checker.Type) ([]string, bool) {
	members := []*checker.Type{target}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		members = target.Types()
	}
	fields := []string{}
	for _, member := range members {
		switch {
		case member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull|checker.TypeFlagsStringLike|checker.TypeFlagsNumberLike|checker.TypeFlagsBooleanLike) != 0:
		case member.Flags()&checker.TypeFlagsObject != 0 &&
			!isClassInstance(member) &&
			lowering.fieldLiteral(member, "kind") != nil:
			if !slices.Contains(fields, "kind") {
				fields = append(fields, "kind")
			}
		case member.Flags()&checker.TypeFlagsObject != 0 &&
			!isClassInstance(member) &&
			lowering.brandedSupertype(member):
		default:
			return nil, false
		}
	}
	return fields, true
}

// overloadGuardedViews is what the certificate reads of the whole program, once: the first getter of each
// name, "" for one whose name isn't known (condition 4).
type overloadGuardedViews struct {
	getters map[string]*ast.Node
}

// overloadGuardedViewsOf walks the program's own files, as overloadCallbackOwnSlice does, once per lowering.
// Each getter is the program's, whether or not it lowers, so the answer never leans on the order stops come in.
func (lowering *lowering) overloadGuardedViewsOf() *overloadGuardedViews {
	if lowering.overloadGuardedViews != nil {
		return lowering.overloadGuardedViews
	}
	views := &overloadGuardedViews{getters: map[string]*ast.Node{}}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindGetAccessor {
			name, known := memberKeyText(node)
			if !known {
				name = ""
			}
			if views.getters[name] == nil {
				views.getters[name] = node
			}
		}
		return node.ForEachChild(visit)
	}
	for _, file := range lowering.program.SourceFiles() {
		if load.IsNodeLibrary(file) ||
			strings.HasPrefix(file.FileName().AsString(), "bundled:///node/node_modules/undici-types/") {
			continue
		}
		file.AsNode().ForEachChild(visit)
	}
	lowering.overloadGuardedViews = views
	return views
}
