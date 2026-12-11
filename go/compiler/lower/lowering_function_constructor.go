package lower

import (
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/fresh"
)

// functionConstructorRoads walks the program's own files once for admitted getter casts.
func (lowering *lowering) functionConstructorRoads() *allocatorRoads {
	if lowering.functionConstructorScan != nil {
		return lowering.functionConstructorScan
	}
	roads := &allocatorRoads{
		constructors: map[*ast.Symbol]*functionConstructor{},
		casts:        map[*ast.Node]*functionConstructor{},
		arrows:       map[*ast.Node]*functionConstructor{},
		literals:     map[*ast.Node]bool{},
	}
	lowering.functionConstructorScan = roads
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindAsExpression {
			if declaration := lowering.allocatorGetterShape(node); declaration != nil {
				symbol := lowering.closedKindFunctionSymbol(declaration)
				constructor := roads.constructors[symbol]
				if constructor == nil {
					constructor = lowering.functionConstructorEligible(declaration, symbol)
					if constructor != nil {
						constructor.index = len(roads.ordered)
						roads.constructors[symbol] = constructor
						roads.ordered = append(roads.ordered, constructor)
					}
				}
				if constructor != nil {
					roads.casts[node] = constructor
					roads.arrows[allocatorGetterArrowOf(node)] = constructor
				}
			}
		}
		node.ForEachChild(visit)
		return false
	}
	for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
		if neverRestProgramFile(file) {
			file.AsNode().ForEachChild(visit)
		}
	}
	// An allocator literal is admitted whole or not at all: a literal holding any member but an admitted getter
	// keeps the any relation's stop at the literal.
	for arrow := range roads.arrows {
		literal := arrow.Parent.Parent
		if _, judged := roads.literals[literal]; judged {
			continue
		}
		whole := true
		for _, property := range literal.AsObjectLiteralExpression().Properties.Nodes {
			if property.Kind != ast.KindPropertyAssignment ||
				roads.arrows[property.AsPropertyAssignment().Initializer] == nil {
				whole = false
			}
		}
		roads.literals[literal] = whole
	}
	return roads
}

// allocatorGetterShape is the function declaration a cast to any, or to allocatorIntersectionCast's intersection,
// names when the cast is an allocator getter's whole result, as utilities.ts's `getNodeConstructor: () => Node as any`
// is, and nil otherwise. The cast is written in .ts, its operand names a function declaration, and it's the expression
// body of an arrow with no parameters that is a property of an object literal initializing a typed const at a module's
// top level. The const's type gives that property one call signature with no parameters, returning a type with exactly
// one construct signature and no call signature, with one construct parameter for each function parameter after this.
// Admitting a generic construct signature here claims nothing about its type parameters. The synthesized
// layout comes from the eligible non-generic function's declared types at its this writes, and the object is
// born as a checked view of the new site's non-generic signature. The getter's type parameters supply no
// representation.
func (lowering *lowering) allocatorGetterShape(cast *ast.Node) *ast.Node {
	as := cast.AsAsExpression()
	if as.Type == nil ||
		(as.Type.Kind != ast.KindAnyKeyword && as.Type.Kind != ast.KindIntersectionType) ||
		strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(cast)), ".a") {
		return nil
	}
	operand := ast.SkipParentheses(as.Expression)
	if !ast.IsIdentifier(operand) {
		return nil
	}
	arrow := allocatorGetterArrowOf(cast)
	if arrow == nil ||
		arrow.Kind != ast.KindArrowFunction ||
		len(arrow.Parameters()) != 0 ||
		len(arrow.TypeParameters()) != 0 ||
		ast.HasSyntacticModifier(arrow, ast.ModifierFlagsAsync) {
		return nil
	}
	if body := arrow.Body(); body == nil || ast.SkipParentheses(body) != cast {
		return nil
	}
	property := arrow.Parent
	if property == nil ||
		property.Kind != ast.KindPropertyAssignment ||
		property.AsPropertyAssignment().Initializer != arrow ||
		!ast.IsIdentifier(property.Name()) {
		return nil
	}
	literal := property.Parent
	if literal == nil || literal.Kind != ast.KindObjectLiteralExpression {
		return nil
	}
	variable := literal.Parent
	if variable == nil ||
		variable.Kind != ast.KindVariableDeclaration ||
		variable.AsVariableDeclaration().Initializer != literal ||
		variable.Type() == nil ||
		!ast.IsIdentifier(variable.Name()) {
		return nil
	}
	list := variable.Parent
	if list == nil ||
		list.Flags&ast.NodeFlagsConst == 0 ||
		list.Parent == nil ||
		list.Parent.Kind != ast.KindVariableStatement ||
		list.Parent.Parent == nil ||
		list.Parent.Parent.Kind != ast.KindSourceFile {
		return nil
	}
	member := lowering.checker.GetPropertyOfType(
		lowering.checker.GetTypeAtLocation(variable.Name()),
		property.Name().Text(),
	)
	if member == nil {
		return nil
	}
	getters := lowering.checker.GetSignaturesOfType(lowering.checker.GetTypeOfSymbol(member), checker.SignatureKindCall)
	if len(getters) != 1 || len(getters[0].Parameters()) != 0 {
		return nil
	}
	made := lowering.checker.GetReturnTypeOfSignature(getters[0])
	constructs := lowering.checker.GetSignaturesOfType(made, checker.SignatureKindConstruct)
	if len(constructs) != 1 || len(lowering.checker.GetSignaturesOfType(made, checker.SignatureKindCall)) != 0 {
		return nil
	}
	symbol := lowering.valueSymbol(operand)
	if symbol == nil {
		return nil
	}
	var declaration *ast.Node
	for _, candidate := range symbol.Declarations() {
		if candidate.Kind == ast.KindFunctionDeclaration {
			if declaration != nil {
				return nil
			}
			declaration = candidate
		}
	}
	if declaration == nil ||
		lowering.closedKindFunctionSymbol(declaration) != symbol ||
		len(constructs[0].Parameters()) != len(declaration.Parameters())-1 {
		return nil
	}
	if as.Type.Kind == ast.KindIntersectionType && !lowering.allocatorIntersectionCast(as.Type, symbol, made) {
		return nil
	}
	return declaration
}

// allocatorIntersectionCast is whether an intersection a getter's operand is cast to is exactly the two members
// adaptation 41 writes in place of any, `typeof F & ReturnType<ObjectAllocator["getXConstructor"]>` (utilities.ts's
// Symbol, Signature and SourceMapSource getters), in either order: the type of the operand's own symbol, and the
// getter's declared return, never judged by spelling: the typeof by the symbol its query resolves to, since two
// functions of one shape have identical types, and the return by tsc's identity relation (identicalTypes). It
// claims nothing the road's reach proof doesn't show, so it rides the same road (Adamic's ruling on #837zjkt). A
// third member, a typeof of another symbol, or any other second member keeps the cast's refusal.
func (lowering *lowering) allocatorIntersectionCast(
	intersection *ast.Node,
	symbol *ast.Symbol,
	made *checker.Type,
) bool {
	members := intersection.AsIntersectionTypeNode().Types.Nodes
	if len(members) != 2 {
		return false
	}
	ownQuery := func(member *ast.Node) bool {
		if member.Kind != ast.KindTypeQuery {
			return false
		}
		name := member.AsTypeQueryNode().ExprName
		return ast.IsIdentifier(name) && lowering.valueSymbol(name) == symbol
	}
	returned := func(member *ast.Node) bool {
		return identicalTypes(lowering.checker, lowering.checker.GetTypeFromTypeNode(member), made)
	}
	return (ownQuery(members[0]) && returned(members[1])) || (returned(members[0]) && ownQuery(members[1]))
}

// functionConstructorEligible is the function constructor a declaration lowers as, or nil when it isn't one:
// its this is a declared parameter, every use of it is a new callee or a cast to any (closedKindNewOnlyFunctions,
// so a read or write of its prototype rules it out), it isn't generic, async or a generator, its other
// parameters are plain required names, it returns void, and its body is nothing but writes
// (functionConstructorWrites): `this.name = value` statements whose values don't hold this, and ifs whose
// conditions don't hold this, each branch a block of such statements or one of them.
//
// That's stricter than the ruling, which asks only that the body never read this before writing it and never
// pass this to a call. Eligibility refuses every read of this and every write but a statement's own: a read
// after a write needs the slot's state at that point proven, and a body that only writes needs no such proof,
// since nothing in it can see a slot before its write. A write on one path is admitted (#837zjkt's slice 2)
// because eligibility doesn't decide presence: the construction window does (layFunctionConstructorWindows),
// reserving every field Absent when some path skips one, and the object is born a checked view, so a read of a
// slot a path left Absent stops loudly where Node reads undefined. A write inside an expression, a loop, a
// return, a switch or a try stays refused. A default, optional or rest parameter is refused for the first cause
// and one more, never because it's unsound: a default's initializer runs before the body's first write and may
// read this, and the dispatch maps a new's arguments onto the parameters one to one, by equal arity (Language's
// f09; tsc's constructors take none).
func (lowering *lowering) functionConstructorEligible(declaration *ast.Node, symbol *ast.Symbol) *functionConstructor {
	if symbol == nil ||
		declaration.Name() == nil ||
		!closedKindDeclaresThis(declaration) ||
		!lowering.closedKindNewOnlyFunctions()[symbol] {
		return nil
	}
	if len(declaration.TypeParameters()) != 0 ||
		ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAsync) ||
		generatorDeclaration(declaration) {
		return nil
	}
	body := declaration.Body()
	if body == nil || body.Kind != ast.KindBlock {
		return nil
	}
	parameters := declaration.Parameters()
	for _, parameter := range parameters[1:] {
		declared := parameter.AsParameterDeclaration()
		if !ast.IsIdentifier(parameter.Name()) ||
			declared.Initializer != nil ||
			declared.QuestionToken != nil ||
			declared.DotDotDotToken != nil {
			return nil
		}
	}
	if returns := lowering.checker.GetReturnTypeOfSignature(
		lowering.checker.GetSignatureFromDeclaration(declaration),
	); returns.Flags()&checker.TypeFlagsVoid == 0 {
		return nil
	}
	writes, admitted := functionConstructorWrites(body.AsBlock().Statements.Nodes, nil)
	if !admitted {
		return nil
	}
	return &functionConstructor{
		declaration: declaration,
		thisType:    lowering.checker.GetTypeAtLocation(parameters[0].Name()),
		writes:      writes,
		constructor: -1,
	}
}

// allocatorGetterCast is the function constructor an admitted cast names, nil for any other node.
func (lowering *lowering) allocatorGetterCast(node *ast.Node) *functionConstructor {
	if node == nil || node.Kind != ast.KindAsExpression {
		return nil
	}
	return lowering.functionConstructorRoads().casts[node]
}

// allocatorGetterArrow is the function constructor an admitted getter arrow returns, nil for any other node.
func (lowering *lowering) allocatorGetterArrow(node *ast.Node) *functionConstructor {
	if node == nil || node.Kind != ast.KindArrowFunction {
		return nil
	}
	return lowering.functionConstructorRoads().arrows[node]
}

// allocatorRelationSite is whether a relation site is an admitted getter arrow, or an allocator literal whose
// every member is one: the any refuseAnyRelation finds there is the road's, deferred with its casts.
func (lowering *lowering) allocatorRelationSite(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind != ast.KindArrowFunction && unwrapped.Kind != ast.KindObjectLiteralExpression {
		return false
	}
	roads := lowering.functionConstructorRoads()
	return roads.arrows[unwrapped] != nil || roads.literals[unwrapped]
}

// functionConstructorAt is whether the function at index is a built function constructor's, whose this
// parameter names the object it makes and takes no argument.
func (lowering *lowering) functionConstructorAt(index int, declaration *ast.Node) bool {
	if declaration.Kind != ast.KindFunctionDeclaration || lowering.functionConstructorScan == nil {
		return false
	}
	for _, constructor := range lowering.functionConstructorScan.ordered {
		if constructor.constructor == index {
			return true
		}
	}
	return false
}

// deferAnyRoad keeps an admitted road's stop, given back by checkFunctionConstructorRoads where the road doesn't
// close.
func (lowering *lowering) deferAnyRoad(node *ast.Node, stop error, cast bool) {
	for _, road := range lowering.anyRoads {
		if road.node == node {
			return
		}
	}
	lowering.anyRoads = append(lowering.anyRoads, anyRoad{node: node, stop: stop, cast: cast})
}

// anyRoadStop is the deferred stop main gave first: a cast's refusal before a relation's, since the refusal walk
// returns the cast's at once and keeps a relation's for last.
func (lowering *lowering) anyRoadStop() error {
	for _, road := range lowering.anyRoads {
		if road.cast {
			return road.stop
		}
	}
	if len(lowering.anyRoads) != 0 {
		return lowering.anyRoads[0].stop
	}
	return nil
}

// functionConstructorIdentity is an admitted cast's value: a fresh object of its function constructor's static
// identity class. The road lets the value go nowhere but a new's callee, so its identity is never observed, and a
// fresh object needs no hoisted binding and no readiness check.
func (lowering *lowering) functionConstructorIdentity(constructor *functionConstructor) (ir.Expression, error) {
	if buildFunctionConstructorError := lowering.buildFunctionConstructor(
		constructor,
	); buildFunctionConstructorError != nil {
		return nil, buildFunctionConstructorError
	}
	return ir.ObjectLiteral{ProgramRegion: lowering.programClass(constructor.static), Class: constructor.static}, nil
}

// buildFunctionConstructor lowers a function constructor once: its static identity class, its class, whose fields
// are its this writes in first-write order at their declared types' storage, and its constructor function, which
// makes the object, runs the body with this as the object, and returns it, as a class's constructor does
// (inheritanceConstructor's single-function form).
//
// Mutates: constructor is the scan's record of the function constructor, given the classes and the function this
// builds, so every later use finds them built.
func (lowering *lowering) buildFunctionConstructor(constructor *functionConstructor) error {
	if constructor.constructor >= 0 {
		return nil
	}
	declaration := constructor.declaration
	name := declaration.Name().Text()
	source := lowering.functionSource(declaration)
	constructor.static = len(lowering.result.Classes) + 1
	lowering.result.Classes = append(
		lowering.result.Classes,
		ir.Class{Source: source, Name: name + "_static", Constructor: -1, Static: true},
	)
	constructor.constructor = len(lowering.result.Functions)
	allocate := source
	allocate.Role = "allocate"
	allocate.Declaration = append(append([]string{}, source.Declaration...), "allocate")
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: name + "_new", Source: allocate, Returns: ir.Object},
	)
	constructor.class = len(lowering.result.Classes) + 1
	lowering.classHolder(constructor.class, constructor.thisType)
	fields := []ir.Field{}
	written := map[string]bool{}
	for _, target := range constructor.writes {
		field := target.Name().Text()
		if written[field] {
			continue
		}
		written[field] = true
		symbol := lowering.checker.GetSymbolAtLocation(target.Name())
		if symbol == nil {
			return lowering.notYet(target, "a function constructor's write of a field its this doesn't declare")
		}
		of, typeOfSymbolError := lowering.typeOfSymbol(target, symbol)
		if typeOfSymbolError != nil {
			return typeOfSymbolError
		}
		if slotless(of) && (of != ir.MaybeBoolean ||
			len(symbol.Declarations()) == 0 ||
			slices.ContainsFunc(symbol.Declarations(), func(member *ast.Node) bool {
				return (member.Kind != ast.KindPropertySignature && member.Kind != ast.KindPropertyDeclaration) ||
					member.PostfixToken() != nil
			})) {
			return lowering.notYet(
				target,
				"a function constructor field of type "+
					lowering.checker.TypeToString(lowering.checker.GetTypeOfSymbol(symbol)),
			)
		}
		// The packed MaybeBoolean zero value carries the undefined tag until the field is written.
		value := zeroValue(of)
		if of.IsReference() {
			value = ir.Undefined{Of: of}
		}
		fields = append(fields, ir.Field{Name: field, Value: value})
	}
	lowering.result.Classes = append(lowering.result.Classes, ir.Class{
		Source:      source,
		Name:        name,
		Definition:  constructor.class,
		Constructor: constructor.constructor,
		Fields:      fields,
	})

	// The body is lowered as a class's constructor is: with locals of its own beside the globals, and no class,
	// instantiation or mapper of whatever was being lowered when the first new needed it.
	this := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "this", Type: ir.Object, Function: constructor.constructor},
	)
	outerLocals, outerInstance, outerSubstitution := lowering.locals, lowering.instance, lowering.substitution
	outerClassType, outerClassNode, outerMapper, outerUnset := lowering.classType, lowering.classNode,
		lowering.typeMapper, lowering.unsetUntil
	lowering.instance, lowering.substitution, lowering.classType, lowering.classNode, lowering.typeMapper,
		lowering.unsetUntil = nil, nil, nil, nil, nil, 0
	lowering.locals = map[*ast.Symbol]int{}
	for symbol, local := range outerLocals {
		if lowering.result.Locals[local].Global {
			lowering.locals[symbol] = local
		}
	}
	lowering.noteLocal(this, constructor.thisType, declaration.Name())
	lowerFunctionError := lowering.lowerFunction(constructor.constructor, declaration, this)
	lowering.locals, lowering.instance, lowering.substitution = outerLocals, outerInstance, outerSubstitution
	lowering.classType, lowering.classNode, lowering.typeMapper, lowering.unsetUntil = outerClassType, outerClassNode,
		outerMapper, outerUnset
	if lowerFunctionError != nil {
		return lowerFunctionError
	}
	function := lowering.result.Functions[constructor.constructor]
	function.Body = append([]ir.Statement{ir.Declare{Local: this, Value: ir.ObjectLiteral{
		ProgramRegion: lowering.programClass(constructor.class),
		Fields:        fields,
		Class:         constructor.class,
	}}}, function.Body...)
	function.Body = append(function.Body, ir.Return{Value: ir.Read{Local: this, Of: ir.Object}})
	function.Returns = ir.Object
	lowering.result.Functions[constructor.constructor] = function
	return nil
}

// functionConstructorCandidates is the function constructors a new through a construct signature may make,
// built: those taking the signature's count of arguments whose this is related to its result either way. The set
// only trims the dispatch; the reach is the proof (checkFunctionConstructorRoads). A generic construct signature
// with such a candidate is NotYet.
func (lowering *lowering) functionConstructorCandidates(
	node *ast.Node,
	target *checker.Type,
) ([]*functionConstructor, error) {
	roads := lowering.functionConstructorRoads()
	if len(roads.ordered) == 0 {
		return nil, nil
	}
	signature := lowering.checker.GetSignaturesOfType(target, checker.SignatureKindConstruct)[0]
	made := lowering.checker.GetReturnTypeOfSignature(signature)
	candidates := []*functionConstructor{}
	for _, constructor := range roads.ordered {
		if len(constructor.declaration.Parameters())-1 != len(signature.Parameters()) {
			continue
		}
		if !lowering.checker.IsTypeAssignableTo(constructor.thisType, made) &&
			!lowering.checker.IsTypeAssignableTo(made, constructor.thisType) {
			continue
		}
		if len(signature.TypeParameters()) != 0 {
			return nil, lowering.notYet(
				node,
				"a new through a generic construct signature a function constructor may answer",
			)
		}
		if buildFunctionConstructorError := lowering.buildFunctionConstructor(
			constructor,
		); buildFunctionConstructorError != nil {
			return nil, buildFunctionConstructorError
		}
		candidates = append(candidates, constructor)
	}
	return candidates, nil
}

// checkFunctionConstructorRoads judges each admitted road once lowering is done, on the whole program's allocation
// graph, as checkSlotWrites judges its writes:
//
//  1. Seal: an allocator, a global declared once with an object literal whose every field is a getter closure
//     returning an identity object, is never assigned, and every read of it in code that can run is the object
//     of a getter's call with no arguments. An alias, an Object.assign into it, a store through it and a pass of
//     it are each another read, and break the seal (Adamic's premise pin).
//  2. Uses: every getter call through a sealed allocator is stored into a local, its cache, or is inside a new's
//     constructor value, and every read of a cache is inside a new's constructor value or is the result of the
//     cache's initializing helper (classConstructorValue). Anything else, a comparison, a pass, a store
//     elsewhere, gives back the deferred stop: the any keeps its refusal.
//  3. Reach: every allocation reaching a new's constructor value is an identity object of one of its candidates,
//     the entry hook naming each identity object and each sealed getter's call (the graph calls a call through a
//     property opaque); an unknown or other reach is NotYet at the new.
//
// A road whose cast reaches no new gives back its deferred stop too. A new in a function nothing runs makes
// nothing, and isn't judged.
func (lowering *lowering) checkFunctionConstructorRoads() error {
	if len(lowering.anyRoads) == 0 && len(lowering.functionConstructorNews) == 0 {
		return nil
	}
	if len(lowering.functionConstructorNews) == 0 {
		return lowering.anyRoadStop()
	}
	assignAllocationSites(lowering.result)
	graph := lowering.flowGraph(lowering.result)
	roads := lowering.functionConstructorRoads()
	statics := map[int]int{}
	for _, constructor := range roads.ordered {
		if constructor.constructor >= 0 {
			statics[constructor.static] = constructor.index
		}
	}
	running := func(visit func(node any) bool) {
		walk(lowering.result.Main, visit)
		for index, function := range lowering.result.Functions {
			if index < len(graph.running) && graph.running[index] {
				walk(function.Body, visit)
			}
		}
	}
	// A getter is a closure whose whole body returns an identity object.
	getters := map[int]int{}
	for index, function := range lowering.result.Functions {
		if !function.Closure || len(function.Body) != 1 {
			continue
		}
		if returned, isReturn := function.Body[0].(ir.Return); isReturn {
			if literal, isLiteral := returned.Value.(ir.ObjectLiteral); isLiteral {
				if constructor, isIdentity := statics[literal.Class]; isIdentity {
					getters[index] = constructor
				}
			}
		}
	}
	// An allocator is a global declared with a literal of getters, each field naming the constructor its getter's
	// identity object is of.
	allocators := map[int]map[string]int{}
	running(func(node any) bool {
		declared, isDeclare := node.(ir.Declare)
		if !isDeclare ||
			declared.Local < 0 ||
			declared.Local >= len(lowering.result.Locals) ||
			!lowering.result.Locals[declared.Local].Global {
			return true
		}
		literal, isLiteral := declared.Value.(ir.ObjectLiteral)
		if !isLiteral || literal.Record || literal.Spread != nil || len(literal.Fields) == 0 {
			return true
		}
		fields := map[string]int{}
		for _, field := range literal.Fields {
			made, isClosure := field.Value.(ir.MakeClosure)
			if !isClosure {
				return true
			}
			constructor, isGetter := getters[made.Function]
			if !isGetter {
				return true
			}
			fields[field.Name] = constructor
		}
		allocators[declared.Local] = fields
		return true
	})
	getterCall := func(value ir.Expression) (int, int, bool) {
		return allocatorGetterCall(value, allocators)
	}
	declares, assigns, reads, calls := map[int]int{}, map[int]int{}, map[int]int{}, map[int]int{}
	running(func(node any) bool {
		switch value := node.(type) {
		case ir.Declare:
			declares[value.Local]++
		case ir.Assign:
			assigns[value.Local]++
		case ir.Read:
			reads[value.Local]++
		case ir.CallClosure:
			if allocator, _, isGetter := getterCall(value); isGetter {
				calls[allocator]++
			}
		}
		return true
	})
	sealed := map[int]bool{}
	unsealed := false
	for allocator := range allocators {
		sealed[allocator] = declares[allocator] == 1 && assigns[allocator] == 0 && reads[allocator] == calls[allocator]
		unsealed = unsealed || !sealed[allocator]
	}
	sealedGetter := func(value ir.Expression) (int, bool) {
		allocator, constructor, isGetter := getterCall(value)
		return constructor, isGetter && sealed[allocator]
	}

	// Each new's constructor value, the first argument of its dispatch, where code that can run calls it.
	dispatches := map[int]int{}
	for index, record := range lowering.functionConstructorNews {
		dispatches[record.dispatch] = index
	}
	constructorValues := make([][]ir.Expression, len(lowering.functionConstructorNews))
	running(func(node any) bool {
		if call, isCall := node.(ir.Call); isCall && len(call.Arguments) > 0 {
			// A dispatch is a direct call, whose one target is its function.
			if targets := lowering.result.CallTargets(call); len(targets) == 1 {
				if index, isDispatch := dispatches[targets[0]]; isDispatch {
					constructorValues[index] = append(constructorValues[index], call.Arguments[0])
				}
			}
		}
		return true
	})

	// Uses: a cache is a local a sealed getter's call is stored into.
	caches := map[int]bool{}
	totalCalls, admittedCalls := 0, 0
	running(func(node any) bool {
		switch node := node.(type) {
		case ir.Declare:
			if _, isGetter := sealedGetter(node.Value); isGetter {
				caches[node.Local] = true
				admittedCalls++
			}
		case ir.Assign:
			if _, isGetter := sealedGetter(node.Value); isGetter {
				caches[node.Local] = true
				admittedCalls++
			}
		case ir.CallClosure:
			if _, isGetter := sealedGetter(node); isGetter {
				totalCalls++
			}
		}
		return true
	})
	admittedReads := map[int]int{}
	for _, values := range constructorValues {
		for _, value := range values {
			walk(value, func(node any) bool {
				switch inner := node.(type) {
				case ir.Read:
					if caches[inner.Local] {
						admittedReads[inner.Local]++
					}
				case ir.CallClosure:
					if _, isGetter := sealedGetter(inner); isGetter {
						admittedCalls++
					}
				}
				return true
			})
		}
	}
	for index, function := range lowering.result.Functions {
		if function.Name != "class_constructor_cache" || index >= len(graph.running) || !graph.running[index] {
			continue
		}
		walk(function.Body, func(node any) bool {
			if returned, isReturn := node.(ir.Return); isReturn {
				if read, isRead := returned.Value.(ir.Read); isRead && caches[read.Local] {
					admittedReads[read.Local]++
				}
			}
			return true
		})
	}
	used := totalCalls == admittedCalls
	for cache := range caches {
		used = used && reads[cache] == admittedReads[cache]
	}
	if !used {
		if stop := lowering.anyRoadStop(); stop != nil {
			return stop
		}
		return lowering.notYet(
			lowering.functionConstructorNews[0].node,
			"a function constructor's value used other than as a new's constructor",
		)
	}

	// A cache fill assigns the getter's value and returns that same cache.
	fills := map[int]int{}
	fillReads := map[int]int{}
	for index, function := range lowering.result.Functions {
		if function.Name != "class_constructor_cache" ||
			index >= len(graph.running) ||
			!graph.running[index] ||
			len(function.Body) != 2 {
			continue
		}
		assignment, assigns := function.Body[0].(ir.Assign)
		returned, returns := function.Body[1].(ir.Return)
		if !assigns || !returns || !caches[assignment.Local] {
			continue
		}
		read, isRead := returned.Value.(ir.Read)
		if _, isGetter := sealedGetter(assignment.Value); isGetter && isRead && read.Local == assignment.Local {
			fills[index] = read.Local
			fillReads[read.Local]++
		}
	}
	plainDeclares, otherDeclares := map[int]int{}, map[int]int{}
	running(func(node any) bool {
		switch node := node.(type) {
		case ir.Declare:
			if node.Value == nil && !node.Uninitialized {
				plainDeclares[node.Local]++
			} else if node.Value != nil {
				otherDeclares[node.Local]++
			}
		case ir.Coalesce:
			read, isRead := node.Value.(ir.Read)
			if !isRead || !caches[read.Local] {
				break
			}
			target := -1
			switch fill := node.Fallback.(type) {
			case ir.Call:
				if targets := lowering.result.CallTargets(fill); len(fill.Arguments) == 0 && len(targets) == 1 {
					target = targets[0]
				}
			case ir.CallClosure:
				if !fill.Optional && !fill.Bound && len(fill.Arguments) == 0 {
					targets := lowering.result.ClosureTargets(fill)
					if !targets.Unknown && len(targets.Functions) == 1 {
						target = targets.Functions[0]
					}
				}
			default:
				// Every other fill is no call of one known getter, so it fills no cache.
			}
			if cache, ownFill := fills[target]; ownFill && cache == read.Local {
				fillReads[cache]++
			}
		}
		return true
	})
	// Keep this local to the constructor road: a nil source's Unknown holds a non-nullable
	// local read before assignment everywhere else. Here undefined reaches only the ir.Coalesce
	// test, which takes the getter, and a filled cache holds a truthy constructor and never takes
	// the fallback again. classConstructorValue lowers ?? to the same Coalesce as ||, since
	// the only falsy values a constructor cache can hold are nullish.
	// The collector in view_flow.go skips a preallocated Uninitialized Declare with
	// no value, so it adds no source. TestFunctionConstructorLexicalCacheDeadZone
	// pins the binding's dead zone before its plain declaration runs.
	for cache := range caches {
		if plainDeclares[cache] != 1 || otherDeclares[cache] != 0 || reads[cache] != fillReads[cache] {
			continue
		}
		for index, source := range graph.sources[cache+1] {
			if source == nil {
				graph.sources[cache+1][index] = ir.Undefined{Of: ir.Object}
			}
		}
	}

	graph.entry = func(value ir.Expression) int {
		switch value := value.(type) {
		case ir.ObjectLiteral:
			if constructor, isIdentity := statics[value.Class]; isIdentity {
				return constructor + 1
			}
		case ir.CallClosure:
			if constructor, isGetter := sealedGetter(value); isGetter {
				return constructor + 1
			}
		default:
			// Every other expression makes no constructor identity this road tracks.
		}
		return 0
	}
	for index, record := range lowering.functionConstructorNews {
		if lowering.firstLinkSkips(record.node) {
			continue
		}
		candidates := map[int]bool{}
		for _, candidate := range record.candidates {
			candidates[candidate+1] = true
		}
		for _, value := range constructorValues[index] {
			reaches := graph.ReachingAllocations(value)
			if reaches.Unknown {
				if unsealed {
					return lowering.notYet(record.node, functionConstructorUnsealed)
				}
				return lowering.notYet(
					record.node,
					"a new of a function constructor whose constructor value's reach isn't known ("+
						strings.Join(reaches.Reasons, "; ")+
						")",
				)
			}
			// A value no allocation reaches would meet the dispatch's panic, where Node throws a TypeError a program
			// can catch, so it stops here instead.
			if len(reaches.Sites) == 0 {
				return lowering.notYet(record.node, "a new whose constructor value no function constructor reaches")
			}
			for _, site := range reaches.Sites {
				if !candidates[site] {
					return lowering.notYet(
						record.node,
						"a new whose constructor value may be something other than its function constructors",
					)
				}
			}
		}
	}
	return nil
}

// layFunctionConstructorWindows lays each built function constructor's instance by its construction window
// (fresh.ConstructionWindow, #w8nanzw (B), Adamic.md#shapes.factory-unwritten-fields applied): the window is F_new's
// body from the allocation of this to the object's first escape, its return at the latest, and windowLayout reads it.
// It runs once the program is lowered and its exceptions are known, never while F_new is built: the window's paths are
// its flow graph's, whose throw edges exceptions() decides and whose virtual calls name the targets
// finishClassCalls records, and a graph built before either would leave out a path that skips a write. Every
// pass after it reads the layout it lays, readiness and the emitters among them, and checkSlotWrites before it
// counts an Absent field as the slot it is (holdsSlot). A field the window never writes has no slot the rule
// can give it, and is NotYet. It changes only the fields' Absent and Uninitialized, never their names, values,
// order or count, and every reader of a field's presence runs after it (checkHostMemberWrites' hostMemberField,
// readiness, the program region and both emitters, the native's choice of adamic_object_construct among them);
// the readers before it (builtTypes, graphAllocation, findCycles, checkSlotWrites' holdsSlot, the flow graphs,
// none cached) read names, values and types only, so laying presence here is what laying it in
// buildFunctionConstructor would be (TestFunctionConstructorReorderedWindowConstructs).
func (lowering *lowering) layFunctionConstructorWindows() error {
	if lowering.functionConstructorScan == nil {
		return nil
	}
	for _, constructor := range lowering.functionConstructorScan.ordered {
		if constructor.constructor < 0 {
			continue
		}
		// A first-link lowering's trapped constructor lowers as its trap's stub, which allocates nothing.
		if lowering.firstLinkSkips(constructor.declaration) {
			continue
		}
		body := lowering.result.Functions[constructor.constructor].Body
		// The allocation is the Declare whose value is a literal of the constructor's class.
		allocation := -1
		var declared ir.Declare
		var literal ir.ObjectLiteral
		for index, statement := range body {
			candidate, isDeclare := statement.(ir.Declare)
			if !isDeclare {
				continue
			}
			made, isLiteral := candidate.Value.(ir.ObjectLiteral)
			if isLiteral && made.Class == constructor.class {
				allocation, declared, literal = index, candidate, made
				break
			}
		}
		if allocation < 0 {
			return lowering.notYet(
				constructor.declaration,
				"a function constructor whose allocation of this can't be found to lay its fields",
			)
		}
		laid, unwritten := windowLayout(
			literal.Fields,
			fresh.ConstructionWindow(lowering.result, constructor.constructor, &body[allocation]),
		)
		if unwritten != "" {
			return lowering.notYet(
				constructor.declaration,
				"a function constructor whose object may be seen before it writes "+unwritten,
			)
		}
		literal.Fields = laid
		declared.Value = literal
		body[allocation] = declared
		lowering.result.Classes[constructor.class-1].Fields = laid
	}
	return nil
}
