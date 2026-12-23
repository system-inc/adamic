// Functions and declarations moved unchanged from lower.go.
package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"slices"
)

// variables lowers const and let declarations, each to a local of its own.
func (lowering *lowering) variables(list *ast.Node) ([]ir.Statement, error) {
	if list.Flags&ast.NodeFlagsBlockScoped == 0 && !assertionVarDeclarations(list) && !namespaceVariable(list) {
		return nil, &Refused{Where: lowering.program.Where(list), What: "var", Fix: "use const or let"}
	}
	statements := []ir.Statement{}
	for _, declaration := range list.AsVariableDeclarationList().Declarations.Nodes {
		if lowering.nodeStdoutAlias(declaration) {
			continue // const stdout = process.stdout declares nothing: its uses are stdout's (library_node_host.go)
		}
		name := declaration.Name()
		if name.Kind == ast.KindArrayBindingPattern || name.Kind == ast.KindObjectBindingPattern {
			// const [a, b] = tuple, and const { x, y } = object (lowering_collections.go).
			destructured, destructureError := lowering.destructure(
				name,
				declaration.AsVariableDeclaration().Initializer,
			)
			if destructureError != nil {
				return nil, destructureError
			}
			for index, statement := range destructured {
				if declared, ok := statement.(ir.Declare); ok &&
					lowering.result.Locals[declared.Local].NamespaceVarDeclared {
					destructured[index] = ir.Assign{Local: declared.Local, Value: declared.Value}
				}
			}
			statements = append(statements, destructured...)
			continue
		}
		if !ast.IsIdentifier(name) {
			return nil, lowering.notYet(name, "a destructuring declaration")
		}
		if site := lowering.dispatchCallee(declaration); site != nil {
			// Ruling 17's admitted dispatch: fn holds no value and has no local, only the kind its uses read, held
			// once here (lowering_dispatch.go).
			held, dispatchDeclarationError := lowering.dispatchDeclaration(site)
			if dispatchDeclarationError != nil {
				return nil, dispatchDeclarationError
			}
			statements = append(statements, held...)
			continue
		}
		if initializer := declaration.AsVariableDeclaration().Initializer; initializer != nil &&
			lowering.function != nil &&
			!lowering.function.Suspends() {
			// A generator's direct call stored in a local of a function (#qk8rztp S2c-4-1). At a
			// module's top level, or in a function that suspends, the call stops where it's lowered
			// below, as it did before.
			function, isGenerator, storedGeneratorCalleeError := lowering.storedGeneratorCallee(initializer)
			if storedGeneratorCalleeError != nil {
				return nil, storedGeneratorCalleeError
			}
			if isGenerator {
				stored, storedGeneratorError := lowering.storedGenerator(list, declaration, function)
				if storedGeneratorError != nil {
					return nil, storedGeneratorError
				}
				statements = append(statements, stored...)
				continue
			}
		}

		if list.Flags&ast.NodeFlagsBlockScoped == 0 && !namespaceVariable(list) {
			if symbol := lowering.symbol(name); symbol != nil && len(symbol.Declarations()) > 1 {
				return nil, &Refused{
					Where: lowering.program.Where(declaration),
					What:  "repeated var assertion declarations",
					Fix:   "use one declaration and subsequent assignments",
				}
			}
		}
		local, declareLocalError := lowering.declareLocal(name)
		if declareLocalError != nil {
			return nil, declareLocalError
		}
		if list.Flags&ast.NodeFlagsBlockScoped == 0 {
			lowering.result.Locals[local].Hoisted = true
		}
		if lowering.result.Locals[local].NamespaceVarDeclared && declaration.Initializer() == nil {
			continue // Hoisted storage must not overwrite an earlier assignment.
		}
		if lowering.uninitializedDeclaration(declaration) {
			lowering.result.Locals[local].Uninitialized = true
			initializer := declaration.AsVariableDeclaration().Initializer
			declaration := ir.Declare{Local: local, Uninitialized: true}
			if lowering.result.Locals[local].Placeholder != "" {
				declaration.Value = lowering.placeholderInitialValue(initializer, lowering.result.Locals[local].Type)
			}
			statements = append(statements, declaration)
			continue
		}

		var value ir.Expression
		var expressionError error
		if initializer := declaration.AsVariableDeclaration().Initializer; initializer != nil {
			if lowering.initializing == nil {
				lowering.initializing = map[int]*ast.Node{}
			}
			lowering.initializing[local] = name
			readyBefore := lowering.result.Locals[local].Ready
			if lowering.detachedOwnDeclaration(declaration) && lowering.detachedOwnMethod(initializer) {
				value = ir.BooleanConstant{Value: true}
			} else {
				value, expressionError = lowering.expression(initializer)
			}
			delete(lowering.initializing, local)
			if expressionError != nil {
				return nil, expressionError
			}
			if ready := lowering.result.Locals[local].Ready; ready != 0 && readyBefore == 0 {
				// The initializer captured its own variable (touch): its storage and readiness cell exist
				// before the initializer runs, and initializeLocal readies it after. The storage is declared
				// uninitialized, a cell made before its declaration runs, so a reach reads its value from the
				// Assign that makes it ready (view_flow.go's road 7), as it does preallocateNestedBindings'.
				statements = append(
					statements,
					ir.Declare{Local: ready - 1, Value: ir.BooleanConstant{Value: false}},
					ir.Declare{Local: local, Uninitialized: true},
				)
			}
		} else if !lowering.result.Locals[local].NamespaceVarDeclared &&
			(lowering.includesUndefined(lowering.checker.GetTypeAtLocation(name)) ||
				lowering.unsetLets[local] ||
				lowering.evolvingObject(name) != nil) {
			// An optional declaration can be read before assignment, and so can an unset let. Its first value
			// is undefined, not the backend's unobservable storage placeholder. Namespace
			// var was initialized when hoisted; a later declaration must not reset it.
			value = ir.Undefined{Of: ir.Object}
		}
		if closure, literal := value.(ir.MakeClosure); literal && list.Flags&ast.NodeFlagsConst != 0 {
			lowering.result.Locals[local].ConstantClosure = closure.Function + 1
		}
		if lowering.result.Locals[local].NamespaceVarDeclared {
			if value != nil {
				statements = append(
					statements,
					ir.Assign{Local: local, Value: fit(value, lowering.result.Locals[local].Type)},
				)
			}
		} else {
			statements = append(
				statements,
				lowering.initializeLocal(local, fit(value, lowering.result.Locals[local].Type))...,
			)
		}
	}
	return statements, nil
}

// skipped reports whether an element of an array binding pattern is a hole, as in const [, b]: the
// checker's tree has a binding element with no name there.
func skipped(binding *ast.Node) bool {
	return binding.Kind == ast.KindOmittedExpression || binding.Name() == nil
}

// declareLocal makes a new local for a declared name, typed by what the checker proved for it.
func (lowering *lowering) declareLocal(name *ast.Node) (int, error) {
	return lowering.declareLocalHeld(name, 0)
}

func (lowering *lowering) declareLocalHeld(name *ast.Node, held ir.Type) (int, error) {
	symbol := lowering.symbol(name)
	if symbol == nil {
		return 0, lowering.notYet(name, "the checker gave a declaration no symbol")
	}
	valueType := ir.Object
	inferred := lowering.evolvingObject(name)
	if held != 0 {
		valueType = held
	} else if lowering.detachedOwnAlias(name) != nil {
		valueType = ir.Boolean
	} else if lowering.detachedOwnObjectParameter(name) {
		valueType = ir.Object
	} else if !lowering.alwaysUndefined[symbol] && !lowering.caught[symbol] {
		var typeOfError error
		if valueType, typeOfError = lowering.typeOf(name); typeOfError != nil {
			if inferred == nil {
				return 0, typeOfError
			}
			valueType = ir.Object
		}
	}
	if origin := lowering.placeholderOrigin(name); origin != "" {
		valueType = placeholderStorage(valueType)
	}
	unsetField := ""
	if declaration := name.Parent; declaration != nil &&
		declaration.Kind == ast.KindVariableDeclaration &&
		declaration.Type() == nil &&
		declaration.Initializer() != nil &&
		declaration.Parent.Flags&ast.NodeFlagsConst != 0 {
		unsetField = lowering.savedFactoryOrigin(declaration.Initializer(), map[*ast.Symbol]bool{})
		if unsetField != "" {
			valueType = ir.Union
		}
	}
	if lowering.locals == nil {
		lowering.locals = map[*ast.Symbol]int{}
	}
	if local, isDeclared := lowering.locals[symbol]; isDeclared {
		// A global, registered before anything was lowered.
		return local, nil
	}
	if held == 0 && lowering.unsetLet(name) {
		var unsetLetStorageError error
		if valueType, unsetLetStorageError = lowering.unsetLetStorage(name); unsetLetStorageError != nil {
			return 0, unsetLetStorageError
		}
		if lowering.unsetLets == nil {
			lowering.unsetLets = map[int]bool{}
		}
		lowering.unsetLets[len(lowering.result.Locals)] = true
	}
	lowering.locals[symbol] = len(lowering.result.Locals)
	lowering.result.Locals = append(lowering.result.Locals, ir.Local{
		UnsetField:  unsetField,
		Name:        name.Text(),
		Type:        valueType,
		Function:    lowering.functionIndex,
		Placeholder: lowering.placeholderOrigin(name),
		Uninitialized: lowering.placeholderOrigin(name) != "" && (name.Parent.Kind != ast.KindParameter ||
			lowering.uninitializedInitializer(name.Parent.AsParameterDeclaration().Initializer)),
	})
	proven := lowering.checker.GetTypeAtLocation(name)
	if lowering.detachedOwnAlias(name) != nil {
		// This local holds only the readiness marker. The intrinsic cannot escape,
		// so cycle analysis must not treat it as a user closure capturing cells.
		proven = lowering.checker.GetBooleanType()
	} else if inferred != nil {
		proven = inferred
	}
	lowering.noteLocal(lowering.locals[symbol], proven, name)
	return lowering.locals[symbol], nil
}

// noteAlso keeps another checker type a local has: a this shared by more than one instantiation.
func (lowering *lowering) noteAlso(local int, proven *checker.Type) {
	if lowering.localAlso == nil {
		lowering.localAlso = map[int][]*checker.Type{}
	}
	lowering.localAlso[local] = append(lowering.localAlso[local], proven)
}

// noteLocal keeps a local's checker type and declaration for the cycle finder.
func (lowering *lowering) noteLocal(local int, proven *checker.Type, node *ast.Node) {
	if lowering.localTypes == nil {
		lowering.localTypes, lowering.localNodes = map[int]*checker.Type{}, map[int]*ast.Node{}
	}
	lowering.localTypes[local], lowering.localNodes[local] = lowering.concrete(proven), node
	lowering.result.Locals[local].Source = lowering.sourceIdentity(node)
	if lowering.instance != nil {
		lowering.instance.templates = append(lowering.instance.templates, template{local: local, proven: proven})
	}
}

// symbol is what a name refers to, the same whichever file names it, read where it's read. An import
// resolves to what it imports in a type position (ast.IsPartOfTypeNode: a type reference, an implements
// clause) and wherever the symbol has no value meaning of its own. A type import merged with a local value
// of the same name, as tsc's utilities.ts imports Node and declares function Node, reads as that value in
// a value position, a typeof operand and a class's extends included, as the checker reads it. An alias of
// a value never merges with a local value (TS2440), so no other name moves. An exported declaration
// resolves to its export symbol, so one declaration is one symbol.
func (lowering *lowering) symbol(node *ast.Node) *ast.Symbol {
	symbol := lowering.checker.GetSymbolAtLocation(node)
	if symbol == nil {
		return nil
	}
	if symbol.Flags()&ast.SymbolFlagsAlias != 0 &&
		(symbol.Flags()&ast.SymbolFlagsValue == 0 || ast.IsPartOfTypeNode(node)) {
		symbol = lowering.checker.GetAliasedSymbol(symbol)
	}
	return lowering.checker.GetExportSymbolOfSymbol(symbol)
}

// valueSymbol is the symbol an identifier reads or writes as a value, as symbol gives it. A shorthand
// property's name is the property to GetSymbolAtLocation, so { x } and ({ x } = other) are resolved to the
// variable they read and write, or a walk asking whether a name reads or writes x would miss both
// (#3sdynvn). An identifier in the shorthand's default, the y of { x = y }, is an ordinary reference.
func (lowering *lowering) valueSymbol(node *ast.Node) *ast.Symbol {
	if parent := node.Parent; parent == nil ||
		parent.Kind != ast.KindShorthandPropertyAssignment ||
		parent.Name() != node {
		return lowering.symbol(node)
	}
	symbol := lowering.checker.GetShorthandAssignmentValueSymbol(node.Parent)
	if symbol == nil {
		return nil
	}
	if symbol.Flags()&ast.SymbolFlagsAlias != 0 &&
		(symbol.Flags()&ast.SymbolFlagsValue == 0 || ast.IsPartOfTypeNode(node)) {
		symbol = lowering.checker.GetAliasedSymbol(symbol)
	}
	return lowering.checker.GetExportSymbolOfSymbol(symbol)
}

// local finds the local an identifier refers to, and notes a capture if it belongs to another
// function.
func (lowering *lowering) local(identifier *ast.Node) (int, bool) {
	return lowering.localOf(identifier, lowering.symbol(identifier))
}

// localOf is local for a symbol the identifier refers to other than the one it names: in
// { a } = value, a names the pattern's property, and the variable written is its value symbol.
func (lowering *lowering) localOf(identifier *ast.Node, symbol *ast.Symbol) (int, bool) {
	local, isLocal := lowering.locals[symbol]
	if isLocal {
		lowering.touch(local)
		if declared := lowering.result.Locals[local]; declared.Placeholder != "" &&
			declared.Captured &&
			declared.Preallocated &&
			declared.Ready == 0 {
			lowering.holdUnlowerable(lowering.notYet(
				identifier,
				"an unset-capable capture before its declaration without a separate declaration-readiness cell",
			))
		}
	}
	return local, isLocal
}

// touch notes that the function being lowered reads or writes a local. One declared in another
// function, and not a global, is captured: it moves into a cell, and every closure being lowered
// between its function and this one carries that cell in its environment. A cell holds a local of
// any type. A Union is one counted heap reference whatever initializes it, a placeholder or a value
// (#n7sx9gz): each write fits its member into the Union, the cell releases what it held, and a read
// is the Union every closure shares. boolean | undefined is one byte, adamic_value's maybe_boolean
// (false 0, true 1, undefined 2), packed on each write and unpacked on each read, as an object's
// field holds it (#fds729j).
func (lowering *lowering) touch(local int) {
	declared := lowering.result.Locals[local]
	if declared.Ready != 0 {
		lowering.touch(declared.Ready - 1)
	}
	if declared.Global || declared.Function == lowering.functionIndex {
		return
	}
	lowering.result.Locals[local].Captured = true
	if name, isInitializing := lowering.initializing[local]; isInitializing &&
		declared.Ready == 0 &&
		!blockScopedName(name) {
		// var f = g(() => f)!: a var has no dead zone, so a read during its initializer gives undefined, not the
		// ReferenceError a readiness cell would throw; it keeps the stop until it has a hoisted-undefined road of
		// its own (Lower's must on #dv99xzy). Only an assertion var list reaches here, since variables refuses
		// any other var, and a namespace's var is a global.
		lowering.holdUnlowerable(
			lowering.notYet(name, "a function value that captures the variable its own initializer declares"),
		)
	} else if isInitializing && declared.Ready == 0 {
		// const f = () => f(): the function value is made while its own variable is in its dead zone, so
		// the variable gets its storage and a readiness cell before the initializer runs, as a switch's
		// lexical binding does (switchBindings), and variables declares both ahead of it. A read through
		// the capture is checked, so a call made during the initializer throws Node's ReferenceError,
		// and the declaration readies it once the initializer is done (#dv99xzy).
		ready := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: name.Text() + "_ready", Type: ir.Boolean, Function: declared.Function},
		)
		lowering.result.Locals[local].Ready = ready + 1
		lowering.touch(ready)
	}
	start := 0
	for position, closure := range lowering.closures {
		if closure == declared.Function {
			start = position + 1
		}
	}
	for _, closure := range lowering.closures[start:] {
		function := &lowering.result.Functions[closure]
		if !slices.Contains(function.Environment, local) {
			function.Environment = append(function.Environment, local)
		}
	}
}

// blockScopedName is whether the variable a declaration's name declares is a let or a const, which has a dead
// zone, rather than a var, which doesn't.
func blockScopedName(name *ast.Node) bool {
	declaration := name.Parent
	if declaration == nil || declaration.Kind != ast.KindVariableDeclaration || declaration.Parent == nil {
		return false
	}
	return declaration.Parent.Flags&ast.NodeFlagsBlockScoped != 0
}

// checked guards switch lexical bindings, captured cells, and globals reached before initialization.
func (lowering *lowering) checked(local int) bool {
	return lowering.result.Locals[local].NamespaceState ||
		lowering.result.Locals[local].Ready != 0 ||
		(lowering.result.Locals[local].Global && (lowering.function != nil || lowering.cyclicModules)) ||
		(lowering.function != nil &&
			lowering.result.Locals[local].Preallocated &&
			lowering.result.Locals[local].Captured)
}

func (lowering *lowering) constant(value string) int {
	if lowering.strings == nil {
		lowering.strings = map[string]int{}
	}
	if index, isKnown := lowering.strings[value]; isKnown {
		return index
	}
	lowering.strings[value] = len(lowering.result.Strings)
	lowering.result.Strings = append(lowering.result.Strings, value)
	return lowering.strings[value]
}

// localRead preserves checker narrowing for both private and qualified singleton reads.
func (lowering *lowering) localRead(node *ast.Node, local int) (ir.Expression, error) {
	lowering.narrowedRead(node, local)
	if origin := lowering.result.Locals[local].Placeholder; origin != "" {
		return lowering.placeholderRead(node, ir.Read{
			Local:   local,
			Of:      lowering.result.Locals[local].Type,
			Checked: lowering.result.Locals[local].NamespaceState || lowering.checkedModuleRead(node, local),
			Unset:   true,
		}, origin), nil
	}
	stored := ir.Read{
		Local:     local,
		Of:        lowering.result.Locals[local].Type,
		Checked:   lowering.result.Locals[local].NamespaceState || lowering.checkedModuleRead(node, local),
		Readiness: sourceExpression(node),
	}
	read := ir.Expression(stored)
	if lowering.unsetLets[local] {
		value, whole := lowering.unsetLetRead(node, stored)
		if whole {
			return value, nil
		}
		read = value
	}
	if origin := lowering.result.Locals[local].UnsetField; origin != "" {
		return lowering.unsetSpecialization(node, read, lowering.checker.GetTypeOfSymbol(lowering.symbol(node)), origin)
	}
	if lowering.result.Locals[local].Type == ir.Union {
		if lowering.nullableObjectUnion(lowering.checker.GetTypeOfSymbol(lowering.symbol(node))) {
			return lowering.checkedNullableObject(node, read), nil
		}
		// Where the checker has narrowed it to fewer members held one way, it's read as that.
		parent := node.Parent
		for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
			parent = parent.Parent
		}
		observing := comparedWithUndefined(node) ||
			(parent != nil && parent.Kind == ast.KindTypeOfExpression) ||
			unionEqualityObservation(node) ||
			lowering.checker.GetTypeAtLocation(node).Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0
		if narrowed, isKnown := lowering.representation(
			lowering.checker.GetTypeAtLocation(node),
		); isKnown && narrowed != ir.Union && !observing {
			// Calls and captured writes can invalidate the checker's narrowing. Check the
			// held member before casting it, with ordinary IR shared by both backends.
			name := "object"
			switch narrowed.Present() {
			case ir.Number:
				name = "number"
			case ir.Boolean:
				name = "boolean"
			case ir.String:
				name = "string"
			case ir.Closure:
				name = "function"
			}
			nullable, excludesArray := false, false
			if name == "object" {
				// typeof cannot distinguish object members: null, another class, a typed array
				// or a promise all say object. Beside the narrowed members, only undefined, null
				// (tested for below) and the kinds typeof tells from an object may sit, so any
				// other member, or one whose holding isn't known, stops here. Arrays use their
				// own brand check; a class beside an array also excludes that brand below, and so
				// does an interface arm Array.isArray's domain admits, whose required property no
				// array can have (arrayExcludedArm, Adamic's ruling on #s8gy89r). A read narrowed to
				// a record held as ir.Record excludes its array members by the same brand where the
				// domain admits the record (arrayExcludedIndexArm, Adamic.md#enums.array-is-array-axiom's amendment on
				// #gcec0bx), and null by its own test; every other member held as an object or a
				// record keeps the stop, since typeof says object for a dictionary and a class
				// instance alike (narrowed_union_record_test.go).
				declared := lowering.concrete(lowering.checker.GetTypeOfSymbol(lowering.symbol(node)))
				members := []*checker.Type{declared}
				if declared.Flags()&checker.TypeFlagsUnion != 0 {
					members = declared.Types()
				}
				observed := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
				kept := []*checker.Type{observed}
				if observed.Flags()&checker.TypeFlagsUnion != 0 {
					kept = observed.Types()
				}
				for _, member := range members {
					held, known := lowering.representation(member)
					if narrowed == ir.Array {
						// Tuples and erased views can hide a layout other than adamic_array.
						if !lowering.admitArrayPredicate(node, member) {
							return nil, lowering.notYet(
								node,
								"a narrowed union member whose object tag cannot be checked with typeof; keep differently held object kinds in separately typed variables",
							)
						}
						continue
					}
					if (narrowed == ir.Object || narrowed == ir.Record) &&
						known &&
						held == ir.Array &&
						lowering.admitArrayPredicate(node, observed) {
						excludesArray = true
						continue
					}
					if known && held == narrowed && (slices.Contains(kept, member) ||
						member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsVoid) != 0) {
						// A narrowed member, or undefined held as a missing object, which typeof says
						// undefined for.
						continue
					}
					if known && held == narrowed && member.Flags()&checker.TypeFlagsNull != 0 {
						nullable = true
						continue
					}
					if narrowed == ir.Record &&
						known &&
						held == ir.Object &&
						member.Flags()&(checker.TypeFlagsNull|checker.TypeFlagsUndefined|checker.TypeFlagsVoid) != 0 {
						// null, undefined and void are held as a missing object beside a record too: typeof
						// says undefined for undefined and void, as at an object narrowing, and null is tested
						// for below.
						nullable = nullable || member.Flags()&checker.TypeFlagsNull != 0
						continue
					}
					if known {
						switch held.Present() {
						case ir.Number, ir.Boolean, ir.String, ir.Closure, ir.UndefinedRepresentation:
							continue
						}
					}
					return nil, lowering.notYet(
						node,
						"a narrowed union member whose object tag cannot be checked with typeof; keep differently held object kinds in separately typed variables",
					)
				}
			}
			builder := lowering.libraryArrayBuilder([]ir.Expression{read})
			held := builder.read(builder.parameters[0])
			matches := ir.Expression(ir.Binary{
				Operator: ir.Equal,
				Left:     ir.TypeOf{Value: held},
				Right:    ir.StringConstant{Index: lowering.constant(name)},
			})
			if narrowed == ir.Array {
				matches = ir.ArrayIsArray{Value: held}
			}
			if excludesArray {
				matches = ir.Binary{
					Operator: ir.And,
					Left:     matches,
					Right:    ir.Unary{Operator: ir.Not, Operand: ir.ArrayIsArray{Value: held}},
				}
			}
			if nullable {
				// typeof says object for null too.
				matches = ir.Binary{
					Operator: ir.And,
					Left:     matches,
					Right:    ir.Unary{Operator: ir.Not, Operand: ir.IsNull{Value: held}},
				}
			}
			if lowering.includesUndefined(lowering.checker.GetTypeAtLocation(node)) {
				matches = ir.Binary{Operator: ir.Or, Left: matches, Right: ir.IsUndefined{Value: held}}
			}
			opened := ir.Expression(ir.Narrow{Value: held, To: narrowed})
			orNull := lowering.includesNull(lowering.checker.GetTypeAtLocation(node))
			if orNull {
				// Narrowed to a reference or null: the box's null passes, and is given as the reference's missing pointer.
				matches = ir.Binary{Operator: ir.Or, Left: matches, Right: ir.IsNull{Value: held}}
				opened = ir.Conditional{
					Condition: ir.IsNull{Value: held},
					WhenTrue:  ir.Null{Of: narrowed},
					WhenNot:   opened,
					Of:        narrowed,
				}
			}
			message := "union member where the checker narrowed it away: a call since the narrowing put it back"
			builder.body = append(builder.body, ir.If{
				Condition: ir.Unary{Operator: ir.Not, Operand: matches},
				Then:      []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}}},
			})
			read = builder.finish("narrowed_union_member", opened)
			lowering.result.Functions[builder.function].CheckedUnionNarrow = true
			if orNull {
				// The box said whether it held undefined, and a missing pointer is a null the checker allows here.
				return read, nil
			}
		}
	}
	if declared := lowering.result.Locals[local].Type; declared.IsMaybe() {
		// Where the checker has narrowed it to what it holds, it's read as that.
		if narrowed, _ := lowering.representation(
			lowering.checker.GetTypeAtLocation(node),
		); narrowed == declared.Present() && !lowering.acceptsUndefined(node) {
			read = ir.Unwrap{Value: read}
		}
	}
	return lowering.defined(node, read), nil
}
