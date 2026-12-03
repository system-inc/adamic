package lower

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

func accessorMember(node *ast.Node) bool {
	return node.Kind == ast.KindGetAccessor || node.Kind == ast.KindSetAccessor
}
func classFunction(node *ast.Node) bool {
	return node.Kind == ast.KindMethodDeclaration || accessorMember(node)
}
func (lowering *lowering) methodKey(node *ast.Node, class int) string {
	if node.Name().Kind == ast.KindComputedPropertyName {
		return iteratorSlot
	}
	name := lowering.memberKey(node.Name(), class)
	if node.Kind == ast.KindGetAccessor {
		return "$get:" + name
	}
	if node.Kind == ast.KindSetAccessor {
		return "$set:" + name
	}
	return name
}

func (lowering *lowering) registerAccessor(class int, node *ast.Node, function int) {
	name := lowering.memberKey(node.Name(), class)
	metadata := &lowering.result.Classes[class-1]
	index := -1
	for accessorIndex, accessor := range metadata.Accessors {
		if accessor.Name == name {
			index = accessorIndex
		}
	}
	if index < 0 {
		index = len(metadata.Accessors)
		metadata.Accessors = append(metadata.Accessors, ir.Accessor{Name: name, Getter: -1, Setter: -1})
	}
	if node.Kind == ast.KindGetAccessor {
		metadata.Accessors[index].Getter = function
		if lowering.getterDeclarations == nil {
			lowering.getterDeclarations = map[int]*ast.Node{}
		}
		lowering.getterDeclarations[function] = node
	} else {
		metadata.Accessors[index].Setter = function
	}
}

func (lowering *lowering) superAccessor(target *ast.Node, valueNode *ast.Node) (ir.Expression, bool, error) {
	receiver := ast.SkipParentheses(target.AsPropertyAccessExpression().Expression)
	if receiver.Kind != ast.KindSuperKeyword {
		return nil, false, nil
	}
	if lowering.instance == nil || lowering.instance.base == nil {
		return nil, true, lowering.notYet(target, "super outside a derived accessor or method")
	}
	if useOfThisError := lowering.useOfThis(receiver); useOfThisError != nil {
		return nil, true, useOfThisError
	}
	prefix := "$get:"
	if valueNode != nil {
		prefix = "$set:"
	}
	index, exists := lowering.instance.base.methods[prefix+lowering.fieldName(target.Name())]
	if !exists {
		if lowering.instance.static {
			symbol := lowering.checker.GetSymbolAtLocation(target.Name())
			if symbol != nil &&
				len(symbol.Declarations) > 0 &&
				symbol.Declarations[0].Kind == ast.KindPropertyDeclaration {
				of, typeOfSymbolError := lowering.typeOfSymbol(target, symbol)
				if typeOfSymbolError != nil {
					return nil, true, typeOfSymbolError
				}
				if valueNode == nil {
					parent := lowering.staticBase(lowering.classNode.Parent)
					return ir.Property{
						Object: ir.Read{
							Local:   lowering.staticGlobals[lowering.symbol(parent.Name())],
							Of:      ir.Object,
							Checked: true,
						},
						Name: lowering.fieldName(target.Name()),
						Of:   of,
					}, true, nil
				}
				value, expressionError := lowering.expression(valueNode)
				if expressionError != nil {
					return nil, true, expressionError
				}
				index := len(lowering.result.Functions)
				self := len(lowering.result.Locals)
				lowering.result.Locals = append(
					lowering.result.Locals,
					ir.Local{Name: "this", Type: ir.Object, Function: index},
					ir.Local{Name: "value", Type: of, Function: index},
				)
				lowering.result.Functions = append(lowering.result.Functions, ir.Function{
					Name:       "super_static_set",
					Parameters: []int{self, self + 1},
					Body: []ir.Statement{ir.SetProperty{
						Object:  ir.Read{Local: self, Of: ir.Object},
						Name:    lowering.fieldName(target.Name()),
						Value:   ir.Read{Local: self + 1, Of: of},
						Nullish: lowering.fieldNullish(valueNode, fit(value, of)),
						Site:    lowering.staticWriteSite(target),
					}},
				})
				return ir.Call{
					Function:  index,
					Arguments: []ir.Expression{ir.Read{Local: lowering.this, Of: ir.Object}, fit(value, of)},
				}, true, nil
			}
		}
		return nil, true, lowering.notYet(target, "super of a member without the requested accessor")
	}
	arguments := []ir.Expression{ir.Read{Local: lowering.this, Of: ir.Object}}
	if valueNode != nil {
		value, expressionError := lowering.expression(valueNode)
		if expressionError != nil {
			return nil, true, expressionError
		}
		value = fit(value, lowering.result.Locals[lowering.result.Functions[index].Parameters[1]].Type)
		arguments = append(arguments, value)
	}
	return ir.Call{Function: index, Arguments: arguments, Returns: lowering.result.Functions[index].Returns}, true, nil
}

// Literal accessors are closures with an explicit receiver. The receiver is never captured by the
// accessor itself, so storing the closure in its object introduces no implicit self-cycle.
func (lowering *lowering) literalAccessor(owner, declaration *ast.Node) (ir.Expression, int, error) {
	index := len(lowering.result.Functions)
	lowering.result.Functions = append(lowering.result.Functions, ir.Function{Name: "accessor", Closure: true})
	self := len(lowering.result.Locals)
	lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: "this", Type: ir.Object, Function: index})
	lowering.noteLocal(self, lowering.concrete(lowering.checker.GetTypeAtLocation(owner)), owner)
	lowering.accessorCaptures = append(
		lowering.accessorCaptures,
		accessorCapture{holder: lowering.concrete(lowering.checker.GetTypeAtLocation(owner)), function: index},
	)
	outerInstance, outerUnset := lowering.instance, lowering.unsetUntil
	lowering.instance, lowering.unsetUntil = nil, 0
	lowering.closures = append(lowering.closures, index)
	lowerFunctionError := lowering.lowerFunction(index, declaration, self)
	lowering.closures = lowering.closures[:len(lowering.closures)-1]
	lowering.instance, lowering.unsetUntil = outerInstance, outerUnset
	if lowerFunctionError != nil {
		return nil, 0, lowerFunctionError
	}
	return ir.MakeClosure{Function: index}, index, nil
}

type accessorCapture struct {
	holder   *checker.Type
	function int
}

func (lowering *lowering) accessorLiteral(node *ast.Node) (ir.Expression, bool, error) {
	properties := node.AsObjectLiteralExpression().Properties.Nodes
	found := false
	for _, property := range properties {
		found = found || accessorMember(property)
	}
	if !found {
		return nil, false, nil
	}
	class := len(lowering.result.Classes) + 1
	lowering.result.Classes = append(
		lowering.result.Classes,
		ir.Class{Source: lowering.sourceIdentity(node), Name: "literal_accessors", Constructor: -1, Literal: true},
	)
	lowering.classHolder(class, lowering.concrete(lowering.checker.GetTypeAtLocation(node)))
	literal := ir.ObjectLiteral{Class: class}
	keys := map[string]bool{}
	for _, property := range properties {
		if property.Kind == ast.KindSpreadAssignment {
			return nil, true, lowering.notYet(property, "an accessor literal with a spread")
		}
		name := property.Name()
		if name == nil || (!ast.IsIdentifier(name) && name.Kind != ast.KindStringLiteral) {
			return nil, true, lowering.notYet(property, "a computed accessor literal name")
		}
		if strings.HasPrefix(name.Text(), "#accessor:") {
			return nil, true, lowering.notYet(
				name,
				"an accessor literal property name reserved for closure storage; rename the property",
			)
		}
		var value ir.Expression
		var valueError error
		if accessorMember(property) {
			var function int
			var literalAccessorError error
			value, function, literalAccessorError = lowering.literalAccessor(node, property)
			if literalAccessorError != nil {
				return nil, true, literalAccessorError
			}
			lowering.registerAccessor(class, property, function)
			storage := fmt.Sprintf("#accessor:%d", function)
			literal.Fields = append(literal.Fields, ir.Field{Name: storage, Value: value, Private: true})
			if !keys[name.Text()] {
				of, typeOfError := lowering.typeOf(name)
				if typeOfError != nil || slotless(of) {
					return nil, true, lowering.notYet(property, "an accessor without a native property representation")
				}
				lowering.result.Classes[class-1].PublicFields = append(
					lowering.result.Classes[class-1].PublicFields,
					ir.Field{Name: name.Text(), Value: zeroValue(of)},
				)
				keys[name.Text()] = true
			}
			continue
		}
		switch property.Kind {
		case ast.KindPropertyAssignment:
			value, valueError = lowering.expression(property.AsPropertyAssignment().Initializer)
		case ast.KindShorthandPropertyAssignment:
			value, valueError = lowering.shorthand(property)
		default:
			return nil, true, lowering.notYet(property, "a non-accessor method in an accessor literal")
		}
		if valueError != nil {
			return nil, true, valueError
		}
		if of := lowering.declaredField(node, name.Text()); of != 0 {
			value = fit(value, of)
		}
		if slotless(value.Type()) {
			return nil, true, lowering.notYet(property, "an accessor literal's field without a native slot")
		}
		field := ir.Field{Name: name.Text(), Value: value, Nullish: lowering.fieldNullish(property, value)}
		literal.Fields = append(literal.Fields, field)
		if !keys[name.Text()] {
			lowering.result.Classes[class-1].PublicFields = append(lowering.result.Classes[class-1].PublicFields, field)
			keys[name.Text()] = true
		}
	}
	lowering.result.Classes[class-1].Fields = literal.Fields
	return literal, true, nil
}

// accessorReach is which allocations own an accessor of each name, judged per allocation over every
// module by the may-flow graph the lazy view rule reads (view_lazy.go), never by the name alone
// (Compiler and Lower, Nov 1, #c7w6j0y). It numbers the allocation sites of a copy of the program,
// so the real program's are still graphFlows' to number (cycles.go).
type accessorReach struct {
	graph  *allocationFlowGraph
	owners map[int]map[string]bool
}

func (lowering *lowering) newAccessorReach(program *ir.Program) *accessorReach {
	numbered := *program
	numbered.Functions = append([]ir.Function(nil), program.Functions...)
	assignAllocationSites(&numbered)
	reach := &accessorReach{graph: lowering.flowGraph(&numbered), owners: map[int]map[string]bool{}}
	own := func(node any) bool {
		literal, isLiteral := node.(ir.ObjectLiteral)
		if !isLiteral || literal.Class == 0 || len(literal.GraphTypes) == 0 {
			return true
		}
		site := literal.GraphTypes[len(literal.GraphTypes)-1]
		// An object owns its class's accessors and every base's, as adamic_accessor_find finds them.
		for class := literal.Class; class != 0; class = program.Classes[class-1].Base {
			for _, accessor := range program.Classes[class-1].Accessors {
				if reach.owners[site] == nil {
					reach.owners[site] = map[string]bool{}
				}
				reach.owners[site][accessor.Name] = true
			}
		}
		return true
	}
	walk(numbered.Main, own)
	for _, function := range numbered.Functions {
		walk(function.Body, own)
	}
	return reach
}

// owner is whether one of the allocations owns an accessor named name. Unknown reach counts as
// reaching one, so it fails closed.
func (reach *accessorReach) owner(allocations ir.AllocationSet, name string) bool {
	if allocations.Unknown {
		return true
	}
	for _, site := range allocations.Sites {
		if reach.owners[site][name] {
			return true
		}
	}
	return false
}

// contractGetters is a view's origin with every getter in the program named as one of its contract's
// fields. A field read of an object a getter owns reads the getter's slot, never its value, so the
// view is refused when an allocation owning one of them can reach the origin, through the fields its
// contract checks too, or when the reach is unknown (Compiler and Lower, Nov 1, #c7w6j0y). Judged
// once lowering is done, since what reaches the origin is the whole program's to say. A getter no
// class or accessor literal owns (an interface's) is on no allocation, so no reach brings it.
type contractGetters struct {
	origin  ir.Expression
	getters []*ast.Node
}

func (lowering *lowering) refuseReachedContractGetters(reach *accessorReach, owned map[string]bool) error {
	for _, contract := range lowering.contractGetters {
		viewed, unknown := reach.graph.viewedFrom([]ir.Expression{contract.origin}, true)
		for _, getter := range contract.getters {
			name, _ := memberKeyText(getter) // Each getter here was collected by its name.
			if !owned[name] {
				continue
			}
			reached := unknown
			for site := range viewed {
				reached = reached || reach.owners[site][name]
			}
			if reached {
				return lowering.notYet(getter, "a getter in a checked field contract")
			}
		}
	}
	return nil
}

// Property reads and writes become dispatch functions only where their receiver can reach an
// allocation owning an accessor of that name, or its reach is unknown (accessorReach). A structural
// view still invokes the actual descriptor; plain fields keep their load and their view.
func (lowering *lowering) finishAccessors() error {
	names := map[string]bool{}
	for _, class := range lowering.result.Classes {
		for _, accessor := range class.Accessors {
			names[accessor.Name] = true
		}
	}
	if len(names) == 0 {
		return nil
	}
	reach := lowering.newAccessorReach(lowering.result)
	if refuseReachedCallbackReadsError := lowering.refuseReachedCallbackReads(
		reach,
		names,
	); refuseReachedCallbackReadsError != nil {
		return refuseReachedCallbackReadsError
	}
	if refuseReachedContractGettersError := lowering.refuseReachedContractGetters(
		reach,
		names,
	); refuseReachedContractGettersError != nil {
		return refuseReachedContractGettersError
	}
	// Road B's whole-contract reads, by name (refuseOverloadGuardedGetters, Adamic's getter condition).
	if refuseOverloadGuardedGettersError := lowering.refuseOverloadGuardedGetters(
		names,
	); refuseOverloadGuardedGettersError != nil {
		return refuseOverloadGuardedGettersError
	}
	groups := map[string][]int{}
	for _, class := range lowering.result.Classes {
		for _, accessor := range class.Accessors {
			if accessor.Getter >= 0 {
				groups["get:"+accessor.Name] = append(groups["get:"+accessor.Name], accessor.Getter)
			}
			if accessor.Setter >= 0 {
				groups["set:"+accessor.Name] = append(groups["set:"+accessor.Name], accessor.Setter)
			}
		}
	}
	dispatchers := map[string]int{}
	var failure error
	copied, spreadCopiedGettersError := lowering.spreadCopiedGetters()
	if spreadCopiedGettersError != nil {
		return spreadCopiedGettersError
	}
	// A dispatcher's fallback, for an object that owns no accessor of the name, is the read or write it
	// replaced, with only its receiver (and the written value) taken from the dispatcher's parameters, so
	// every flag lowering put on it holds there too: Absent's optional own field, Readiness, Class, Method,
	// NotRecord, a write's Record, Define, Unset and Nullish. Rebuilt bare, a presence read of an absent
	// optional field ran off a plain literal's allocation (#4gpbn7w), as a write's dropped Nullish had
	// printed the wrong JSON (#ckxcnr6). The key is that whole template, so two reads or writes that
	// differ in any flag never share a dispatcher.
	dispatch := func(name string, of ir.Type, setter bool, site int, read ir.Property, write ir.SetProperty) int {
		kind := "get:"
		if setter {
			kind = "set:"
		}
		read.Object = nil
		write.Object, write.Value = nil, nil
		// A checked view read never reaches a dispatcher (the not yet at the read stops every read whose
		// View is set), so the
		// template's view fields say nothing here, and ViewWhere names the source's path: the
		// emitter names a helper from its whole body (functionKey), so a path in the fallback made the
		// dispatcher's C differ by the directory it was lowered from (#4gpbn7w's red on
		// TestNativeAgreementLeanBuildIsBuildsBytes).
		read.ViewContract, read.ViewTypeID, read.ViewReceiverTypeID, read.ViewWhere, read.ViewOrdinary = 0, 0, 0, "", false
		read.View, read.ViewType, read.ViewAllowed = "", "", nil
		write.ViewReceiverTypeID = 0
		key := fmt.Sprintf("%s%s:%d:%d:%#v:%#v", kind, name, of, site, read, write)
		if index, exists := dispatchers[key]; exists {
			return index
		}
		// A dispatcher that can't be made stops at the write that asked for it, when lowering
		// recorded one; a read has no site, so it names the file.
		where := lowering.writeSiteWhere(site)
		for _, class := range lowering.result.Classes {
			for _, accessor := range class.Accessors {
				if accessor.Name == name && ((setter && accessor.Setter < 0) || (!setter && accessor.Getter < 0)) {
					failure = &NotYet{
						Where: where,
						What:  "a property name shared with a descriptor missing the requested getter or setter",
					}
					return 0
				}
			}
		}
		targets := groups[kind+name]
		if len(targets) == 0 {
			failure = &NotYet{Where: where, What: "reading a setter-only property or writing a getter-only property"}
			return 0
		}
		getterType := of
		if read.MethodTruthiness {
			getterType = ir.Closure
		}
		for _, target := range targets {
			actual := lowering.result.Functions[target].Returns
			if setter {
				actual = lowering.result.Locals[lowering.result.Functions[target].Parameters[1]].Type
			}
			if actual != getterType {
				failure = &NotYet{Where: where, What: "accessors sharing a name with different native representations"}
				return 0
			}
		}
		index := len(lowering.result.Functions)
		dispatchers[key] = index
		function := ir.Function{Name: "property_" + kind + name, Returns: of}
		self := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "object", Type: ir.Object, Function: index},
		)
		function.Parameters = []int{self}
		object := ir.Read{Local: self, Of: ir.Object}
		call := ir.Call{
			Function:  targets[0],
			Arguments: []ir.Expression{object},
			Returns:   getterType,
			Virtual:   -1,
			Accessor:  name,
		}
		lowering.result.MethodTargets[targets[0]] = targets
		if setter {
			function.Returns, call.Returns, call.Setter = 0, 0, true
			incoming := len(lowering.result.Locals)
			lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: "value", Type: of, Function: index})
			function.Parameters = append(function.Parameters, incoming)
			value := ir.Read{Local: incoming, Of: of}
			call.Arguments = append(call.Arguments, value)
			fallback := write
			fallback.Object, fallback.Value = object, value
			function.Body = []ir.Statement{ir.If{
				Condition: ir.HasAccessor{Object: object, Name: name},
				Then:      []ir.Statement{ir.Evaluate{Value: call}},
				Else:      []ir.Statement{fallback},
			}}
		} else {
			fallback := read
			fallback.Object = object
			var got ir.Expression = call
			if read.MethodTruthiness {
				got = ir.Truthy{Value: got}
			}
			function.Body = []ir.Statement{ir.If{
				Condition: ir.HasAccessor{Object: object, Name: name},
				Then:      []ir.Statement{ir.Return{Value: got}},
			}, ir.Return{Value: fallback}}
		}
		lowering.result.Functions = append(lowering.result.Functions, function)
		return index
	}
	var transform func(reflect.Value) reflect.Value
	transform = func(value reflect.Value) reflect.Value {
		if !value.IsValid() {
			return value
		}
		if value.Kind() == reflect.Interface {
			if value.IsNil() {
				return value
			}
			// The receiver as lowering made it, before a read inside it became a dispatcher call
			// the flow graph has no function for.
			original := value.Elem().Interface()
			mapped := transform(value.Elem())
			node := mapped.Interface()
			switch expression := node.(type) {
			case ir.ObjectLiteral:
				if expression.Spread != nil {
					expression.NoReuse = true
					expression.SpreadGetters = lowering.spreadGetters(expression)
					// A literal that writes after its spread a name the spread may pass over as a class's prototype
					// getter is a SpreadWith one, so the write is appended as an own key where the source class's data
					// shape has no slot for it (spreadWritesPassedGetter, #vjvcnnj's write half). Like objectLiteral's
					// spreadWith, it reserves no Empty layout: the primitive makes an undefined source an empty one.
					if !expression.SpreadWith && lowering.spreadWritesPassedGetter(expression) {
						expression.SpreadWith = true
						expression.Empty = nil
					}
					// A SpreadWith literal whose source may hold an accessor adamic_object_spread_with doesn't copy as
					// Node does stops here (spreadAccessorClass), a routed one among them.
					if expression.SpreadWith {
						if class := lowering.spreadAccessorClass(expression); class != "" {
							where := lowering.result.Source
							if expression.SpreadSite > 0 && expression.SpreadSite <= len(lowering.spreadNodes) {
								where = lowering.program.Where(lowering.spreadNodes[expression.SpreadSite-1])
							}
							failure = &NotYet{Where: where, What: spreadWithAccessorStop + ", " + class + " among them"}
							return value
						}
					}
					node = expression
				}
			case ir.Property:
				originalProperty, isProperty := original.(ir.Property)
				if !isProperty {
					// Invariant: transform rebuilds a struct as its own type, so the read as lowering made it is
					// the ir.Property the switch matched.
					panic(fmt.Sprintf("an accessor rewrite matched ir.Property made from a %T", original))
				}
				// The weak helper has already resolved the storage and the descriptor.
				if expression.ResolvedWeakHeap {
					break
				}
				// A read of a getter's name from a spread's copy stops before any road below can load the
				// slot the copy doesn't have (spreadCopyRead, #7mjgxkc). A presence read the dispatcher takes
				// is judged by checkOptionalMemberPresence instead, which stops every receiver a spread may
				// have made (judgePresenceReceiver).
				presence := expression.Absent && expression.Of == ir.Closure && expression.ViewWhere != ""
				if names[expression.Name] && !(presence &&
					!expression.NotRecord &&
					reach.owner(reach.graph.ReachingAllocations(originalProperty.Object), expression.Name)) {
					if spreadCopyReadError := lowering.spreadCopyRead(
						reach,
						copied,
						originalProperty,
						expression.Name,
					); spreadCopyReadError != nil {
						failure = spreadCopyReadError
						return value
					}
				}
				// The fixed fallback is already guarded against class storage,
				// but its receiver can still be a spread copy.
				if !expression.NotRecord &&
					names[expression.Name] &&
					reach.owner(reach.graph.ReachingAllocations(originalProperty.Object), expression.Name) {
					if expression.Optional {
						failure = &NotYet{Where: lowering.result.Source, What: "an optional accessor read"}
						return value
					}
					// The dispatcher's fallback is an unchecked load, so a checked read can't go
					// through it: refuse at the read rather than drop its check (#c7w6j0y). A read
					// whose View is set but whose field CheckedField doesn't hold goes through, as on
					// main, where many lower and agree (class_features_accessors.a among them); a
					// predicate's argument.kind, the read that sets View with no receiver type, stops
					// earlier at refuseReachedContractGetters whenever a getter of its name is reached
					// (TestAPredicateCheckedKindReadWithAGetterStopsAtItsContract).
					if expression.View != "" &&
						lowering.result.CheckedField(expression.ViewReceiverTypeID, expression.Name) {
						failure = &NotYet{
							Where: expression.ViewWhere,
							What:  "a checked view read whose receiver may own an accessor of the same name",
						}
						return value
					}
					// A presence read of an optional member (#p2n17c4 shape 1) loses the ViewWhere its check finds
					// it by when the dispatcher's fallback takes it, so the note is taken here, from the read and
					// the receiver lowering made, and checkOptionalMemberPresence judges what the dispatcher does
					// with each object that may reach it.
					if expression.Absent && expression.Of == ir.Closure && expression.ViewWhere != "" {
						lowering.dispatchedPresenceReads = append(
							lowering.dispatchedPresenceReads,
							dispatchedPresenceRead{
								where: expression.ViewWhere,
								name:  expression.Name,
								receiver: presenceReachOf(
									reach.graph,
									reach.graph.ReachingAllocations(originalProperty.Object),
									reach.owners,
									expression.Name,
								),
							},
						)
					}
					// The dispatcher's fallback is the read with its view fields zeroed, so a read through a type
					// that may hold a checked view's value (#80cs7rz) would lose the weighing checkViewWidenedReads
					// gives a Property, and be read raw when the receiver owns no getter of the name: a checked
					// view's value read through HasText where a class getter also satisfies HasText died in
					// ASan on main (#3jj9dzg). The read is kept as lowering made it, receiver included, and
					// weighed there as any other.
					read := expression
					read.Object = originalProperty.Object
					lowering.dispatchedReads = append(lowering.dispatchedReads, read)
					index := dispatch(expression.Name, expression.Of, false, 0, expression, ir.SetProperty{})
					node = ir.Call{
						Function:  index,
						Arguments: []ir.Expression{expression.Object},
						Returns:   expression.Of,
					}
				}
			case ir.SetProperty:
				originalWrite, isWrite := original.(ir.SetProperty)
				if !isWrite {
					// Invariant: transform rebuilds a struct as its own type, so the write as lowering made it is
					// the ir.SetProperty the switch matched.
					panic(fmt.Sprintf("an accessor rewrite matched ir.SetProperty made from a %T", original))
				}
				// A write to an object held as an array is a NodeArray's side record, which no accessor owns: a range
				// type's write dispatch (range_fields.go) narrows to the array in one arm, and the flow graph's reach
				// through that narrow, which keeps no kind, would give it the object arm's owners and a dispatcher
				// whose HasAccessor reads an array as an object.
				if names[expression.Name] &&
					!expression.Define &&
					expression.Object.Type() != ir.Array &&
					reach.owner(reach.graph.ReachingAllocations(originalWrite.Object), expression.Name) {
					// As a read: the fallback store drops the checked write's conversion. The write is
					// located at its receiver when lowering recorded its site (fresh.go's writeSite).
					if lowering.result.CheckedField(expression.ViewReceiverTypeID, expression.Name) {
						failure = &NotYet{
							Where: lowering.writeSiteWhere(expression.Site),
							What: "a checked view write of " +
								expression.Name +
								" whose receiver may own an accessor of the same name",
						}
						return value
					}
					index := dispatch(
						expression.Name,
						expression.Value.Type(),
						true,
						expression.Site,
						ir.Property{},
						expression,
					)
					node = ir.Evaluate{Value: ir.Call{
						Function:  index,
						Arguments: []ir.Expression{expression.Object, expression.Value},
					}}
				}
			}
			result := reflect.New(value.Type()).Elem()
			result.Set(reflect.ValueOf(node))
			return result
		}
		switch value.Kind() {
		case reflect.Struct:
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.NumField(); index++ {
				result.Field(index).Set(transform(value.Field(index)))
			}
			return result
		case reflect.Slice:
			if value.IsNil() {
				return value
			}
			result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(transform(value.Index(index)))
			}
			return result
		}
		return value
	}
	// Generated fallback loads must not be rewritten into their own dispatchers.
	transformStatements := func(statements []ir.Statement) []ir.Statement {
		transformed := transform(reflect.ValueOf(statements)).Interface()
		kept, isStatements := transformed.([]ir.Statement)
		if !isStatements {
			// Invariant: transform rebuilds a slice as its own type, so a statement list comes back one.
			panic(fmt.Sprintf("an accessor rewrite made a %T of a statement list", transformed))
		}
		return kept
	}
	count := len(lowering.result.Functions)
	lowering.result.Main = transformStatements(lowering.result.Main)
	for index := 0; index < count; index++ {
		lowering.result.Functions[index].Body = transformStatements(lowering.result.Functions[index].Body)
	}
	return failure
}

func accessorSymbol(symbol *ast.Symbol) bool {
	for _, declaration := range symbol.Declarations {
		if accessorMember(declaration) {
			return true
		}
	}
	return false
}
func (lowering *lowering) hasAccessorStorage(proven *checker.Type) bool {
	for _, property := range lowering.checker.GetPropertiesOfType(lowering.concrete(proven)) {
		if accessorSymbol(property) {
			return true
		}
	}
	return false
}

// classHolder notes a class's instance type, the holder spreadGetters holds against a spread.
func (lowering *lowering) classHolder(class int, holder *checker.Type) {
	if lowering.classHolders == nil {
		lowering.classHolders = map[int]*checker.Type{}
	}
	lowering.classHolders[class] = holder
}

// spreadGetters is the getters a spread may run (ir.ObjectLiteral's SpreadGetters), read from the
// accessor registry, never from class declarations: every getter on the chain of every registered
// class, an object literal's synthetic class and a base's getters included, whose instances are
// assignable to the type the spread sees its source as, as cycles.go's accessorCaptures asks. A class
// or a spread whose type isn't known counts, so it fails closed, and a fresh data literal takes none.
// It is a getter set and never a type test of the source: a class instance whose getter satisfies a
// declared plain field is assignable to that plain type, so "the source's type has no accessor" would
// fail open (Memory's and Compiler's ruling on #qk8rztp S2c-2b). It over-approximates, since a spread
// copies own properties only and a class's getter is its prototype's, which is the safe direction.
// An object literal's holder is its own fresh type, which the checker relates with the excess-property
// check, so { get value(), label } is no { readonly label: string } though the value reaches that view by
// width: it's related by relatedShape, freshness taken off by the checker's own rule. Related raw, the
// literal's getter was left out, reuse lent a global into the call while the getter replaced it, and
// native read it freed (#z6h9s7k, z1 to z5).
func (lowering *lowering) spreadGetters(literal ir.ObjectLiteral) []int {
	if plainDataSpreadSource(literal.Spread) {
		return nil
	}
	var viewed *checker.Type
	if literal.SpreadSite > 0 && literal.SpreadSite <= len(lowering.spreadSources) {
		viewed = lowering.spreadSources[literal.SpreadSite-1]
	}
	var getters []int
	seen := map[int]bool{}
	for index := range lowering.result.Classes {
		holder := lowering.classHolders[index+1]
		if viewed != nil &&
			holder != nil &&
			!lowering.checker.IsTypeAssignableTo(lowering.relatedShape(holder), viewed) {
			continue
		}
		for class := index + 1; class != 0; class = lowering.result.Classes[class-1].Base {
			for _, accessor := range lowering.result.Classes[class-1].Accessors {
				if accessor.Getter >= 0 && !seen[accessor.Getter] {
					seen[accessor.Getter] = true
					getters = append(getters, accessor.Getter)
				}
			}
		}
	}
	return getters
}

// spreadAccessorClass is what a SpreadWith literal's source may be that adamic_object_spread_with doesn't copy as
// Node's spread does, or "" when there's none: an object literal with accessors, whose accessors are own enumerable
// keys Node's spread runs and copies, and a class instance with an accessor named as one of its public fields, which
// would put a getter on a copied name (object_spread.c's backstop). A class whose accessors are all on its prototype
// passes, the narrowing of #vjvcnnj's write half: Node's spread copies own enumerable keys only, so a prototype
// accessor is never copied, on Node or natively: a name the literal writes is the write's own key, and a read of any
// other from the copy stays #7mjgxkc's stop (spreadCopyRead, which sees through a SpreadWith literal to its source).
// It asks what spreadGetters asks, every registered class whose instances are assignable to the type the spread
// sees, all of them when that type isn't known, so it fails closed, and a fresh data literal has none.
func (lowering *lowering) spreadAccessorClass(literal ir.ObjectLiteral) string {
	if plainDataSpreadSource(literal.Spread) {
		return ""
	}
	var viewed *checker.Type
	if literal.SpreadSite > 0 && literal.SpreadSite <= len(lowering.spreadSources) {
		viewed = lowering.spreadSources[literal.SpreadSite-1]
	}
	for index := range lowering.result.Classes {
		// An object literal's holder is its own fresh type, which the checker relates with the excess-property
		// check, so { label, get size() } is no { readonly label: string } though its value reaches one by width
		// (J-5e03qs3's accessor_literal.ts). An object literal with accessors counts whatever the view, failing
		// closed.
		holder := lowering.classHolders[index+1]
		if viewed != nil &&
			holder != nil &&
			!lowering.result.Classes[index].Literal &&
			!lowering.checker.IsTypeAssignableTo(holder, viewed) {
			continue
		}
		public := map[string]bool{}
		if lowering.result.Classes[index].Literal {
			for _, field := range lowering.result.Classes[index].PublicFields {
				public[field.Name] = true
			}
		} else {
			for _, field := range lowering.result.Classes[index].Fields {
				public[field.Name] = public[field.Name] || !field.Private
			}
		}
		for class := index + 1; class != 0; class = lowering.result.Classes[class-1].Base {
			for _, accessor := range lowering.result.Classes[class-1].Accessors {
				if lowering.result.Classes[index].Literal {
					return "an object literal with accessors"
				}
				if public[accessor.Name] {
					return lowering.result.Classes[index].Name +
						", whose " +
						accessor.Name +
						" is an accessor named as a public field,"
				}
			}
		}
	}
	return ""
}

// Until spread callbacks are explicit calls in the flow graph, their exception edges must not be lost.
func (lowering *lowering) checkAccessorSpreads() error {
	setterOnly := false
	for _, class := range lowering.result.Classes {
		for _, accessor := range class.Accessors {
			setterOnly = setterOnly || (class.Literal && accessor.Getter < 0)
		}
	}
	throwing := false
	for _, class := range lowering.result.Classes {
		for _, accessor := range class.Accessors {
			if class.Literal &&
				accessor.Getter >= 0 &&
				(lowering.libraryFailure(lowering.result.Functions[accessor.Getter].Body, map[int]bool{}) != "") {
				throwing = true
			}
		}
	}
	if !throwing && !setterOnly && len(lowering.staticGlobals) == 0 {
		return nil
	}
	// The first spread, and the first whose source isn't a fresh data literal, each with where it lies, so the
	// stop names the spread it's about (stopWhere): the spread's own node, or the function or the statement of
	// Main holding it, where lowering kept no node.
	var spread *stopSite
	var staticSpread *stopSite
	check := func(function, statement int) func(node any) bool {
		return func(node any) bool {
			literal, ok := node.(ir.ObjectLiteral)
			if !ok || literal.Spread == nil {
				return true
			}
			site := stopSite{function: function, statement: statement}
			if literal.SpreadSite > 0 && literal.SpreadSite <= len(lowering.spreadNodes) {
				site.node = lowering.spreadNodes[literal.SpreadSite-1]
			}
			if spread == nil {
				spread = &site
			}
			if staticSpread == nil && !plainDataSpreadSource(literal.Spread) {
				staticSpread = &site
			}
			return true
		}
	}
	for index, statement := range lowering.result.Main {
		walk(statement, check(-1, index))
	}
	for index, function := range lowering.result.Functions {
		walk(function.Body, check(index, -1))
	}
	if staticSpread != nil && len(lowering.staticGlobals) > 0 {
		return &NotYet{
			Where: lowering.stopWhere(*staticSpread),
			What:  "spreading in a program with static constructor objects",
		}
	}
	if spread != nil && setterOnly {
		return &NotYet{
			Where: lowering.stopWhere(*spread),
			What:  "spreading a setter-only property, whose read value is undefined",
		}
	}
	if spread != nil && throwing {
		return &NotYet{Where: lowering.stopWhere(*spread), What: "spreading an accessor literal whose getter may throw"}
	}
	return nil
}

// memberKeyText is the text a member's name spells, when it spells one: an identifier, a private name,
// a string or numeric literal, or a computed name holding one (tsgo's TryGetTextOfPropertyName). A
// computed name of any other kind ([Symbol.toStringTag], [key]) spells none, and asking its node for
// text panics (#ppgk12h). Every lowering of a member so named stops ("a method with a computed name"
// in a class, "a field with a computed name", "a computed accessor literal name" in a literal), save a
// method keyed by Symbol.iterator, whose key is a symbol no string names. So a walk over the whole
// program asking whether a string names a member passes over it: no object the program builds owns it
// under any string.
func memberKeyText(node *ast.Node) (string, bool) {
	if node.Name() == nil {
		return "", false
	}
	return ast.TryGetTextOfPropertyName(node.Name())
}

// walkAccessorNames notes every name a getter in modules has, which a read by one of those names asks, since a
// getter, not an own field, may answer it. noteAccessorNames runs it, or takes a copy where a latent census run
// already walked it over the same program (accessor_names_cache.go, #hjspb3b).
func (lowering *lowering) walkAccessorNames(modules []*ast.SourceFile) {
	if counter := accessorNamesWalks.Load(); counter != nil {
		counter.Add(1)
	}
	lowering.accessorNames = map[string]bool{}
	for _, module := range modules {
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if name, named := memberKeyText(node); named && node.Kind == ast.KindGetAccessor {
				lowering.accessorNames[name] = true
			}
			return node.ForEachChild(visit)
		}
		module.AsNode().ForEachChild(visit)
	}
}

func (lowering *lowering) validateAccessorSignature(member *ast.Node, function int) error {
	signature := lowering.result.Functions[function]
	if member.Kind == ast.KindGetAccessor && (signature.Returns == 0 || signature.Returns == ir.MaybeBoolean) {
		return lowering.notYet(member, "a getter without a native adamic_value representation")
	}
	if member.Kind == ast.KindSetAccessor && lowering.result.Locals[signature.Parameters[1]].Type == ir.MaybeBoolean {
		return lowering.notYet(member, "a setter whose input needs two native words")
	}
	return nil
}

// A fresh data literal owns exactly these enumerable slots; reading a class field
// while building it does not put the class constructor descriptor in the copy.
func plainDataSpreadSource(source ir.Expression) bool {
	literal, ok := source.(ir.ObjectLiteral)
	return ok && literal.Class == 0 && literal.Spread == nil && !literal.Record
}
