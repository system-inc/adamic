package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// methodViewOwnedElsewhere reports whether another rule already stops a value of type source going where
// the program view target is held, in its own words, so the method arm would be a second stop on the same
// road: a registered host object's view is the host view walk's (nodeHostViewReach, which stops a member
// no registration names: an Intl.Collator seen as { compare: F }, #zjndrx5's pins), and an array, Map or
// Set going where a plain object type is held is lowering_shape_fit.go's (#nw6d7ws: a Set seen as { has(x: string):
// boolean }). It defers only when that rule judges this very pair a stop, so it can't fail open.
func (lowering *lowering) methodViewOwnedElsewhere(source, target *checker.Type) bool {
	if _, host := lowering.nodeHostObject(source); host {
		return true
	}
	stop, judged := lowering.shapeFit(source, target, false)
	return judged && stop != ""
}

// optionalWidened is the first field of target a view of source would hide: an optional field the
// source doesn't hold, at any depth, or a lib-declared member the runtime's shape lacks (unstored). It's
// nil where there's none. Its walk is optionalWidenedEach's, stopped at the first.
func (lowering *lowering) optionalWidened(
	source, target *checker.Type,
	skip map[string]bool,
	visited map[[2]*checker.Type]bool,
) *optionalWidening {
	var first *optionalWidening
	lowering.optionalWidenedEach(source, target, skip, visited, false, func(found *optionalWidening) bool {
		first = found
		return true
	})
	return first
}

// optionalWidenings is every field optionalWidened's walk finds hidden, in the order it meets them, not
// only the first: a relation view must check each one it lets cross (lowering_relation_views.go).
func (lowering *lowering) optionalWidenings(source, target *checker.Type, skip map[string]bool) []optionalWidening {
	var all []optionalWidening
	lowering.optionalWidenedEach(source, target, skip, map[[2]*checker.Type]bool{}, false, func(
		found *optionalWidening,
	) bool {
		all = append(all, *found)
		return false
	})
	return all
}

// optionalWidenedEach walks the relation from source to target and hands each field it finds hidden to
// each, which says whether to stop there. It says whether the walk stopped. constrained says the walk
// is already under a type parameter's or another instantiable type's constraint, and marks what it
// finds there.
// Mutates: visited is the walk's record of the pairs it has judged, shared down the recursion so a pair that
// leads back to itself ends the walk.
func (lowering *lowering) optionalWidenedEach(
	source, target *checker.Type,
	skip map[string]bool,
	visited map[[2]*checker.Type]bool,
	constrained bool,
	each func(*optionalWidening) bool,
) bool {
	if source == nil || target == nil {
		return false
	}
	from := source
	if weak := lowering.weakTarget(source); weak != nil {
		from = weak
	}
	to := target
	if weak := lowering.weakTarget(target); weak != nil {
		to = weak
	}
	// A Pick of a record holds the whole record (lowering_records_partial.go), so none of its fields is hidden.
	if base := lowering.pickedRecordBase(from); base != nil {
		from = base
	}
	// Only an accepted assignment is a widening. Function rest parameters and checked
	// downcasts can pair unrelated types; those belong to their own relation rules.
	if skip == nil && !lowering.checker.IsTypeAssignableTo(from, to) {
		return false
	}
	if from == to || visited[[2]*checker.Type{from, to}] {
		return false
	}
	visited[[2]*checker.Type{from, to}] = true
	// An intersection tsc reduces to never, whose discriminants conflict, holds no value, so it has no
	// field to hide, as never itself doesn't (the exemption below): transformers/ts.ts:1054's
	// ParameterPropertyDeclaration field. Only a reduction tsc has already computed is read. The
	// assignability check above computes it for every source it relates, and a source it didn't is judged
	// as an inhabited one, which fails closed.
	if reducedNeverIntersection(from) {
		return false
	}
	if from.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range from.Types() {
			if lowering.optionalWidenedEach(member, to, skip, visited, constrained, each) {
				return true
			}
		}
		return false
	}
	if to.Flags()&checker.TypeFlagsUnion != 0 {
		// A value enters a union that names its own type as that member, so no other member's field is
		// hidden from it. Seeing the union as another member later is a view of its own, checked there.
		for _, member := range to.Types() {
			if member == from {
				return false
			}
		}
		for _, member := range to.Types() {
			if lowering.checker.IsTypeAssignableTo(from, member) {
				if lowering.optionalWidenedEach(from, member, skip, visited, constrained, each) {
					return true
				}
			}
		}
		return false
	}
	if from.Flags()&checker.TypeFlagsTypeParameter != 0 {
		return lowering.optionalWidenedEach(
			lowering.checker.GetBaseConstraintOfType(from),
			to,
			skip,
			visited,
			true,
			each,
		)
	}
	if to.Flags()&checker.TypeFlagsTypeParameter != 0 {
		return lowering.optionalWidenedEach(
			from,
			lowering.checker.GetBaseConstraintOfType(to),
			skip,
			visited,
			true,
			each,
		)
	}
	if to.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 {
		return false
	}
	// Sources without Object or Intersection flags that need the walk are object,
	// unknown and instantiable types without a different base constraint.
	// Keep never and nullish values exempt: they have no fields to hide. Keep any
	// exempt as a host value or a hatch other rules judge, not a structural source.
	// Keep every primitive exempt. Seeing a primitive as an object type is a
	// representation question owned by #thrpakr (NotYet there, brands exempt).
	// A phantom brand's optional member never exists on the primitive it holds.
	if from.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 {
		if from.Flags()&checker.TypeFlagsAny != 0 {
			return false
		}
		if from.Flags()&(checker.TypeFlagsNever|checker.TypeFlagsNull|checker.TypeFlagsUndefined|
			checker.TypeFlagsVoid) != 0 {
			return false
		}
		if from.Flags()&checker.TypeFlagsPrimitive != 0 {
			return false
		}
		if from.Flags()&checker.TypeFlagsInstantiable != 0 {
			// The recursion asks again whether the constraint is assignable to target, and reads nil when it
			// isn't. That's safe: tsc relates an instantiable source to an object target through its
			// constraint, so an accepted source whose constraint isn't assignable was related another way
			// (to itself, or through a type parameter), which the arms above judge.
			if constraint := lowering.checker.GetBaseConstraintOfType(
				from,
			); constraint != nil && constraint != from {
				return lowering.optionalWidenedEach(constraint, to, skip, visited, true, each)
			}
		}
	}
	// Container elements are views too. Avoid walking library methods, whose generic signatures
	// describe operations rather than value fields.
	if (lowering.isArrayType(from) || checker.IsTupleType(from)) &&
		(lowering.isArrayType(to) || checker.IsTupleType(to)) {
		sources, targets := lowering.checker.GetTypeArguments(from), lowering.checker.GetTypeArguments(to)
		for index, inside := range sources {
			at := index
			if !checker.IsTupleType(to) {
				at = 0
			}
			if at < len(targets) {
				if lowering.optionalWidenedEach(inside, targets[at], nil, visited, constrained, each) {
					return true
				}
			}
		}
		return false
	}
	for _, property := range lowering.checker.GetPropertiesOfType(to) {
		if skip[property.Name()] {
			continue
		}
		declared := lowering.checker.GetPropertyOfType(from, property.Name())
		if declared == nil {
			if property.Flags()&ast.SymbolFlagsOptional != 0 &&
				!lowering.classOptionalAbsent(from, property.Name()) &&
				!lowering.recordAddedNameChecked(from, to, property) {
				if each(&optionalWidening{
					property:    property.Name(),
					source:      from,
					target:      to,
					constrained: constrained,
				}) {
					return true
				}
			}
			continue
		}
		if libraryServedRegExpTest(declared) {
			lowering.regexpServedView = true
		}
		// A view the program declares, naming a member the source has only as a lib-declared member the
		// runtime shape lacks, would read it absent natively. A view that names it as the same library
		// member is read through that member, which the inherited library member refusal stops.
		if owner, method := libraryUnstoredMemberOf(declared); owner != "" &&
			libraryUnstoredMember(property) == "" &&
			(!method || programDeclared(property) && !lowering.methodViewOwnedElsewhere(from, to)) {
			name := property.Name()
			if strings.HasPrefix(name, ast.InternalSymbolNamePrefix) {
				// A well-known symbol's key is internal and per program; name it as the source spells it.
				name = lowering.checker.SymbolToString(property)
			}
			if each(&optionalWidening{
				property:    name,
				source:      from,
				target:      to,
				unstored:    owner,
				constrained: constrained,
			}) {
				return true
			}
			continue
		}
		if lowering.optionalWidenedEach(
			lowering.checker.GetTypeOfSymbol(declared),
			lowering.checker.GetTypeOfSymbol(property),
			nil,
			visited,
			constrained,
			each,
		) {
			return true
		}
	}
	sources := lowering.checker.GetSignaturesOfType(from, checker.SignatureKindCall)
	targets := lowering.checker.GetSignaturesOfType(to, checker.SignatureKindCall)
	if len(sources) == 1 &&
		len(targets) == 1 &&
		len(sources[0].TypeParameters()) == 0 &&
		len(targets[0].TypeParameters()) == 0 {
		if lowering.optionalWidenedEach(
			lowering.checker.GetReturnTypeOfSignature(sources[0]),
			lowering.checker.GetReturnTypeOfSignature(targets[0]),
			nil,
			visited,
			constrained,
			each,
		) {
			return true
		}
		takes, gives := sources[0].Parameters(), targets[0].Parameters()
		for index := 0; index < len(takes) && index < len(gives); index++ {
			// A parameter is handed the other side's value, so no record view through it adds a
			// contract (parameterStorage), as recordStorageView holds it.
			stopped := false
			lowering.parameterStorage(func() bool {
				stopped = lowering.optionalWidenedEach(
					lowering.checker.GetTypeOfSymbol(gives[index]),
					lowering.checker.GetTypeOfSymbol(takes[index]),
					nil,
					visited,
					constrained,
					each,
				)
				return true
			})
			if stopped {
				return true
			}
		}
	}
	return false
}

// recordAddedNameChecked is whether an optional property of target, absent from source, hides nothing
// because both are records whose named reads are checked: in .ts, source and target each have one string
// index signature, both stored as a union and kept alike, and addedContractRead holds for the property, so
// the view's named read of it is checked by its declared type at run time. Whatever the record holds under
// that name, a value of another type stops at the read, naming it; nothing hidden is trusted. A typeof of
// the read asks nothing of the declared type and answers the slot's own tag, as Node does (Language's
// J-kranvnc), so "checked" holds for every read that uses the value, never for typeof. That's
// droppedContractChecked's premise, the one the storage view's drop and add rest on (Runtime's ruling on
// #6c4swvt, piece 2): tsc's OptionsBase seen as CompilerOptions (commandLineParser.ts:2129, a field
// deep) and a MapLike seen as WatchOptions (3100).
func (lowering *lowering) recordAddedNameChecked(source, target *checker.Type, property *ast.Symbol) bool {
	if !lowering.droppedContractsRead {
		return false
	}
	held, seen := lowering.recordStringIndexValue(source), lowering.recordStringIndexValue(target)
	if held == nil || seen == nil {
		return false
	}
	return lowering.addedContractRead(property, lowering.checker.GetNonMissingTypeOfSymbol(property), held, seen)
}

// recordStringIndexValue is the value type of `subjectType`'s one index signature when it's keyed by string, or nil.
func (lowering *lowering) recordStringIndexValue(subjectType *checker.Type) *checker.Type {
	infos := lowering.checker.GetIndexInfosOfType(subjectType)
	if len(infos) != 1 || infos[0].KeyType().Flags() != checker.TypeFlagsString {
		return nil
	}
	return infos[0].ValueType()
}

func (lowering *lowering) optionalValue(node *ast.Node, target *checker.Type) *optionalWidening {
	unwrapped := ast.SkipParentheses(node)
	switch unwrapped.Kind {
	case ast.KindObjectLiteralExpression, ast.KindArrayLiteralExpression:
		// The literal's fields, spreads and elements are checked separately at their own sites.
		return nil
	case ast.KindBinaryExpression:
		if unwrapped.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
			// Assignment publishes its value through every target handle, so it is no longer fresh.
			return lowering.optionalAssignmentValue(unwrapped, target)
		}
	case ast.KindConditionalExpression:
		conditional := unwrapped.AsConditionalExpression()
		for _, branch := range []*ast.Node{conditional.WhenTrue, conditional.WhenFalse} {
			if found := lowering.optionalValue(branch, target); found != nil {
				return found
			}
		}
		return nil
	case ast.KindArrowFunction:
		// An arrow's expression body is the value it returns, judged as the return's value, so a fresh
		// literal there is a fresh literal. Its parameters are judged as any function's are.
		body := unwrapped.Body()
		sources, targets := lowering.checker.GetSignaturesOfType(
			lowering.checker.GetTypeAtLocation(unwrapped),
			checker.SignatureKindCall,
		), lowering.checker.GetSignaturesOfType(target, checker.SignatureKindCall)
		if body == nil ||
			body.Kind == ast.KindBlock ||
			len(sources) != 1 ||
			len(targets) != 1 ||
			len(sources[0].TypeParameters()) != 0 ||
			len(targets[0].TypeParameters()) != 0 {
			break
		}
		if found := lowering.optionalValue(body, lowering.checker.GetReturnTypeOfSignature(targets[0])); found != nil {
			return found
		}
		takes, gives := sources[0].Parameters(), targets[0].Parameters()
		for index := 0; index < len(takes) && index < len(gives); index++ {
			if found := lowering.optionalWidened(
				lowering.checker.GetTypeOfSymbol(gives[index]),
				lowering.checker.GetTypeOfSymbol(takes[index]),
				nil,
				map[[2]*checker.Type]bool{},
			); found != nil {
				return found
			}
		}
		return nil
	}
	return lowering.optionalWidened(
		lowering.checker.GetTypeAtLocation(unwrapped),
		target,
		nil,
		map[[2]*checker.Type]bool{},
	)
}

// optionalAtSite uses the same relation sites as the other view rules, before lowering.
// A leading spread is not proof of absence: it copies fields hidden by the source's type too.
// It gives the relation it judged as a relationSite where that's one value entering one slot, and nil
// where optionalValue looked inside a value (a conditional's arms, an arrow's body, an assignment
// used as a value). A cast can cross on a checked view of its own type because the view checks
// hidden optional fields at the read, as at other relation sites (Adamic.md#shapes.optional-widening-end-state,
// #zkp356b).
func (lowering *lowering) optionalAtSite(node *ast.Node) (*optionalWidening, *relationSite) {
	if lowering.nodeFsFileReadOnlyArgument(node) {
		return nil, nil
	}
	// Only argument positions of a directly imported node:* call can use the host exemption.
	argumentSite := node
	for argumentSite.Parent != nil && argumentSite.Parent.Kind == ast.KindParenthesizedExpression {
		argumentSite = argumentSite.Parent
	}
	if parent := argumentSite.Parent; parent != nil &&
		parent.Kind == ast.KindCallExpression &&
		lowering.optionalNodeHostCall(parent) {
		for index, argument := range parent.AsCallExpression().Arguments.Nodes {
			if ast.SkipParentheses(argument) == node && lowering.nodeHostConsumesArgument(parent, index) {
				return nil, nil
			}
		}
	}
	var found *optionalWidening
	var site *relationSite
	switch node.Kind {
	case ast.KindAsExpression:
		// The cast relates its operand to its own type, and its own type then goes into its slot as a
		// named value's does: f(wide as Node) into a Positioned hides name as const node = wide as Node;
		// f(node) does (#8v8112n). x as const is its operand's own literal type, and its operand is judged
		// as itself.
		as := node.AsAsExpression()
		castType := lowering.checker.GetTypeAtLocation(node)
		found = lowering.optionalValue(as.Expression, castType)
		if found != nil {
			if optionalValueItself(as.Expression) {
				site = &relationSite{value: node, operand: as.Expression, target: castType}
			}
		} else if !(as.Type.Kind == ast.KindTypeReference &&
			ast.IsIdentifier(as.Type.AsTypeReferenceNode().TypeName) &&
			as.Type.AsTypeReferenceNode().TypeName.Text() == "const") {
			var slot *checker.Type
			found, slot = lowering.optionalInSlot(node)
			site = &relationSite{value: node, target: slot}
		}
	case ast.KindShorthandPropertyAssignment:
		target := lowering.slotType(node.Parent)
		if target != nil {
			slot := lowering.checker.GetTypeOfPropertyOfType(target, node.Name().Text())
			found = lowering.optionalValue(node.Name(), slot)
			site = &relationSite{value: node.Name(), target: slot}
		}
	case ast.KindSpreadAssignment:
		target := lowering.slotType(node.Parent)
		if target == nil {
			return nil, nil
		}
		skip := map[string]bool{}
		after := false
		for _, property := range node.Parent.AsObjectLiteralExpression().Properties.Nodes {
			if property == node {
				after = true
			} else if after && property.Name() != nil {
				skip[property.Name().Text()] = true
			}
		}
		expression := ast.SkipParentheses(node.AsSpreadAssignment().Expression)
		if expression.Kind != ast.KindObjectLiteralExpression {
			found = lowering.optionalWidened(
				lowering.checker.GetTypeAtLocation(expression),
				target,
				skip,
				map[[2]*checker.Type]bool{},
			)
			site = &relationSite{value: expression, target: target, skip: skip}
		}
	default:
		if node.Kind == ast.KindParenthesizedExpression || !lowering.isExpression(node) {
			return nil, nil
		}
		var slot *checker.Type
		found, slot = lowering.optionalInSlot(node)
		if optionalValueItself(node) {
			site = &relationSite{value: node, target: slot}
		}
	}
	if found == nil || site == nil || site.target == nil {
		return found, nil
	}
	return found, site
}

// optionalInSlot judges a value against the slot it goes into: the one written for it, or the one tsc
// implied (impliedTarget), and gives that slot's type. A generic function is instantiated to its slot
// rather than seen through it.
func (lowering *lowering) optionalInSlot(node *ast.Node) (*optionalWidening, *checker.Type) {
	if lowering.genericFunction(node) {
		return nil, nil
	}
	var target *checker.Type
	if viewSite(node) {
		target = lowering.slotType(node)
	}
	if target == nil {
		target = lowering.impliedTarget(node)
	}
	if target == nil {
		return nil, nil
	}
	return lowering.optionalValue(node, target), target
}

// refuseOptionalWidening is Adamic.md#shapes.optional-widening's hiding rule, and in .ts it's
// Adamic.md#shapes.optional-widening-end-state's road past it (#0b9xqhh): a relation the checker accepts whose only
// failure here is an optional field of the target absent from a structural source isn't refused. recordRelationView
// records it, and the value crosses as an untagged checked view of the slot's type, registered as a structural cast's
// view is (relationViewValue), so every read of a field through that type is checked: absent, or holding the
// field's type, else a panic. That rests on #80cs7rz's premise: a value admitted by a view stays checked
// under every type it's later seen as, and any road where the flow loses the view's origin is checked or
// NotYet program-wide, never read raw (checkViewWidenedReads). A relation no lowering took a view for is
// refused here once lowering is done, in these words (checkRelationViewsTaken). A .a file always refuses.
func (lowering *lowering) refuseOptionalWidening(node *ast.Node) error {
	// A .ts view of a record may add a name whose read is checked (recordAddedNameChecked). It holds for
	// recordRelationView's walk too, which runs inside this scope, so both walks see the same fields.
	previous := lowering.droppedContractsRead
	lowering.droppedContractsRead = strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".ts")
	defer func() { lowering.droppedContractsRead = previous }()
	found, site := lowering.optionalAtSite(node)
	if found == nil {
		return nil
	}
	if lowering.recordRelationView(node, found, site) {
		return nil
	}
	return lowering.optionalWideningRefusal(node, found)
}

// optionalWideningRefusal is the hiding rule's refusal of found at node.
func (lowering *lowering) optionalWideningRefusal(node *ast.Node, found *optionalWidening) error {
	if found.handle != nil {
		return found.handle
	}
	if found.unstored != "" {
		// Diagnostics' words on #sn788gx, one template for every runtime shape the census adds.
		return lowering.notYet(node, "a view naming "+
			found.property+
			", which lib declares on "+
			found.unstored+
			" but the runtime's "+
			found.unstored+
			" doesn't hold (leave "+
			found.property+
			" out of the view's type)")
	}
	return &Refused{Where: lowering.program.Where(node),
		What: "optional property " +
			found.property +
			" in " +
			lowering.checker.TypeToString(found.target) +
			" absent from structural source " +
			lowering.checker.TypeToString(found.source) +
			", which can hide fields",
		Fix: "declare " +
			found.property +
			" on the source type, or build a fresh object with known fields (adamic/no-optional-widening)"}
}

// Resolve the import binding rather than trusting the callee's spelling.
func (lowering *lowering) optionalNodeHostCall(call *ast.Node) bool {
	callee := ast.SkipParentheses(call.AsCallExpression().Expression)
	if callee.Kind == ast.KindPropertyAccessExpression {
		callee = ast.SkipParentheses(callee.AsPropertyAccessExpression().Expression)
	}
	symbol := lowering.checker.GetSymbolAtLocation(callee)
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		for ancestor := declaration; ancestor != nil; ancestor = ancestor.Parent {
			if ancestor.Kind == ast.KindImportDeclaration {
				specifier := ancestor.ModuleSpecifier()
				return specifier != nil && strings.HasPrefix(specifier.Text(), "node:")
			}
		}
	}
	return false
}
