package lower

import (
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
)

// refuseGenericVoidReads refuses an instantiation of a generic at void whose body reads the value
// (#p7t8tmh part 2, ruled Oct 27 and 28). Adamic monomorphizes, so `showAll<T>(xs: T[])` called with a
// void[] is a body where every T is void, and a discard released what Node kept: String(x) there
// would print undefined where Node prints 42. Within the body a type parameter bound to void is a void
// value, and one bound to a type holding void is a void position, so the void-container classifier
// judges every expression whose type mentions it, with the same list of moves: one classifier for the
// generic and the concrete case. A body that only moves its T values (stores them in slots of exactly
// T, returns them, reads length) stays legal.
//
// bound maps each declared type parameter to what this instantiation makes it, or nil where it
// couldn't be read back; resolved and target are the call's signature and the declaration's, read for
// an unmapped parameter, which fails closed. Each declaration is judged once per binding.
func (lowering *lowering) refuseGenericVoidReads(
	where, declaration *ast.Node,
	bound map[*checker.Type]*checker.Type,
	target, resolved *checker.Signature,
) error {
	voidBound := map[*checker.Type]bool{}
	names := []string{}
	// The memo keys on each binding's type itself, never its rendering: two types that print alike
	// (a local Box in each of two modules) are judged apart.
	identities := []string{}
	unmapped := false
	for _, parameter := range declaration.TypeParameters() {
		parameterType := lowering.checker.GetTypeAtLocation(parameter.Name())
		concrete, known := bound[parameterType]
		if !known || concrete == nil {
			unmapped = true
			continue
		}
		switch {
		case concrete.Flags() == checker.TypeFlagsVoid:
			voidBound[parameterType] = true
		case lowering.holdsVoid(concrete):
			voidBound[parameterType] = false
		default:
			continue
		}
		names = append(names, parameter.Name().Text()+" = "+lowering.checker.TypeToString(concrete))
		identities = append(identities, parameter.Name().Text()+"="+fmt.Sprintf("%p", concrete))
	}
	if unmapped && lowering.signatureReachesVoid(target, resolved) {
		// A type parameter not read back (it stands only inside an object, { items: T[] }) is taken to
		// be void itself, the strictest binding, when the resolved signature holds void where the
		// declared one is generic.
		for _, parameter := range declaration.TypeParameters() {
			parameterType := lowering.checker.GetTypeAtLocation(parameter.Name())
			if concrete, known := bound[parameterType]; (!known || concrete == nil) &&
				!lowering.genericVoidProvenNonvoid(declaration, parameterType, target, resolved) {
				voidBound[parameterType] = true
				names = append(names, parameter.Name().Text()+" = void (read from the signature)")
				identities = append(identities, parameter.Name().Text()+"=unmapped")
			}
		}
	}
	if len(voidBound) == 0 {
		return nil
	}
	sort.Strings(names)
	sort.Strings(identities)
	key := lowering.program.Where(declaration) + ";" + strings.Join(identities, ";")
	if verdict, judged := lowering.genericVoidVerdicts[key]; judged {
		return verdict
	}
	outerBound, outerHolders := lowering.voidBound, lowering.voidHolders
	lowering.voidBound, lowering.voidHolders = voidBound, map[*checker.Type]bool{}
	read, role := lowering.genericVoidRead(declaration)
	lowering.voidBound, lowering.voidHolders = outerBound, outerHolders
	var verdict error
	if read != nil {
		name := "the generic"
		if declarationName := declaration.Name(); declarationName != nil {
			name = declarationName.Text()
		}
		verdict = &Refused{
			Where: lowering.program.Where(where),
			What: "a generic instantiated at void whose body reads the value: " +
				name +
				"'s " +
				strings.Join(names, ", ") +
				", read at " +
				lowering.program.Where(read) +
				" " +
				role,
			Fix: "give the function a return type, or don't hand a void container to a generic that reads its elements (adamic/no-void-read)",
		}
	}
	if lowering.genericVoidVerdicts == nil {
		lowering.genericVoidVerdicts = map[string]error{}
	}
	lowering.genericVoidVerdicts[key] = verdict
	return verdict
}

// #za80713 cause 256, Nov 29 ruling: transfer a selected overload's binder only
// across matching declarations and a checked instance (#c0cn7x8: read a resolved
// binder, never infer it back). Read only closed nonvoid bindings on this road.
func (lowering *lowering) genericVoidCallBindings(
	declaration *ast.Node,
	target, resolved *checker.Signature,
	bound map[*checker.Type]*checker.Type,
) map[*checker.Type]*checker.Type {
	selected := resolved.Target()
	if selected == nil || selected == target || target.Declaration() != declaration {
		return bound
	}
	overload := selected.Declaration()
	if overload == nil || overload.Body() != nil || lowering.censusImplementation(overload) != declaration {
		return bound
	}
	parameters, overloadParameters := declaration.TypeParameters(), overload.TypeParameters()
	if len(parameters) == 0 || len(parameters) != len(overloadParameters) {
		return bound
	}
	implementationBinders := make([]*checker.Type, len(parameters))
	missing := false
	for index, parameter := range parameters {
		implementationBinders[index] = lowering.checker.GetTypeAtLocation(parameter.Name())
		missing = missing || bound[implementationBinders[index]] == nil
	}
	if !missing || !lowering.signatureReachesVoid(target, resolved) {
		return bound
	}
	field := reflect.ValueOf(resolved).Elem().FieldByName("mapper")
	if !field.IsValid() || field.Kind() != reflect.Pointer || field.IsNil() {
		return bound
	}
	// Unsafe: the field is the checker's *TypeMapper, which typeMapper stands for and only hands back to the checker,
	// never reading through it.
	overloadMapper := (*typeMapper)(field.UnsafePointer())
	givenBinders := make([]*checker.Type, len(parameters))
	for index, parameter := range parameters {
		other := overloadParameters[index]
		constraint := parameter.AsTypeParameterDeclaration().Constraint
		otherConstraint := other.AsTypeParameterDeclaration().Constraint
		if parameter.Name().Text() != other.Name().Text() || (constraint == nil) != (otherConstraint == nil) ||
			constraint != nil && !checker.CheckerIsTypeIdenticalTo(
				lowering.checker,
				lowering.checker.GetTypeAtLocation(constraint),
				lowering.checker.GetTypeAtLocation(otherConstraint),
			) {
			return bound
		}
		binder := lowering.checker.GetTypeAtLocation(other.Name())
		concrete := lowering.concrete(instantiateType(lowering.checker, binder, overloadMapper))
		if concrete == nil || concrete == binder {
			return bound
		}
		givenBinders[index] = concrete
	}

	mapper := newTypeMapper(implementationBinders, givenBinders)
	instantiate := func(subjectType *checker.Type) *checker.Type {
		return lowering.concrete(instantiateType(lowering.checker, subjectType, mapper))
	}
	takes, gives := target.Parameters(), resolved.Parameters()
	if len(takes) < len(gives) {
		return bound
	}
	for index, provided := range gives {
		if !lowering.checker.IsTypeAssignableTo(
			lowering.concrete(lowering.checker.GetTypeOfSymbol(provided)),
			instantiate(lowering.checker.GetTypeOfSymbol(takes[index])),
		) {
			return bound
		}
	}
	if !lowering.checker.IsTypeAssignableTo(
		instantiate(lowering.checker.GetReturnTypeOfSignature(target)),
		lowering.concrete(lowering.checker.GetReturnTypeOfSignature(resolved)),
	) {
		return bound
	}
	supplemented := make(map[*checker.Type]*checker.Type, len(bound)+len(parameters))
	maps.Copy(supplemented, bound)
	for index, binder := range implementationBinders {
		if supplemented[binder] == nil && lowering.genericVoidBindingNonvoid(binder, givenBinders[index]) {
			supplemented[binder] = givenBinders[index]
		}
	}
	return supplemented
}

// genericVoidProvenNonvoid suppresses the fallback only for a binding this call's own
// mapper proves closed, including signature metadata, and nonvoid. The separate
// signature walk can hit its depth cap at 32
// in a result even when the triggering node is not void. Reading the exact binding
// there leaves the cap, instanceTypes and subsequent body lowering unchanged.
func (lowering *lowering) genericVoidProvenNonvoid(
	declaration *ast.Node,
	binder *checker.Type,
	target, resolved *checker.Signature,
) bool {
	if target == nil || resolved == nil || target.Declaration() != declaration || resolved.Target() != target {
		return false
	}
	field := reflect.ValueOf(resolved).Elem().FieldByName("mapper")
	if !field.IsValid() || field.Kind() != reflect.Pointer || field.IsNil() {
		return false
	}
	// Unsafe: the field is the checker's *TypeMapper, which typeMapper stands for and only hands back to the checker,
	// never reading through it.
	concrete := lowering.concrete(instantiateType(lowering.checker, binder, (*typeMapper)(field.UnsafePointer())))
	return lowering.genericVoidBindingNonvoid(binder, concrete)
}

func (lowering *lowering) genericVoidBindingNonvoid(binder, concrete *checker.Type) bool {
	if concrete == nil ||
		concrete == binder ||
		concrete.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsTypeParameter|
			checker.TypeFlagsVoid) != 0 {
		return false
	}
	return !lowering.voidReadBindingOpen(concrete, map[*checker.Type]bool{}, map[*checker.Type]bool{}) &&
		!lowering.holdsVoid(concrete)
}

// voidReadBindingOpen owns the closure walk because relationSlotHolds chooses
// its signature edges internally. Reusing that traversal would leave metadata
// unchecked in nested signatures. Type identity keeps recursive revisits safe
// across scopes as in relationSlotHolds.
// Mutates: visited is the walk's set of types met, shared with every call the walk makes, so each type is walked
// once.
func (lowering *lowering) voidReadBindingOpen(slot *checker.Type, bound, visited map[*checker.Type]bool) bool {
	if slot == nil {
		return false
	}
	if slot.Flags()&checker.TypeFlagsTypeParameter != 0 {
		return !bound[slot]
	}
	if slot.Flags()&checker.TypeFlagsInstantiable != 0 || slot.ObjectFlags()&checker.ObjectFlagsMapped != 0 {
		return true
	}
	if visited[slot] {
		return false
	}
	visited[slot] = true
	var parts []*checker.Type
	if slot.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		parts = append(parts, slot.Types()...)
	}
	if alias := slot.Alias(); alias != nil {
		parts = append(parts, alias.TypeArguments()...)
	}
	if slot.Flags()&checker.TypeFlagsObject != 0 {
		if slot.ObjectFlags()&checker.ObjectFlagsReference != 0 {
			parts = append(parts, lowering.checker.GetTypeArguments(slot)...)
		}
		if slot.ObjectFlags()&checker.ObjectFlagsAnonymous != 0 {
			for _, property := range lowering.checker.GetPropertiesOfType(slot) {
				parts = append(parts, lowering.checker.GetTypeOfSymbol(property))
			}
			for _, info := range lowering.checker.GetIndexInfosOfType(slot) {
				parts = append(parts, info.ValueType())
			}
			for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
				for _, signature := range lowering.checker.GetSignaturesOfType(slot, kind) {
					if lowering.voidReadSignatureOpen(signature, bound, visited) {
						return true
					}
				}
			}
		}
	}
	for _, part := range parts {
		if lowering.voidReadBindingOpen(part, bound, visited) {
			return true
		}
	}
	return false
}

// voidReadSignatureOpen checks the complete signature under its own binders.
func (lowering *lowering) voidReadSignatureOpen(
	signature *checker.Signature,
	bound, visited map[*checker.Type]bool,
) bool {
	declared := signature.TypeParameters()
	binders := bound
	if len(declared) != 0 {
		binders = maps.Clone(bound)
		for _, parameter := range declared {
			binders[parameter] = true
		}
	}
	if receiver := signature.ThisParameter(); receiver != nil &&
		lowering.voidReadBindingOpen(lowering.checker.GetTypeOfSymbol(receiver), binders, visited) {
		return true
	}
	for _, parameter := range declared {
		constraint := lowering.checker.GetConstraintOfTypeParameter(parameter)
		defaultType := lowering.checker.GetDefaultFromTypeParameter(parameter)
		if lowering.voidReadBindingOpen(constraint, binders, visited) ||
			lowering.voidReadBindingOpen(defaultType, binders, visited) {
			return true
		}
		// The checker also returns nil for circular metadata. A declared edge
		// with no resolved type cannot establish closure.
		if symbol := parameter.Symbol(); symbol != nil {
			for _, declaration := range symbol.Declarations() {
				if ast.IsTypeParameterDeclaration(declaration) {
					node := declaration.AsTypeParameterDeclaration()
					if constraint == nil && node.Constraint != nil || defaultType == nil && node.DefaultType != nil {
						return true
					}
				}
			}
		}
	}
	for _, parameter := range signature.Parameters() {
		if lowering.voidReadBindingOpen(lowering.checker.GetTypeOfSymbol(parameter), binders, visited) {
			return true
		}
	}
	if predicate := lowering.checker.GetTypePredicateOfSignature(signature); predicate != nil &&
		lowering.voidReadBindingOpen(predicate.Type(), binders, visited) {
		return true
	}
	return lowering.voidReadBindingOpen(lowering.checker.GetReturnTypeOfSignature(signature), binders, visited)
}

// signatureReachesVoid is whether a parameter or the result the declaration states generically is,
// as this call resolved it, void or a type holding void.
func (lowering *lowering) signatureReachesVoid(target, resolved *checker.Signature) bool {
	if target == nil || resolved == nil {
		return true // Nothing to read back: fail closed.
	}
	reaches := func(declared, given *checker.Type) bool {
		return declared != given &&
			given != nil &&
			lowering.voidAnywhere(lowering.concrete(given), 0, map[*checker.Type]bool{})
	}
	declared, given := target.Parameters(), resolved.Parameters()
	for index := range declared {
		if index < len(given) &&
			reaches(lowering.checker.GetTypeOfSymbol(declared[index]), lowering.checker.GetTypeOfSymbol(given[index])) {
			return true
		}
	}
	return reaches(
		lowering.checker.GetReturnTypeOfSignature(target),
		lowering.checker.GetReturnTypeOfSignature(resolved),
	)
}

// genericVoidRead walks a declaration's body (nested functions and a class's members included) and
// returns the first expression whose use reads a void value or a void position, with its role.
func (lowering *lowering) genericVoidRead(declaration *ast.Node) (*ast.Node, string) {
	var read *ast.Node
	role := ""
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if read != nil {
			return true
		}
		if found := lowering.genericVoidUse(node); found != "" {
			read, role = node, found
			return true
		}
		return node.ForEachChild(visit)
	}
	declaration.ForEachChild(visit)
	return read, role
}

// genericVoidUse judges one node in a body where type parameters are bound to void: a void value by
// voidValueUse, a container holding void by the classifier's own rule.
func (lowering *lowering) genericVoidUse(node *ast.Node) string {
	if node.Kind == ast.KindParenthesizedExpression || !lowering.isExpression(node) || ast.IsDeclarationName(node) {
		return ""
	}
	if node.Kind == ast.KindExpressionWithTypeArguments {
		return "" // A heritage clause names a type, and holds no value.
	}
	if ast.IsAssignmentTarget(node) {
		// ??=, ||= and &&= read their target before they decide to write it (Lower, on #p7t8tmh).
		site := node
		for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
			site = site.Parent
		}
		if parent := site.Parent; parent != nil &&
			parent.Kind == ast.KindBinaryExpression &&
			parent.AsBinaryExpression().Left == site &&
			logicalAssignment(parent.AsBinaryExpression().OperatorToken.Kind) &&
			lowering.isVoidValue(lowering.checker.GetTypeAtLocation(node)) {
			return "as the target of " + scanner.TokenToString(parent.AsBinaryExpression().OperatorToken.Kind)
		}
		return ""
	}
	if node.Parent != nil &&
		node.Parent.Kind == ast.KindPropertyAccessExpression &&
		node.Parent.AsPropertyAccessExpression().Name() == node {
		return ""
	}
	source := lowering.checker.GetTypeAtLocation(node)
	switch {
	case source == nil:
		return ""
	case lowering.isVoidValue(source):
		return lowering.voidValueUse(node, source)
	case lowering.holdsVoid(source):
		return lowering.voidContainerUse(node, source)
	}
	return ""
}

// voidValueUse is H2's rule for a value of a type parameter bound to void: a discard keeps it, a slot
// of exactly that parameter keeps it, and flowing on where the whole expression stands keeps it while
// the whole is judged in turn. Every other use reads it, identity included, since === compares the
// value itself.
func (lowering *lowering) voidValueUse(node *ast.Node, source *checker.Type) string {
	site := node
	for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
		site = site.Parent
	}
	parent := site.Parent
	if parent == nil {
		return "as a value"
	}
	keeps := func(target *checker.Type, role string) string {
		if target == nil || !lowering.voidKeepsPosition(source, target, 0, map[[2]*checker.Type]bool{}) {
			return "as " + role
		}
		return ""
	}
	switch parent.Kind {
	case ast.KindExpressionStatement, ast.KindVoidExpression:
		return ""
	case ast.KindForStatement:
		statement := parent.AsForStatement()
		if statement.Initializer == site || statement.Incrementor == site {
			return ""
		}
		return "as a loop condition"
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindCommaToken:
			if binary.Left == site {
				return ""
			}
			return lowering.voidContainerFlows(parent)
		case ast.KindAmpersandAmpersandToken, ast.KindBarBarToken, ast.KindQuestionQuestionToken:
			if binary.Right == site {
				return lowering.voidContainerFlows(parent)
			}
		case ast.KindEqualsToken:
			return keeps(lowering.checker.GetTypeAtLocation(binary.Left), "an assigned value")
		}
		return "as an operand of " + scanner.TokenToString(binary.OperatorToken.Kind)
	case ast.KindConditionalExpression:
		if parent.AsConditionalExpression().Condition == site {
			return "as a condition"
		}
		return lowering.voidContainerFlows(parent)
	case ast.KindArrayLiteralExpression:
		return lowering.voidContainerFlows(parent)
	case ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment:
		return lowering.voidContainerFlows(parent.Parent)
	case ast.KindAwaitExpression, ast.KindNonNullExpression:
		return lowering.voidContainerFlows(parent)
	case ast.KindAsExpression, ast.KindSatisfiesExpression:
		if role := keeps(lowering.checker.GetTypeAtLocation(parent), "an assertion's operand"); role != "" {
			return role
		}
		return lowering.voidContainerFlows(parent)
	case ast.KindVariableDeclaration, ast.KindParameter, ast.KindPropertyDeclaration, ast.KindBindingElement:
		name := parent.Name()
		if name == nil || name.Kind != ast.KindIdentifier {
			return "as a destructured value"
		}
		return keeps(lowering.checker.GetTypeAtLocation(name), "a binding's initializer")
	case ast.KindReturnStatement, ast.KindArrowFunction:
		function := parent
		if parent.Kind == ast.KindReturnStatement {
			function = ast.GetContainingFunction(parent)
		} else if parent.Body() != site {
			return "as a value"
		}
		if function == nil || !ast.IsFunctionLike(function) {
			return "as a returned value"
		}
		signature := lowering.checker.GetSignatureFromDeclaration(function)
		if signature == nil {
			return "as a returned value"
		}
		returns := lowering.checker.GetReturnTypeOfSignature(signature)
		if returns.Flags() == checker.TypeFlagsVoid {
			return "" // #se1zcgr's discard: returned from a function that returns exactly void.
		}
		if ast.HasSyntacticModifier(function, ast.ModifierFlagsAsync) &&
			keeps(checker.CheckerGetAwaitedType(lowering.checker, returns), "") == "" {
			return ""
		}
		return keeps(returns, "a returned value")
	case ast.KindCallExpression, ast.KindNewExpression:
		if parent.Kind == ast.KindCallExpression && parent.AsCallExpression().Expression == site {
			break
		}
		return keeps(lowering.argumentSlot(parent, site), "an argument")
	case ast.KindTemplateSpan:
		return "as a template literal part"
	case ast.KindTypeOfExpression:
		return "as typeof's operand"
	case ast.KindSpreadElement, ast.KindSpreadAssignment:
		return "as a spread"
	}
	return "as a value"
}

// genericVoidBinding reads what each of a class's type parameters is in classType, for
// refuseGenericVoidReads at the class's instantiation.
func (lowering *lowering) genericVoidBinding(
	declaration *ast.Node,
	typeArguments []*checker.Type,
) map[*checker.Type]*checker.Type {
	bound := map[*checker.Type]*checker.Type{}
	for index, parameter := range declaration.TypeParameters() {
		if index < len(typeArguments) {
			bound[lowering.checker.GetTypeAtLocation(parameter.Name())] = typeArguments[index]
		}
	}
	return bound
}

// voidAnywhere is whether void appears anywhere in `subjectType`: at a position holdsVoid walks, and also in a
// signature's parameters and result, where holdsVoid doesn't look. Only the unmapped fallback asks:
// `{ make: () => T }` resolved to `{ make: () => void }` hands the body a T through a call (Lower, on
// #p7t8tmh), and a parameter that can't be read back is judged as void when this says so.
// Mutates: seen is the walk's set of types met, shared with every call the walk makes, so each type is walked once.
func (lowering *lowering) voidAnywhere(subjectType *checker.Type, depth int, seen map[*checker.Type]bool) bool {
	if subjectType == nil || seen[subjectType] {
		return false
	}
	if subjectType.Flags() == checker.TypeFlagsVoid || depth >= 32 {
		return true // Past the depth bound it fails closed.
	}
	seen[subjectType] = true
	if subjectType.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range subjectType.Types() {
			if lowering.voidAnywhere(member, depth+1, seen) {
				return true
			}
		}
		return false
	}
	if subjectType.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	if lowering.holdsVoid(subjectType) {
		return true
	}
	if subjectType.ObjectFlags()&checker.ObjectFlagsReference != 0 && subjectType.Target() != nil {
		for _, argument := range lowering.checker.GetTypeArguments(subjectType) {
			if lowering.voidAnywhere(argument, depth+1, seen) {
				return true
			}
		}
	}
	for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
		for _, signature := range lowering.checker.GetSignaturesOfType(subjectType, kind) {
			if lowering.voidAnywhere(lowering.checker.GetReturnTypeOfSignature(signature), depth+1, seen) {
				return true
			}
			for _, parameter := range signature.Parameters() {
				if lowering.voidAnywhere(lowering.checker.GetTypeOfSymbol(parameter), depth+1, seen) {
					return true
				}
			}
		}
	}
	for _, property := range lowering.checker.GetPropertiesOfType(subjectType) {
		if lowering.voidAnywhere(lowering.checker.GetTypeOfSymbol(property), depth+1, seen) {
			return true
		}
	}
	return false
}
