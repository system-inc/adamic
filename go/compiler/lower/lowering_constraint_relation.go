package lower

import (
	"slices"
	"strings"
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// Binding a type argument, inferred or written, to a constrained type parameter is a relation site
// (#xywvn06, Adamic's ruling): a generic body is proven once for every type argument its constraint
// allows (Adamic.md, the generic body), so a type argument that doesn't satisfy the constraint
// under Adamic's relation can't be bound. read<T extends Options>(options: T) called with a
// { readonly other: string } that holds overrideImportMode: "lie" reads the string as Options' number,
// which the hiding rule refuses at a direct call through a parameter typed Options. Each binding
// typeArgumentBindings finds is judged by one rule set (judgeBinding), the registry's relation rules for
// a value seen as a type: invariance (widened), the hiding rule and nominal ancestry, whichever road
// bound it, so an inferred binding and its written twin judge the same thing:
//   - Inferred from an argument whose parameter is the type parameter itself, or it joined with undefined
//     or null (read<T extends Options>(options: T)): the argument is the bound value, judged against the
//     constraint, every other type parameter as the call binds it, as that value, so a fresh literal stays
//     fresh and a refusal names the part of the argument it's about. An argument tsc wouldn't take into
//     the constraint holds the type parameter where it's taken in, not given out, and isn't judged there.
//   - Inferred from an argument where the type parameter is nested in its parameter's type (to: T[],
//     make: () => T), or from no argument (the result's slot): the binding is judged against the
//     constraint once, as itself, at the site (#c4vhbep). The argument isn't judged against its parameter
//     with the constraint put in for the type parameter, a slot no call makes: combine<T extends {}>'s
//     append(xs, ys) puts a T[] where append's T[] is combine's T[], and the substitution saw it as {}[],
//     a wall where nothing is widened. The argument against its parameter at the resolved binding is the
//     argument site's, which refuseWidening judges as it does any slot's (add(dogs, new Animal()), T
//     inferred as Animal, is Dog[] seen as Animal[] there). Inside the body a T is rigid, so a mutable
//     slot holding T seen as one holding its constraint or wider is refused at its own site, by the
//     invariance walk (Adamic.md#classes.generic-body-proof and Adamic.md#classes.mutable-location-invariance,
//     go/tests/oracle/testdata/generic_body_rigid, mutants in generic-body-rigid.mutants.md), not by judging the
//     binding.
//   - Written (read<X>(x), new Box<X>(), extends Box<X>) or defaulted: the type argument is judged against
//     the constraint, at the type argument written, or at the site.
//   - A binding that can't be read is not yet, failing closed.
// A binding makes no slot and no view, so the registry's representation stops don't run at one, but for
// storage: the body's own sites judge a T by its constraint, so a type argument stored otherwise than its
// constraint, a fixed object bound to a record constraint, stops at the binding (boundRecordStorage,
// #mez92e7). How a type argument stores its fields and elements is judged where its instance is lowered, with both
// types concrete (typeArgumentsHeldOtherwise). Declared keys at a binding are the declared-key rule's, which judges every binding
// typeArgumentBindings finds in .a first (1975); .ts keeps the checked read.
//
// The library exemption: a type parameter the library or the prelude declares isn't judged here. Its
// generic's body is the runtime's own, not a generic body Adamic proves once under the constraint, so the
// ruling's reason doesn't reach it, and lib's type-guard overloads (filter<S extends T>, find, every) bind
// S to a narrower type than the element on every guarded call. Its arguments keep every rule at their own
// sites, and the declared-key rule still judges its bindings in .a. Backed by data (#xywvn06): the
// admission delta with library bindings judged too, and lib_filter_hidden, a filter whose S hides a field
// of its element type, agreeing with Node natively.

// regularTypeOfObjectLiteral is a fresh object literal's type without its freshness, which tsc's
// relation would otherwise judge for excess properties: an argument { mode: 1, extra: "x" } bound to
// T extends Options binds T to its own type, extra and all, and Options never sees extra. It's the
// checker's own, pulled from its package as lowering_generic_function_value.go pulls instantiateSignatureInContextOf.
//
// Unsafe: the checker go.mod pins declares getRegularTypeOfObjectLiteral(t *Type) *Type, the signature this repeats,
// and builds the regular type through its own cache, as it does for its own calls.
//
//go:linkname regularTypeOfObjectLiteral github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getRegularTypeOfObjectLiteral
func regularTypeOfObjectLiteral(receiver *checker.Checker, proven *checker.Type) *checker.Type

// constraintRelationRefusal judges each type argument node binds to a constrained type parameter.
func (lowering *lowering) constraintRelationRefusal(node *ast.Node) error {
	return lowering.typeArgumentBindings(node, lowering.constraintRelation)
}

func init() {
	refusalRules.register(3360, "constraintRelationRefusal", (*lowering).constraintRelationRefusal)
}

// constraintRelation judges one binding, as constraintRelationRefusal says.
func (lowering *lowering) constraintRelation(binding typeArgumentBinding) error {
	if lowering.libraryTypeParameter(binding.parameter) {
		return nil
	}
	if binding.argument == nil {
		return lowering.notYet(binding.site, "a generic instantiation whose type argument for "+
			lowering.checker.TypeToString(binding.parameter)+
			", constrained to "+
			lowering.checker.TypeToString(binding.constraint)+
			", can't be read")
	}
	if binding.argument == binding.constraint {
		return nil
	}
	// The relation rules first, so a binding they refuse keeps their words, then storage.
	if binding.written != nil {
		if judgeBindingError := lowering.judgeBinding(
			binding.written,
			nil,
			binding.argument,
			binding.constraint,
		); judgeBindingError != nil {
			return judgeBindingError
		}
		return lowering.boundRecordStorage(binding)
	}
	judged, bindingError := lowering.boundArgumentsRefusal(binding)
	if bindingError == nil && !judged {
		bindingError = lowering.judgeBinding(binding.site, nil, binding.argument, binding.constraint)
	}
	if bindingError != nil {
		return bindingError
	}
	return lowering.boundRecordStorage(binding)
}

// boundRecordStorage stops a binding whose type argument is stored otherwise than its constraint: a fixed
// object bound to T extends Record<string, number> (#mez92e7, Language's f07). A T the body hands to a
// record slot passes recordStorageView there, which judges T by its constraint, and a write through that
// record ran adamic_record_define on the fixed object (an ASan segmentation fault in map.c, where Node prints 1 3).
// It's recordStorageView's own rule, "fixed objects and records have different storage", judged where the type
// argument is bound, whichever road bound it: written, inferred or defaulted. A fresh literal argument is
// judged too, failing closed, since nothing here proves it's made as a record.
func (lowering *lowering) boundRecordStorage(binding typeArgumentBinding) error {
	// As recordStorageView judges a .ts view: a record there may drop a named contract its reads hold,
	// since each such read is checked (droppedContractRead), so Options bound to T extends Dict is one
	// storage in .ts as `const wide: Dict = options` is (record_declared_keys_stops' n05 to g05).
	lowering.droppedContractsRead = strings.HasSuffix(
		lowering.program.FileName(ast.GetSourceFileOfNode(binding.site)),
		".ts",
	)
	defer func() { lowering.droppedContractsRead = false }()
	walk := newRecordStorageWalk()
	if lowering.sameRecordStorage(binding.argument, binding.constraint, walk) {
		return nil
	}
	where := binding.site
	if binding.written != nil {
		where = binding.written
	}
	if walk.bounded {
		return lowering.recordStorageBounded(where, binding.argument, binding.constraint)
	}
	return lowering.notYet(where, "a "+
		lowering.checker.TypeToString(binding.argument)+
		" bound to "+
		lowering.checker.TypeToString(binding.parameter)+
		", whose constraint "+
		lowering.checker.TypeToString(binding.constraint)+
		" is stored otherwise (fixed objects and records have different storage; copy explicitly)")
}

// boundArgumentsRefusal judges each argument a call's or a new's binding can be inferred from whose
// parameter is the binding's type parameter itself, or it joined with undefined or null, as that value
// against the constraint. judged is whether those arguments are all the binding is inferred from, so it
// needn't be judged as itself: an argument where the type parameter is nested leaves the binding to be
// judged against the constraint as itself, once (constraintRelation).
func (lowering *lowering) boundArgumentsRefusal(
	binding typeArgumentBinding,
) (judged bool, boundArgumentsRefusalError error) {
	if binding.generic == nil ||
		binding.site.Kind != ast.KindCallExpression && binding.site.Kind != ast.KindNewExpression {
		return false, nil
	}
	typeParameters := binding.generic.TypeParameters()
	bound := make([]*checker.Type, len(typeParameters))
	for index, typeParameter := range typeParameters {
		bound[index] = instantiateType(lowering.checker, typeParameter, binding.mapper)
		if typeParameter == binding.parameter {
			bound[index] = binding.constraint
		}
	}
	asConstraint := newTypeMapper(typeParameters, bound)
	parameters := binding.generic.Parameters()
	nested := false
	for index, argument := range binding.site.Arguments() {
		at := index
		rest := binding.generic.HasRestParameter() && at >= len(parameters)-1
		if rest {
			at = len(parameters) - 1
		}
		if at >= len(parameters) {
			continue
		}
		declared := lowering.checker.GetTypeOfSymbol(parameters[at])
		given, slot := instantiateType(
			lowering.checker,
			declared,
			binding.mapper,
		), instantiateType(lowering.checker, declared, asConstraint)
		if given == slot {
			continue
		}
		if argument.Kind == ast.KindSpreadElement {
			return true, lowering.notYet(argument, "a spread argument "+
				lowering.checker.TypeToString(binding.parameter)+
				"'s type argument can be inferred from, judged against its constraint "+
				lowering.checker.TypeToString(binding.constraint))
		}
		// place is the argument's own parameter type as declared: a rest parameter's element.
		place := declared
		if rest {
			if !lowering.isArrayType(slot) {
				return true, lowering.notYet(argument, "an argument to a rest parameter that isn't an array, which "+
					lowering.checker.TypeToString(binding.parameter)+
					"'s type argument can be inferred from, judged against its constraint "+
					lowering.checker.TypeToString(binding.constraint))
			}
			slot, place = lowering.elementTypeOfArray(slot), lowering.elementTypeOfArray(declared)
		}
		// Only a slot tsc's relation takes the argument into is one the relation rules can judge it in,
		// as they judge only what tsc accepted. One it doesn't is a place the type parameter is taken in,
		// not given out, a parameter of a callback (value: TIn) => value is TOut, and the binding is judged
		// by its other arguments, or as its type argument when it has none.
		if !lowering.checker.IsTypeAssignableTo(
			regularTypeOfObjectLiteral(lowering.checker, lowering.checker.GetTypeAtLocation(argument)),
			slot,
		) {
			continue
		}
		if !boundItself(place, binding.parameter) {
			nested = true
			continue
		}
		judged = true
		if judgeBindingError := lowering.judgeBinding(
			argument,
			argument,
			lowering.checker.GetTypeAtLocation(argument),
			slot,
		); judgeBindingError != nil {
			return true, judgeBindingError
		}
	}
	return judged && !nested, nil
}

// boundItself is whether a parameter's declared type is the type parameter itself, or it joined with
// undefined or null, so the argument is the value the type parameter is bound to.
func boundItself(declared, parameter *checker.Type) bool {
	if declared == parameter {
		return true
	}
	if declared == nil || declared.Flags()&checker.TypeFlagsUnion == 0 {
		return false
	}
	found := false
	for _, member := range declared.Types() {
		switch {
		case member == parameter:
			found = true
		case member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) == 0:
			return false
		}
	}
	return found
}

// judgeBinding judges a binding as source seen as target, at where, by the registry's relation rules for
// a value seen as a type: a mutable slot that can be written what source can't hold, a readonly field
// made writable among them (widened, adamic/invariant-mutable), an optional property target declares
// that source can hide (optionalWidened, the hiding rule), and nominal ancestry (nominalMismatch,
// adamic/nominal-class), in the registry's order and in each rule's words. value is the expression that
// is the value, an argument a binding is inferred from or a part of one, or nil for a type argument no
// expression is. A value is judged as itself: a literal made right there is made as its slot, so its
// parts are judged against the slot's parts where they're written, as the registry judges a literal's
// parts at their own sites; a conditional is either branch; a fresh copy's own slots stay covariant
// (freshOrWidened); and a function's expression body is what it returns (optionalValue).
func (lowering *lowering) judgeBinding(where, value *ast.Node, source, target *checker.Type) error {
	if target.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return nil // Nothing is read through an any or an unknown that a value can hide or be written.
	}
	unwrapped := value
	if value != nil {
		unwrapped = ast.SkipParentheses(value)
		switch unwrapped.Kind {
		case ast.KindObjectLiteralExpression:
			return lowering.judgeBoundObject(unwrapped, target)
		case ast.KindArrayLiteralExpression:
			return lowering.judgeBoundArray(unwrapped, target)
		case ast.KindConditionalExpression:
			conditional := unwrapped.AsConditionalExpression()
			for _, branch := range []*ast.Node{conditional.WhenTrue, conditional.WhenFalse} {
				if judgeBindingError := lowering.judgeBinding(
					branch,
					branch,
					lowering.checker.GetTypeAtLocation(branch),
					target,
				); judgeBindingError != nil {
					return judgeBindingError
				}
			}
			return nil
		}
	}
	var found *widening
	if unwrapped != nil {
		found = lowering.freshOrWidened(unwrapped, source, target)
	} else {
		found = lowering.widened(source, target, map[[2]*checker.Type]bool{})
	}
	if found != nil {
		return lowering.wideningRefusal(where, source, target, found)
	}
	var hidden *optionalWidening
	if unwrapped != nil {
		hidden = lowering.optionalValue(unwrapped, target)
	} else {
		hidden = lowering.optionalWidened(source, target, nil, map[[2]*checker.Type]bool{})
	}
	if hidden != nil {
		return lowering.optionalWideningRefusal(where, hidden)
	}
	if mismatch := lowering.nominalMismatch(source, target, map[[2]*checker.Type]bool{}); mismatch != nil {
		return lowering.nominalViewRefusal(where, mismatch)
	}
	return nil
}

// judgeBoundObject judges an object literal a binding is inferred from against target, as made as each
// member of target it can be: each property's value against the property it's written into, a spread's
// value against target past the names written after it, and a method's type against its property's.
// A property target doesn't declare is never seen through it. A computed name fails closed, and so does a
// literal no member of target takes, which is judged whole as its type.
func (lowering *lowering) judgeBoundObject(literal *ast.Node, target *checker.Type) error {
	own := lowering.checker.GetTypeAtLocation(literal)
	if found := lowering.freshOrWidened(literal, own, target); found != nil {
		return lowering.wideningRefusal(literal, own, target, found)
	}
	taken := false
	for _, member := range lowering.definedMembers(lowering.checker.GetNonNullableType(target)) {
		if !lowering.checker.IsTypeAssignableTo(regularTypeOfObjectLiteral(lowering.checker, own), member) {
			continue
		}
		taken = true
		properties := literal.AsObjectLiteralExpression().Properties.Nodes
		for index, property := range properties {
			if property.Kind == ast.KindSpreadAssignment {
				spread := property.AsSpreadAssignment().Expression
				if ast.SkipParentheses(spread).Kind == ast.KindObjectLiteralExpression {
					if judgeBindingError := lowering.judgeBinding(
						spread,
						spread,
						lowering.checker.GetTypeAtLocation(spread),
						member,
					); judgeBindingError != nil {
						return judgeBindingError
					}
					continue
				}
				skip := map[string]bool{}
				for _, after := range properties[index+1:] {
					if after.Name() != nil && after.Name().Kind != ast.KindComputedPropertyName {
						skip[after.Name().Text()] = true
					}
				}
				from := lowering.checker.GetTypeAtLocation(spread)
				if found := lowering.widenedProperties(
					from,
					member,
					skip,
					nil,
					true,
					map[[2]*checker.Type]bool{},
				); found != nil {
					return lowering.wideningRefusal(property, from, member, found)
				}
				if hidden := lowering.optionalWidened(from, member, skip, map[[2]*checker.Type]bool{}); hidden != nil {
					return lowering.optionalWideningRefusal(property, hidden)
				}
				continue
			}
			name := property.Name()
			if name == nil || name.Kind == ast.KindComputedPropertyName {
				return lowering.notYet(
					property,
					"a computed name in an object literal a type argument is inferred from, judged "+
						"against its constraint "+
						lowering.checker.TypeToString(target),
				)
			}
			slot, declared := lowering.carriedProperty(member, name)
			if !declared || slot == nil {
				continue
			}
			var judgeBindingError error
			switch property.Kind {
			case ast.KindPropertyAssignment:
				initializer := property.AsPropertyAssignment().Initializer
				judgeBindingError = lowering.judgeBinding(
					initializer,
					initializer,
					lowering.checker.GetTypeAtLocation(initializer),
					slot,
				)
			case ast.KindShorthandPropertyAssignment:
				judgeBindingError = lowering.judgeBinding(name, name, lowering.checker.GetTypeAtLocation(name), slot)
			default:
				// A method or an accessor: its own type, declared where it's written, seen as the slot's.
				judgeBindingError = lowering.judgeBinding(
					property,
					nil,
					lowering.checker.GetTypeOfSymbol(lowering.checker.GetSymbolOfDeclaration(property)),
					slot,
				)
			}
			if judgeBindingError != nil {
				return judgeBindingError
			}
		}
	}
	if !taken {
		return lowering.judgeBinding(literal, nil, own, target)
	}
	return nil
}

// judgeBoundArray judges an array literal a binding is inferred from against target: each element
// against the element type, or a tuple's against its place, and a spread's value against the array.
// A target that declares nothing to read through (declaresNothing), append<T extends {}>'s value: T
// handed tsc's builder.ts's [fileId, ...] (#x856a4v), has no element type, and needs none: it can't
// hide a field or widen a slot through an element, so the literal is judged whole as its type, as
// judgeBoundObject judges a literal no member takes. Into anything else, or a tuple past a spread, it
// fails closed.
func (lowering *lowering) judgeBoundArray(literal *ast.Node, target *checker.Type) error {
	array := lowering.checker.GetNonNullableType(target)
	if lowering.declaresNothing(array) {
		return lowering.judgeBinding(literal, nil, lowering.checker.GetTypeAtLocation(literal), target)
	}
	elements := literal.AsArrayLiteralExpression().Elements.Nodes
	for index, element := range elements {
		if element.Kind == ast.KindOmittedExpression {
			continue
		}
		var slot *checker.Type
		switch {
		case element.Kind == ast.KindSpreadElement:
			spread := element.AsSpreadElement().Expression
			if judgeBindingError := lowering.judgeBinding(
				element,
				nil,
				lowering.checker.GetTypeAtLocation(spread),
				array,
			); judgeBindingError != nil {
				return judgeBindingError
			}
			continue
		case checker.IsTupleType(array):
			arguments := lowering.checker.GetTypeArguments(array)
			if index < len(arguments) && !slices.ContainsFunc(
				elements[:index],
				func(before *ast.Node) bool { return before.Kind == ast.KindSpreadElement },
			) {
				slot = arguments[index]
			}
		case lowering.isArrayType(array):
			slot = lowering.elementTypeOfArray(array)
		}
		if slot == nil {
			return lowering.notYet(
				element,
				"an element of an array literal a type argument is inferred from, whose type in its constraint "+
					lowering.checker.TypeToString(target)+
					" can't be read",
			)
		}
		if judgeBindingError := lowering.judgeBinding(
			element,
			element,
			lowering.checker.GetTypeAtLocation(element),
			slot,
		); judgeBindingError != nil {
			return judgeBindingError
		}
	}
	return nil
}

// declaresNothing is whether a type declares nothing a value can be read or written through: unknown,
// object, or an object type with no properties, no index signatures and no call or construct signatures,
// {} among them. An array or a tuple declares its length and its elements, so it's never one.
func (lowering *lowering) declaresNothing(proven *checker.Type) bool {
	if proven.Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive) != 0 {
		return true
	}
	return proven.Flags()&checker.TypeFlagsObject != 0 &&
		len(lowering.checker.GetPropertiesOfType(proven)) == 0 &&
		len(lowering.checker.GetIndexInfosOfType(proven)) == 0 &&
		len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)) == 0 &&
		len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) == 0
}

// libraryTypeParameter is whether a type parameter is declared in the bundled library or the prelude,
// whose bindings the relation rule leaves alone (the library exemption, above).
func (lowering *lowering) libraryTypeParameter(parameter *checker.Type) bool {
	symbol := parameter.Symbol()
	if symbol == nil || len(symbol.Declarations()) == 0 {
		return false
	}
	file := ast.GetSourceFileOfNode(symbol.Declarations()[0])
	return file != nil && (load.IsLibrary(file) || load.IsPrelude(file))
}
