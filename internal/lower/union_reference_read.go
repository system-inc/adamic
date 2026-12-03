package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// mapSentinelSite and setSentinelSite are the sites checkUnionReferenceReads' graph gives a Map and
// a Set where each is made, apart from every allocation site.
const (
	mapSentinelSite = -1
	setSentinelSite = -2
)

type unionReferenceRead struct {
	node     *ast.Node
	receiver ir.Read
	name     string
	message  string
	byKind   map[int]ir.Type
	set      bool
}

func (l *lowering) lowerUnionReferenceRead(
	node *ast.Node,
	object ir.Expression,
	name, differs string,
) (ir.Expression, error) {
	message := "a field read through a union whose members store ." +
		name +
		" in different representations (" +
		differs +
		")"
	if l.questionDot(node) {
		return nil, l.notYet(node, message)
	}
	receiver := l.checker.GetNonNullableType(
		l.concrete(l.checker.GetTypeAtLocation(node.AsPropertyAccessExpression().Expression)),
	)
	kinds := []int{}
	seen := map[ir.Type]bool{}
	byKind := map[int]ir.Type{}
	var set bool
	for _, member := range receiver.Types() {
		property := l.checker.GetPropertyOfType(member, name)
		if property == nil || accessorSymbol(property) {
			return nil, l.notYet(node, message)
		}
		declared := l.concrete(l.checker.GetTypeOfSymbol(property))
		stored, known := l.representation(declared)
		if !known {
			return nil, l.notYet(node, message)
		}
		memberName := l.checker.TypeToString(member)
		if !stored.IsReference() {
			return nil, l.notYet(node, message+": "+memberName+" stores a non-reference field")
		}
		if property.Flags&ast.SymbolFlagsOptional != 0 || l.includesUndefined(declared) || l.includesNull(declared) {
			return nil, l.notYet(node, message+": "+memberName+" stores a nullable reference")
		}
		if stored == ir.Map {
			isSet := l.isLibraryType(declared, "Set", "ReadonlySet")
			if seen[stored] && set != isSet {
				return nil, l.notYet(node, message)
			}
			set = isSet
		}
		if seen[stored] {
			continue
		}
		seen[stored] = true
		kind, kindName, supported := unionReferenceKind(stored)
		if !supported {
			return nil, l.notYet(node, message+": no checked heap-kind branch for "+memberName)
		}
		if _, shared := byKind[kind]; shared {
			return nil, l.notYet(node, message+": distinct representations share heap kind "+kindName)
		}
		byKind[kind] = stored
		kinds = append(kinds, kind)
	}
	for _, stored := range byKind {
		if stored.IsTypedArray() {
			return nil, l.notYet(node, message+": no checked heap-kind branch for a typed-array reference")
		}
	}
	result, typeOfError := l.typeOf(node)
	if typeOfError != nil || !result.IsReference() || len(kinds) < 2 {
		return nil, l.notYet(node, message)
	}

	observed := l.concrete(l.checker.GetTypeAtLocation(node))
	kinds = l.unionReferenceResultKinds(observed, byKind)
	if len(kinds) == 0 {
		return nil, l.notYet(node, message)
	}

	// Hold both the receiver and the slot once. For reference arms the slot already
	// holds the Union's heap pointer. The kind guard precedes any typed return.
	b := l.libraryArrayBuilder([]ir.Expression{object})
	held := b.read(b.parameters[0]).(ir.Read)
	value := b.read(
		b.declare("reference", ir.Property{Object: held, Name: name, Of: ir.Union, Readiness: sourceExpression(node)}),
	)
	kind := b.read(b.declare("kind", ir.UnknownKind{Value: value}))
	var matches ir.Expression
	for _, allowed := range kinds {
		test := ir.Binary{Operator: ir.Equal, Left: kind, Right: ir.NumberConstant{Value: float64(allowed)}}
		if matches == nil {
			matches = test
		} else {
			matches = ir.Logical{Left: matches, Right: test, Of: ir.Boolean, KeepTruthy: true}
		}
	}
	expression := recordReadExpression(node)
	expected := l.checker.TypeToString(observed)
	found := ir.Conditional{
		Condition: ir.IsNull{Value: value},
		WhenTrue:  ir.StringConstant{Index: l.constant("null")},
		WhenNot:   ir.TypeOf{Value: value},
		Of:        ir.String,
	}
	failure := ir.Concat{Parts: []ir.Expression{
		ir.StringConstant{Index: l.constant(
			"field read failed: " + expression + " is not a " + expected + "; expected " + expected + ", found ",
		)},
		found,
	}}
	b.body = append(b.body, ir.If{Condition: ir.Unary{Operator: ir.Not, Operand: matches}, Then: []ir.Statement{
		ir.Panic{Message: failure},
	}})
	l.unionReferenceReads = append(
		l.unionReferenceReads,
		unionReferenceRead{node: node, receiver: held, name: name, message: message, byKind: byKind, set: set},
	)
	if result != ir.Union {
		value = ir.Narrow{Value: value, To: result}
	}
	return b.finish("checked_union_reference_field", value), nil
}

// The field's declared storage decides whether a pointer can be loaded.
// The type of this particular read decides which loaded kinds may pass.
func (l *lowering) unionReferenceResultKinds(observed *checker.Type, declared map[int]ir.Type) []int {
	observed = l.concrete(observed)
	members := []*checker.Type{observed}
	if observed.Flags()&checker.TypeFlagsUnion != 0 {
		members = observed.Types()
	}
	kinds := []int{}
	seen := map[int]bool{}
	for _, member := range members {
		if l.includesUndefined(member) || l.includesNull(member) {
			return nil
		}
		of, known := l.representation(member)
		kind, _, supported := unionReferenceKind(of)
		if !known || !supported || declared[kind] != of {
			return nil
		}
		if !seen[kind] {
			seen[kind] = true
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// unionReferenceKind is the heap kind a checked read tests for each representation it admits.
// A closure isn't one: an object literal's method member is stored as a Closure too, and native
// read it back through the union with a null environment (Language's must on #bjv781r, measured
// as J-2s53swt), so a member holding a function keeps the NotYet until a method member read as a
// value is proven (#e9e3v2c).
func unionReferenceKind(of ir.Type) (int, string, bool) {
	switch of {
	case ir.String:
		return ir.UnknownString, "string", true
	case ir.Map:
		return ir.UnknownCollection, "map", true
	}
	if of.IsTypedArray() {
		return ir.UnknownTypedArray, "typed_array", true
	}
	return 0, "", false
}

func (l *lowering) checkUnionReferenceReads() error {
	if len(l.unionReferenceReads) == 0 {
		return nil
	}
	numbered := *l.result
	numbered.Functions = append([]ir.Function(nil), l.result.Functions...)
	assignAllocationSites(&numbered)
	graph := l.flowGraph(&numbered)
	// These sentinel sources distinguish collections that share the Map IR type
	// and native heap kind. The shared flow follows their aliases and calls. They
	// are negative because assignAllocationSites numbers real allocations from 1,
	// and a receiver's reach on this same graph must never meet one.
	graph.entry = func(value ir.Expression) int {
		switch value.(type) {
		case ir.MapNew:
			return mapSentinelSite
		case ir.SetNew:
			return setSentinelSite
		}
		return 0
	}
	for _, read := range l.unionReferenceReads {
		if l.firstLinkSkips(read.node) {
			continue
		}
		reach := graph.ReachingAllocations(read.receiver)
		if reach.Unknown {
			return l.notYet(read.node, read.message)
		}
		for _, site := range reach.Sites {
			literal, known := graph.projectionIndex().records[site]
			if !known || literal.Class != 0 || literal.Record || literal.Tuple || literal.Spread != nil {
				return l.notYet(read.node, read.message)
			}
			reference := false
			for _, field := range literal.Fields {
				if field.Name == read.name &&
					!field.Absent &&
					!field.Uninitialized &&
					!field.Unset &&
					field.Value.Type().IsReference() {
					reference = read.acceptsStorage(graph, field.Value)
				}
			}
			if !reference {
				return l.notYet(read.node, read.message)
			}
		}
	}
	return nil
}

// acceptsStorage judges the allocation's field, not the type a cast gives the
// receiver. Map and Set additionally need a closed producer proof.
//
// It judges the literal's initial value and never a later write, on purpose: a slot's
// representation is fixed by its literal's layout, and every write through a wider type goes
// through a checked view, so a later write can't leave another representation in the slot
// (Lower's read on #bjv781r).
func (read unionReferenceRead) acceptsStorage(graph *allocationFlowGraph, value ir.Expression) bool {
	stored := value.Type()
	kind, _, known := unionReferenceKind(stored)
	if !known || read.byKind[kind] != stored {
		return false
	}
	if stored != ir.Map {
		return true
	}
	reach := graph.ReachingAllocations(value)
	want := mapSentinelSite
	if read.set {
		want = setSentinelSite
	}
	return !reach.Unknown && len(reach.Sites) == 1 && reach.Sites[0] == want
}
