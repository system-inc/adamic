package lower

import (
	"errors"
	"strconv"
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

func (lowering *lowering) isArrayPredicateCall(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind != ast.KindCallExpression {
		return false
	}
	call := unwrapped.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	return call.QuestionDotToken == nil &&
		len(call.Arguments.Nodes) == 1 &&
		callee.Kind == ast.KindPropertyAccessExpression &&
		callee.AsPropertyAccessExpression().QuestionDotToken == nil &&
		callee.Name().Text() == "isArray" &&
		lowering.isLibraryGlobal(callee.AsPropertyAccessExpression().Expression, "Array") &&
		lowering.arrayPredicateMember(callee)
}

// The prelude's readonly unknown[] overload merges into the library's isArray, so the builtin is
// the member whose every declaration is the library's or the prelude's, never the program's.
func (lowering *lowering) arrayPredicateMember(callee *ast.Node) bool {
	symbol := lowering.memberSymbol(callee)
	if symbol == nil {
		return false
	}
	roots := lowering.checker.GetRootSymbols(symbol)
	if len(roots) == 0 {
		return false
	}
	for _, root := range roots {
		if len(root.Declarations()) == 0 {
			return false
		}
		for _, declaration := range root.Declarations() {
			if file := ast.GetSourceFileOfNode(declaration); !load.IsLibrary(file) && !load.IsPrelude(file) {
				return false
			}
		}
	}
	return true
}

func (lowering *lowering) arrayIsArray(node *ast.Node) (ir.Expression, bool, error) {
	if !lowering.isArrayPredicateCall(node) {
		return nil, false, nil
	}
	argument := node.AsCallExpression().Arguments.Nodes[0]
	if !lowering.admitArrayPredicate(argument, lowering.checker.GetTypeAtLocation(argument)) &&
		!lowering.exactObject(argument, 0) {
		return nil, true, lowering.notYet(argument, "Array.isArray on a tuple or an erased object/any/unknown view")
	}
	value, expressionError := lowering.expression(argument)
	if expressionError != nil {
		return nil, true, expressionError
	}
	return ir.ArrayIsArray{Value: fit(value, ir.Union)}, true, nil
}

// isArray's predicate, the prelude's readonly unknown[] overload in place of the bundled any[]
// one, describes the runtime test, not an element contract. Only array members already promised
// by the declared input survive.
func (lowering *lowering) arrayPredicateMembers(proven *checker.Type, array bool) *checker.Type {
	members := []*checker.Type{}
	var collect func(*checker.Type)
	collect = func(member *checker.Type) {
		concrete := lowering.concrete(member)
		if concrete.Flags()&checker.TypeFlagsUnion != 0 {
			for _, part := range concrete.Types() {
				collect(part)
			}
			return
		}
		if concrete.Flags()&checker.TypeFlagsUnknown != 0 {
			if array {
				members = append(members, predicateReadonlyArray(lowering.checker, concrete, true))
			} else {
				members = append(members, concrete)
			}
			return
		}
		if concrete.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsTypeParameter) != 0 {
			return
		}
		_, _, nodeArray := lowering.nodeArrayLayoutOf(concrete)
		if (lowering.isArrayType(concrete) || nodeArray) == array {
			members = append(members, concrete)
		}
	}
	collect(proven)
	return lowering.checker.GetUnionType(members)
}

// Tuples currently have an object representation. Erased object views can hide
// one too, so the native array brand cannot decide their JavaScript arrayness.
// A plain object arm is in the domain only where a property rules an array out
// there (arrayExcludedArm), or its index does (arrayExcludedIndexArm).
func (lowering *lowering) arrayPredicateDomain(proven *checker.Type) bool {
	return lowering.arrayPredicateArms(proven, nil)
}

// admitArrayPredicate is arrayPredicateDomain for a test lowering builds at node, the array brand's: each
// arm it admits by arrayExcludedArm or arrayExcludedIndexArm is recorded with node, for checkArrayArmViews to hold
// once lowering is done.
func (lowering *lowering) admitArrayPredicate(node *ast.Node, proven *checker.Type) bool {
	var arms []*checker.Type
	if !lowering.arrayPredicateArms(proven, &arms) {
		return false
	}
	if len(arms) > 0 {
		lowering.arrayArmSites = append(lowering.arrayArmSites, arrayArmSite{node: node, arms: arms})
	}
	return true
}

// arrayPredicateArms is arrayPredicateDomain, adding to arms, when it isn't nil, each arm arrayExcludedArm or
// arrayExcludedIndexArm admits.
//
// Mutates: arms is the caller's list of admitted arms, which admitArrayPredicate records for checkArrayArmViews.
func (lowering *lowering) arrayPredicateArms(proven *checker.Type, arms *[]*checker.Type) bool {
	concrete := lowering.concrete(proven)
	if concrete.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range concrete.Types() {
			if !lowering.arrayPredicateArms(member, arms) {
				return false
			}
		}
		return true
	}
	if concrete.Flags()&checker.TypeFlagsUnknown != 0 {
		return true
	}
	if concrete.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsTypeParameter|checker.TypeFlagsIntersection) != 0 ||
		checker.IsTupleType(concrete) {
		return false
	}
	if _, _, known := lowering.nodeArrayLayoutOf(concrete); known {
		return true
	}
	if lowering.isArrayType(concrete) {
		return true
	}
	if concrete.Flags()&checker.TypeFlagsObject == 0 ||
		isClassInstance(concrete) ||
		lowering.isLibraryType(concrete, "Uint8Array", "Int32Array", "Float64Array") {
		return true
	}
	if !lowering.arrayExcludedArm(concrete) && !lowering.arrayExcludedIndexArm(concrete) {
		return false
	}
	if arms != nil {
		*arms = append(*arms, concrete)
	}
	return true
}

// arrayExcludedArm is whether proven, a plain object type, rules an array out (Adamic's ruling on #s8gy89r): it
// declares a required property no type stored as an array can have, one that isn't numeric-named, isn't length,
// and isn't in arrayStoredPropertyNames, which holds lib's Array and ReadonlyArray members and every name a type
// of the closed world stored as an array declares or inherits. Every value at the arm has that property and no
// array has it, so none is an array, and a list of array types the program grows can't outgrow the test.
// Asking whether readonly unknown[] is assignable to the arm was ruled out, since it fails open: a tuple, an
// element-typed interface and tsc's TextRange each take an array readonly unknown[] doesn't. A class is no arm
// here, since its instance is in the domain above: `class X extends Array` is NotYet where it's constructed
// (Language's a01 on #mzc2mmn), so no class instance is an array.
//
// "Every value at the arm has the property" holds for the values the program builds. A checked view checks at a
// read, never at its cast, so a view can put a value behind the arm that lacks the property, unread, and a tuple
// held as an object behind it reads as no array to the brand where Node calls it one (Lower's probe on #9z2ksv7:
// `[number, number] | Other` cast as Named, overlapViewCast, printed named natively where Node printed array,
// J-k8ssmqr). checkArrayArmViews holds every arm admitted here against every checked view the program makes, so
// none puts a value stored as an array behind it. The other roads a tuple could take to an arm unread stop today,
// each measured in .ts (J-k8ssmqr) and pinned in TestArrayPredicateArmViewRoadsStop, so a road that opens goes red
// there and the pass and this domain are judged again:
//   - from unknown (`hidden as Named`), any (`JSON.parse(...) as Named`), object (`o as Named`), {} (`e as Named`),
//     and a function's unknown parameter (`value as Named`): castProof's "a cast the runtime can't check";
//   - a union member cast (`(Named | [number, number]) as Named`): unionMemberProof's same refusal, with no tag;
//   - a structural view over an interface holding a tuple: "optional property ... absent from structural source
//     [number, number]" (adamic/no-optional-widening), where the tuple is assigned.
func (lowering *lowering) arrayExcludedArm(proven *checker.Type) bool {
	if lowering.arrayStored(proven, map[*checker.Type]bool{}) {
		return false
	}
	return lowering.requiresPropertyOutside(proven, lowering.arrayStoredPropertyNames())
}

// requiresPropertyOutside is arrayExcludedArm's property rule: whether proven declares or inherits a required property
// that isn't numeric-named, isn't length, and isn't in names. Handed the names array-stored types can have, a value of
// proven, which has that property, is no array.
func (lowering *lowering) requiresPropertyOutside(proven *checker.Type, names map[string]bool) bool {
	for _, property := range lowering.checker.GetPropertiesOfType(proven) {
		if property.Flags()&ast.SymbolFlagsOptional == 0 &&
			property.Name() != "length" &&
			!numericPropertyName(property.Name()) &&
			!names[property.Name()] {
			return true
		}
	}
	return false
}

// arrayExcludedIndexArm is the arm rule's second form, for an index-only record (Adamic.md#enums.array-is-array-axiom's
// amendment, Nov 26, @system_adamic on #gcec0bx): proven, a plain object type, rules an array out by its index instead
// of by a property. The premise, in Adamic's words: at an index-only arm, every value assignable to it without a hatch
// has every property readable as the index's value type. Every array-stored type has callable members (its methods),
// and condition 2 keeps every callable out of that value type. So no array-stored value reaches the arm except through
// a hatch, and condition 4's view check covers the hatch. That makes :260's "a kept arm that no array could be" hold by
// the index instead of by a property. Language's attack on the premise (#gcec0bx) found it stronger: tsc gives an
// implicit index signature only to an object literal's type, never to Array, ReadonlyArray or a tuple, so every
// array-stored type fails a string index (TS2322), even `[]` and `readonly never[]`, and its callable members are a
// second wall. It also found why the index must be a string's: a number-only index arm takes an array tsc-clean (`const
// asArm: NumberOnly = ["a"]`, her i01), since a number index constrains only numeric keys, and a symbol-only or
// template-pattern-only arm is no string index either (her i05 and i02). The arm is
// admitted only when all four hold, and any other keeps the stop and its words:
//  1. proven isn't stored as an array, and has no property, exactly one index signature, and that one a string's: a
//     number, symbol or template-pattern index alone fails, and so does one beside the string's; and no call or
//     construct signature (a class instance never gets here: arrayPredicateArms takes it first);
//  2. the index's value type admits no callable and no any, unknown, object or {} (indexValueAdmitsNoCallable);
//  3. no type stored as an array in the closed world declares a string index of its own (arrayStoredIndex, found by
//     arrayStoredPropertyNames' walk, failing closed as it does): one whose index its methods fit would be assignable
//     to the arm with no hatch;
//  4. arrayPredicateArms records the arm in arms exactly as it does one arrayExcludedArm admits, so checkArrayArmViews
//     holds it against every checked view the program makes.
//
// Lowering reads an instantiation's types (concrete), so in a generic function the index's value is what the
// instantiation made it; a type parameter is met here only where no instantiation fixes it, and is read at its
// constraint.
func (lowering *lowering) arrayExcludedIndexArm(proven *checker.Type) bool {
	if lowering.arrayStored(proven, map[*checker.Type]bool{}) ||
		len(lowering.checker.GetPropertiesOfType(proven)) != 0 {
		return false
	}
	infos := lowering.checker.GetIndexInfosOfType(proven)
	if len(infos) != 1 ||
		infos[0].KeyType().Flags() != checker.TypeFlagsString ||
		len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)) != 0 ||
		len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) != 0 {
		return false
	}
	if !lowering.indexValueAdmitsNoCallable(infos[0].ValueType(), map[*checker.Type]bool{}) {
		return false
	}
	lowering.arrayStoredPropertyNames()
	return !lowering.arrayStoredIndex
}

// indexValueAdmitsNoCallable is arrayExcludedIndexArm's condition 2 on value, an index-only arm's index value type: no
// value of it can be a function, and it's none of any, unknown, object or {}, which each take one. It's read through
// aliases (the type an alias names), unions and intersections, member by member, and through a type parameter, an
// indexed access or a conditional at its base constraint, so one with no constraint, or whose constraint fails, fails;
// keyof, a template literal and a string mapping are strings or keys whatever they're instantiated with, and pass.
// An object member passes only when no function is one: no call or construct signature, not lib's Function, not
// empty, since every function is assignable to {}, and not a type lib's Function is assignable to, as { length: number
// } is (Diagnostics' ruling on #gcec0bx, the premise's second wall). Its properties aren't walked further: the index
// value is what every property of the arm reads as, and the question is only whether that type can be a function.
// seen ends a value type that refers to itself (the JSON union holds itself): a member met again was judged where it
// was first met.
//
// Mutates: seen is the walk's types already met, shared through its recursion so a type that holds itself ends.
func (lowering *lowering) indexValueAdmitsNoCallable(value *checker.Type, seen map[*checker.Type]bool) bool {
	if value == nil {
		return false
	}
	if seen[value] {
		return true
	}
	seen[value] = true
	flags := value.Flags()
	switch {
	case flags&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive) != 0:
		return false
	case flags&checker.TypeFlagsUnionOrIntersection != 0:
		for _, member := range value.Types() {
			if !lowering.indexValueAdmitsNoCallable(member, seen) {
				return false
			}
		}
		return true
	case flags&checker.TypeFlagsInstantiableNonPrimitive != 0:
		constraint := lowering.checker.GetBaseConstraintOfType(value)
		return constraint != nil && constraint != value && lowering.indexValueAdmitsNoCallable(constraint, seen)
	case flags&checker.TypeFlagsObject != 0:
		if len(lowering.checker.GetSignaturesOfType(value, checker.SignatureKindCall)) != 0 ||
			len(lowering.checker.GetSignaturesOfType(value, checker.SignatureKindConstruct)) != 0 ||
			lowering.isLibraryType(value, "Function", "CallableFunction", "NewableFunction") {
			return false
		}
		for _, info := range lowering.checker.GetIndexInfosOfType(value) {
			// An index of any takes every object, a function's too, as tsc relates it.
			if info.ValueType().Flags()&checker.TypeFlagsAny != 0 {
				return false
			}
		}
		if len(lowering.checker.GetPropertiesOfType(value)) == 0 &&
			len(lowering.checker.GetIndexInfosOfType(value)) == 0 {
			return false
		}
		// A member with no signature still takes a function where Function's own members meet it ({ length: number },
		// a weak type naming name or call), by the checker's relation; no Function to ask fails closed.
		function := lowering.libraryFunctionType()
		return function != nil && !lowering.checker.IsTypeAssignableTo(function, value)
	}
	return true
}

// libraryFunctionType is lib's Function interface, the apparent type every function value has, or nil where a
// declaration other than the library's or the prelude's merges into the global Function (arrayPredicateMember's test).
func (lowering *lowering) libraryFunctionType() *checker.Type {
	symbol := lowering.checker.GetGlobalSymbol("Function", ast.SymbolFlagsType, nil)
	if symbol == nil || len(symbol.Declarations()) == 0 {
		return nil
	}
	for _, declaration := range symbol.Declarations() {
		if file := ast.GetSourceFileOfNode(declaration); !load.IsLibrary(file) && !load.IsPrelude(file) {
			return nil
		}
	}
	return lowering.checker.GetDeclaredTypeOfSymbol(symbol)
}

// numericPropertyName is whether name reads as a number, an index an array may hold an element at: `0`, `"1"`,
// and, failing closed, any spelling ParseFloat takes (`1.5`, `1e3`, `NaN`, `Infinity`).
func numericPropertyName(name string) bool {
	_, parseError := strconv.ParseFloat(name, 64)
	return parseError == nil || errors.Is(parseError, strconv.ErrRange)
}

// arrayStored is whether a value of proven is stored as an array: an array or a tuple, a phantom extension of one
// (phantomExtension, tsc's SortedArray), lib's Array or ReadonlyArray, an interface or class whose base chain
// reaches one (NodeArray's), or an intersection holding one.
//
// Mutates: seen is the walk's types already met, shared through its recursion so each is read once.
func (lowering *lowering) arrayStored(proven *checker.Type, seen map[*checker.Type]bool) bool {
	if proven == nil || seen[proven] {
		return false
	}
	seen[proven] = true
	if proven.Flags()&checker.TypeFlagsIntersection != 0 {
		for _, member := range proven.Types() {
			if lowering.arrayStored(member, seen) {
				return true
			}
		}
		return false
	}
	if proven.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	if lowering.isArrayType(proven) ||
		checker.IsTupleType(proven) ||
		lowering.isLibraryType(proven, "Array", "ReadonlyArray") {
		return true
	}
	if base, _ := lowering.phantomExtension(proven); base != nil && lowering.arrayStored(base, seen) {
		return true
	}
	target := proven
	if proven.ObjectFlags()&checker.ObjectFlagsReference != 0 && proven.Target() != nil {
		target = proven.Target()
	}
	if target.ObjectFlags()&checker.ObjectFlagsClassOrInterface == 0 {
		return false
	}
	for _, base := range lowering.checker.GetBaseTypes(target) {
		if lowering.arrayStored(base, seen) {
			return true
		}
	}
	return false
}

// arrayStoredPropertyNames is every property name a type stored as an array can have, found once: lib's Array
// and ReadonlyArray members, and every name each type of the closed world that arrayStored calls an array declares
// or inherits. The closed world is each interface, class and type alias every file the program holds declares
// (the files kindTagCarriersOf walks, never moduleOrder's runnable modules alone, which leave out a module the
// program only imports types from), each intersection written in one, since `T & { pos: number }` over an array
// type argument is an array holding pos, and each Object.assign's result. The bundled library and the prelude
// are walked too, for their interfaces and classes that extend another (libraryExtensions), such as lib's
// RegExpExecArray, whose index and input an array the program holds can have. The same walk sets arrayStoredIndex,
// whether any of those types has an index signature other than a number's (a string's, failing closed on any other
// key), for arrayExcludedIndexArm.
//
// An intersection holding a type parameter, and no member arrayStored calls an array, counts as one stored as an
// array only when every type parameter it holds has a constraint that may hold an array
// (Adamic.md#enums.array-is-array-axiom's amendment, Nov 27, @system_adamic on #67fpbxv). The premise: a type
// parameter's instantiations are bounded by its constraint, so a constraint no array can satisfy admits no array-stored
// value at that arm, and anything the rule can't read falls to may-hold (constraintMayHoldArray). A value of the
// intersection is a value of each parameter it holds, so one parameter whose constraint no array satisfies rules an
// array out, and the intersection counts only when every parameter's constraint may hold one. "May hold" is
// arrayExcludedArm's own property rule read against these names, which every intersection counted adds to, so the walk
// settles them as a least fixpoint: each is counted once every parameter's constraint may hold an array given the names
// found so far, until no more is. tsc's cloneNode casts, `T & SourceFile` and its siblings with T extends Node, count
// only while Node may hold an array. Node's kind, flags, parent and modifierFlagsCache are on no other array-stored
// type, so they don't count, and Node is in Array.isArray's domain. It fails closed: an array-stored interface that
// also declares kind (`interface ArrayNode extends Array<number>, Node {}`) makes Node a constraint that may hold an
// array, the casts count again, and their names keep Node out (TestArrayPredicateConstraintMayHoldStops). The library
// is part of that premise: its only array-extending types, RegExpExecArray, RegExpMatchArray, RegExpIndicesArray and
// TemplateStringsArray, declare none of Node's names, and neither do Array and ReadonlyArray, which
// TestArrayStoredLibraryTypesDeclareNoNodeName holds, so a library bump checks it again.
func (lowering *lowering) arrayStoredPropertyNames() map[string]bool {
	if lowering.arrayStoredNames != nil {
		return lowering.arrayStoredNames
	}
	names := map[string]bool{}
	index := false
	add := func(proven *checker.Type) {
		for _, property := range lowering.checker.GetPropertiesOfType(proven) {
			names[property.Name()] = true
		}
		for _, info := range lowering.checker.GetIndexInfosOfType(proven) {
			if info.KeyType().Flags() != checker.TypeFlagsNumber {
				index = true
			}
		}
	}
	add(predicateReadonlyArray(lowering.checker, lowering.checker.GetUnknownType(), false))
	add(predicateReadonlyArray(lowering.checker, lowering.checker.GetUnknownType(), true))
	// bounded is each intersection holding a type parameter and no member stored as an array, settled by its
	// parameters' constraints once the walk is done.
	var bounded []*checker.Type
	var collect func(*checker.Type)
	collect = func(proven *checker.Type) {
		if proven == nil {
			return
		}
		switch {
		case proven.Flags()&checker.TypeFlagsUnion != 0:
			for _, member := range proven.Types() {
				collect(member)
			}
		case proven.Flags()&checker.TypeFlagsIntersection != 0:
			parameter := false
			for _, member := range proven.Types() {
				if lowering.arrayStored(member, map[*checker.Type]bool{}) {
					add(proven)
					return
				}
				parameter = parameter || member.Flags()&checker.TypeFlagsTypeParameter != 0
			}
			if parameter {
				bounded = append(bounded, proven)
			}
		case lowering.arrayStored(proven, map[*checker.Type]bool{}):
			add(proven)
		}
	}
	declared := func(node *ast.Node) {
		if symbol := lowering.checker.GetSymbolOfDeclaration(node); symbol != nil {
			collect(lowering.checker.GetDeclaredTypeOfSymbol(symbol))
		}
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		switch node.Kind {
		case ast.KindInterfaceDeclaration, ast.KindClassDeclaration, ast.KindClassExpression,
			ast.KindTypeAliasDeclaration:
			declared(node)
		case ast.KindIntersectionType:
			collect(lowering.checker.GetTypeFromTypeNode(node))
		case ast.KindCallExpression:
			// Object.assign builds its target at an intersection no declaration names, an array's with pos and end
			// when its target is one, as lowering_enum_tag_closed_kind.go's build sites count it.
			callee := ast.SkipParentheses(node.AsCallExpression().Expression)
			if callee.Kind == ast.KindPropertyAccessExpression &&
				callee.Name().Text() == "assign" &&
				lowering.isLibraryGlobal(callee.AsPropertyAccessExpression().Expression, "Object") {
				collect(lowering.checker.GetTypeAtLocation(node))
			}
		}
		node.ForEachChild(visit)
		return false
	}
	for _, extension := range lowering.libraryExtensions() {
		declared(extension)
	}
	for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
		if !load.IsLibrary(file) && !load.IsPrelude(file) {
			file.AsNode().ForEachChild(visit)
		}
	}
	// The least fixpoint: counting an intersection adds its names, which can make another parameter's constraint one
	// that may hold an array, so the pass repeats until it counts none.
	for counted := true; counted; {
		counted = false
		for at, proven := range bounded {
			if proven != nil && lowering.parametersMayHoldArrays(proven, names) {
				add(proven)
				bounded[at] = nil
				counted = true
			}
		}
	}
	lowering.arrayStoredNames, lowering.arrayStoredIndex = names, index
	return names
}

// libraryExtensions is each interface and class the bundled library and the prelude declare that extends another, the
// library's part of arrayStoredPropertyNames' closed world. The library declares thousands of members and no
// intersection a value is built at, so only its declarations that extend another are asked, and its bodies are never
// walked.
func (lowering *lowering) libraryExtensions() []*ast.Node {
	var extensions []*ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		switch node.Kind {
		case ast.KindInterfaceDeclaration, ast.KindClassDeclaration:
			if ast.GetHeritageClause(node, ast.KindExtendsKeyword) != nil {
				extensions = append(extensions, node)
			}
			return false
		case ast.KindModuleDeclaration, ast.KindModuleBlock:
			node.ForEachChild(visit)
		}
		return false
	}
	for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
		if load.IsLibrary(file) || load.IsPrelude(file) {
			file.AsNode().ForEachChild(visit)
		}
	}
	return extensions
}

// parametersMayHoldArrays is whether every type parameter proven, an intersection, holds has a constraint that may
// hold an array given names, the names array-stored types are known to have so far (arrayStoredPropertyNames' least
// fixpoint). Every one must: a value of the intersection is a value of each parameter, so a single constraint no
// array satisfies rules an array out.
func (lowering *lowering) parametersMayHoldArrays(proven *checker.Type, names map[string]bool) bool {
	for _, member := range proven.Types() {
		if member.Flags()&checker.TypeFlagsTypeParameter != 0 &&
			!lowering.constraintMayHoldArray(
				lowering.checker.GetBaseConstraintOfType(member),
				names,
				map[*checker.Type]bool{},
			) {
			return false
		}
	}
	return true
}

// constraintMayHoldArray is whether a value of constraint, a type parameter's, may be stored as an array, given names,
// the names array-stored types are known to have so far. A missing constraint, any, unknown and object may, since
// they bound nothing. A union may when any member may. A type parameter, an indexed access or a conditional is read at
// its base constraint, and may when it has none. An object or an intersection may when arrayStored calls it an array,
// or when it requires no property outside names (arrayExcludedArm's own rule, requiresPropertyOutside); one that does
// has a property every value of it has and no array has. Anything else, a primitive, a literal, keyof, a template
// literal or never, may not, since no array is one. seen ends a constraint that refers to itself, failing closed: one
// met again may hold an array.
//
// Mutates: seen is the walk's constraints already met, shared through its recursion so one that refers to itself ends.
func (lowering *lowering) constraintMayHoldArray(
	constraint *checker.Type,
	names map[string]bool,
	seen map[*checker.Type]bool,
) bool {
	if constraint == nil || seen[constraint] {
		return true
	}
	seen[constraint] = true
	flags := constraint.Flags()
	switch {
	case flags&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive) != 0:
		return true
	case flags&checker.TypeFlagsUnion != 0:
		for _, member := range constraint.Types() {
			if lowering.constraintMayHoldArray(member, names, seen) {
				return true
			}
		}
		return false
	case flags&checker.TypeFlagsInstantiableNonPrimitive != 0:
		base := lowering.checker.GetBaseConstraintOfType(constraint)
		if base == nil || base == constraint {
			return true
		}
		return lowering.constraintMayHoldArray(base, names, seen)
	case flags&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) != 0:
		return lowering.arrayStored(constraint, map[*checker.Type]bool{}) ||
			!lowering.requiresPropertyOutside(constraint, names)
	}
	return false
}

// The pinned checker owns construction of the readonly array type, just as it
// owns predicate flow facts. This introduces no any element contract.
//
// Unsafe: the checker go.mod pins declares createArrayTypeEx(elementType *Type, readonly bool) *Type, the
// signature this repeats, and builds the type from its own global Array or ReadonlyArray, as it does for its own
// calls.
//
//go:linkname predicateReadonlyArray github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).createArrayTypeEx
func predicateReadonlyArray(receiver *checker.Checker, element *checker.Type, readonly bool) *checker.Type

// arrayArmSite is a test lowering built at node whose array brand decides arms, each admitted by arrayExcludedArm or
// arrayExcludedIndexArm.
type arrayArmSite struct {
	node *ast.Node
	arms []*checker.Type
}

// checkArrayArmViews holds each arm a lowered Array.isArray, or a narrowed read checked by the array brand, leans on
// (arrayArmSites) against every checked view the program made, once lowering is done: a view reaching the arm
// (viewsReaching), over a source that may hold a value stored as an array, puts such a value behind the arm with
// nothing read, so the brand would call it no array where Node calls it one. That site is NotYet. A source may hold one
// when it names none, or any member of it is erased (any, unknown, a type parameter, object), an intersection, or an
// object type other than a class instance (a tuple, an array, an interface an array satisfies, or one a view of its own
// stands behind), failing closed.
func (lowering *lowering) checkArrayArmViews() error {
	for _, site := range lowering.arrayArmSites {
		if lowering.firstLinkSkips(site.node) {
			continue
		}
		for _, arm := range site.arms {
			for _, view := range lowering.viewsReaching(arm) {
				if !lowering.mayHoldArrayStored(view.source) {
					continue
				}
				source, where := "a value of no named type", "an unnamed site"
				if view.source != nil {
					source = lowering.checker.TypeToString(view.source)
				}
				if view.node != nil {
					where = lowering.program.Where(view.node)
				}
				target := "no named type"
				if view.target != nil {
					target = lowering.checker.TypeToString(view.target)
				}
				return lowering.notYet(site.node, "Array.isArray over "+
					lowering.checker.TypeToString(arm)+
					", which the checked view of "+
					target+
					" over "+
					source+
					" at "+
					where+
					" can hold an array behind, unread")
			}
		}
	}
	return nil
}

// mayHoldArrayStored is whether a value of source, a checked view's, may be stored as an array (checkArrayArmViews).
func (lowering *lowering) mayHoldArrayStored(source *checker.Type) bool {
	if source == nil {
		return true
	}
	for _, member := range castMembers(source) {
		switch {
		case member.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsTypeParameter|
			checker.TypeFlagsNonPrimitive|checker.TypeFlagsIntersection) != 0:
			return true
		case member.Flags()&checker.TypeFlagsObject != 0 && !isClassInstance(member):
			return true
		}
	}
	return false
}
