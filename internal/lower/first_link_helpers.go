package lower

import (
	"reflect"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

// A helper is a function lowering makes with no declaration of its own, which functionNodes never names:
// rangeFieldDispatch's range_field_read, an array builder's, a dispatcher. Its code is the code of the units that
// use it, so a first-link lowering stubs it with them and never alone (Compiler's ruling on #nxb3xh1). On tsc a
// trap of textRangeContainsPositionInclusive stubbed every function declared inside it and left its range_field_read
// helper holding the read checkViewWidenedReads had stopped at, so the pass met that read again, a Gap.
//
// A helper's owners are the unit whose lowering made it (firstLinkHelperUnits) and every unit whose code refers to
// it: a declared function's unit, a top-level statement's, or, through a helper that refers to it, that helper's
// owners, transitively. A helper is live exactly when it's reachable from a live root through the references
// helpers' code makes to helpers (firstLinkStubHelpers), and one not live is stubbed as the stub of the unit that
// made it: a cycle of helpers with no live root can't run, so a helper that refers back to itself is stubbed with
// its owners (#wavembw wall 14, Compiler's ruling). A live one keeps its code, so a pass that meets it again records
// a Gap and abandons its judgment loudly, and every run-time trap's reason stays true whatever a builder caches
// across sites. A reference no unit holds, from a statement of Main outside every top-level statement's IR or from
// the program's own tables, is a live root, which fails closed, but for a table only a judging pass reads
// (firstLinkJudgmentOnlyFields), whose copy of a unit's value never runs. A reference is any field
// functionReferenceFields names, a class's methods and a function's forwarded arguments among them. A helper no unit
// made, a whole-program pass's, has no owner and is left: its stop names no site (stopWhere), a Gap.

// firstLinkNoteHelpers notes the unit whose lowering made each helper among the functions from on. The innermost
// unit wins, since a nested body lowers, and notes, before the body holding it.
func (l *lowering) firstLinkNoteHelpers(from int, unit *ast.Node) {
	for index := from; index < len(l.result.Functions); index++ {
		if l.functionNodes[index] != nil || l.firstLinkHelperUnits[index] != nil {
			continue
		}
		if l.firstLinkHelperUnits == nil {
			l.firstLinkHelperUnits = map[int]*ast.Node{}
		}
		l.firstLinkHelperUnits[index] = unit
	}
}

// firstLinkStubHelpers stubs every helper that isn't live, as the stub of the unit that made it, and leaves every
// other. A helper is live exactly when it's reachable from a live root (#wavembw wall 14, Compiler's ruling). The
// roots: a helper whose maker isn't trapped, or which has its declaration now, a generic instance's noted while its
// declaration's body was still to lower, so no helper; a use in an untrapped declared function's body or an
// untrapped top-level statement's IR; a use in the code of a function that's neither declared nor a noted helper;
// and any use no unit holds, the program's tables (its exports and entries among them), a value stored in one, a
// function's field other than its body, or a statement of Main outside every top-level statement's IR, which stays
// live, failing closed. From a live helper, every helper its code refers to is live, by every kind of use
// firstLinkHelperUses finds, a call, a closure made of it, a bound method's factory, a closure call's direct code,
// a class's method, never by calls alone. A cycle of helpers no root reaches can't run, so it's stubbed: a helper that calls itself,
// as tsc's to_string_hint does, whose every caller is trapped, where weighing it live kept its code and a pass met
// its stop again inside trapped units, an Echo (J-14hwcqk).
func (l *lowering) firstLinkStubHelpers() {
	pending := false
	for index, unit := range l.firstLinkHelperUnits {
		if _, trapped := l.firstLinkTrappedAt(unit); trapped && l.functionNodes[index] == nil && !firstLinkStubBody(l.result.Functions[index].Body) {
			pending = true
		}
	}
	if !pending {
		return
	}
	uses := l.firstLinkHelperUses()
	live := map[int]bool{}
	var reached []int
	reach := func(index int) {
		if !live[index] {
			live[index] = true
			reached = append(reached, index)
		}
	}
	// refersTo is, for each noted helper, the helpers its code refers to: the edges liveness runs through.
	refersTo := map[int][]int{}
	for index, unit := range l.firstLinkHelperUnits {
		if _, trapped := l.firstLinkTrappedAt(unit); !trapped || l.functionNodes[index] != nil {
			reach(index)
		}
		for _, use := range uses[index] {
			switch {
			case use.function >= 0 && l.functionNodes[use.function] != nil:
				if _, trapped := l.firstLinkTrappedAt(l.functionNodes[use.function]); !trapped {
					reach(index)
				}
			case use.function >= 0:
				if _, helper := l.firstLinkHelperUnits[use.function]; !helper {
					reach(index)
					continue
				}
				refersTo[use.function] = append(refersTo[use.function], index)
			case use.statement != nil:
				if _, trapped := l.firstLinkTrappedAt(use.statement); !trapped {
					reach(index)
				}
			default:
				reach(index)
			}
		}
	}
	for len(reached) > 0 {
		index := reached[len(reached)-1]
		reached = reached[:len(reached)-1]
		for _, referred := range refersTo[index] {
			reach(referred)
		}
	}
	for index, unit := range l.firstLinkHelperUnits {
		if !live[index] {
			stub, _ := l.firstLinkTrappedAt(unit)
			l.result.Functions[index].Body = []ir.Statement{stub}
		}
	}
}

// firstLinkHelperUse is where a helper is referred to: from a function's body, from a top-level statement's IR in
// Main, or, with neither, from somewhere no unit holds.
type firstLinkHelperUse struct {
	function  int
	statement *ast.Node
}

// firstLinkHelperUses is every reference to each noted helper: from each function's body, from each statement of
// Main by the top-level statement whose IR holds it, and from the program's tables, which no unit holds, Locals among
// them: a local's Function is the function declaring it, which functionReferenceFields doesn't count, but its
// NestedFunction and ConstantClosure name a function, and a use found there lies in no unit, a root, failing closed.
// Every table firstLinkJudgmentOnlyFields names is passed over.
func (l *lowering) firstLinkHelperUses() map[int][]firstLinkHelperUse {
	uses := map[int][]firstLinkHelperUse{}
	note := func(use firstLinkHelperUse) func(int) {
		return func(function int) {
			if _, helper := l.firstLinkHelperUnits[function]; helper {
				uses[function] = append(uses[function], use)
			}
		}
	}
	statements := map[int]*ast.Node{}
	for statement := range l.firstLinkMain {
		if start, length, placed := l.firstLinkMainAt(statement); placed {
			for index := start; index < start+length; index++ {
				statements[index] = statement
			}
		}
	}
	for index, statement := range l.result.Main {
		firstLinkFunctionReferences(reflect.ValueOf(statement), "", map[uintptr]bool{}, note(firstLinkHelperUse{function: -1, statement: statements[index]}))
	}
	for index := range l.result.Functions {
		function := reflect.ValueOf(l.result.Functions[index])
		for field := 0; field < function.NumField(); field++ {
			name := function.Type().Field(field).Name
			use := firstLinkHelperUse{function: index}
			if name != "Body" {
				use.function = -1
			}
			firstLinkFunctionReferences(function.Field(field), "Function."+name, map[uintptr]bool{}, note(use))
		}
	}
	program := reflect.ValueOf(l.result).Elem()
	for field := 0; field < program.NumField(); field++ {
		name := program.Type().Field(field).Name
		if name == "Main" || name == "Functions" || firstLinkJudgmentOnlyFields[name] || !program.Type().Field(field).IsExported() {
			continue
		}
		firstLinkFunctionReferences(program.Field(field), "Program."+name, map[uintptr]bool{}, note(firstLinkHelperUse{function: -1}))
	}
	return uses
}

// firstLinkJudgmentOnlyFields are the program's tables only a judging pass reads, never a backend: each copies a value
// lowering made in some unit's code, for lowering's view passes to judge (checkViewArrays, the cast proof), and is
// never code that runs. A field no backend names is no root: the rule decides which tables are, not a pin (#wavembw
// wall 14, Compiler's ruling). A helper used there is used by that unit's code, which the walk of its body or
// statement finds; counted as a table, the copy kept a helper whose every owner was trapped live forever, its stop a
// Gap (narrowed_union_member and cast_array_arm on tsc, J-sv2176c). TestFirstLinkJudgmentOnlyFieldsNoBackendReads
// holds each to a field internal/native, internal/javascript, internal/flow and internal/worker never name, so a
// field a backend starts to read leaves this list and is a table again.
var firstLinkJudgmentOnlyFields = map[string]bool{"ViewArrayUses": true, "ViewArrayCasts": true, "ViewOrigins": true}

// firstLinkFunctionReferences notes every function index value holds in a field functionReferenceFields names, at
// its offset, key being the type and name of the field holding value ("Call.Function"), or "" for none. seen keeps a
// pointer cyclic in the IR from being walked twice in one walk; each body and table is walked with its own, so a
// pointer two of them share is noted for each.
func firstLinkFunctionReferences(value reflect.Value, key string, seen map[uintptr]bool, note func(int)) {
	switch value.Kind() {
	case reflect.Interface:
		if !value.IsNil() {
			firstLinkFunctionReferences(value.Elem(), key, seen, note)
		}
	case reflect.Pointer:
		if value.IsNil() || seen[value.Pointer()] {
			return
		}
		seen[value.Pointer()] = true
		firstLinkFunctionReferences(value.Elem(), key, seen, note)
	case reflect.Struct:
		for index := 0; index < value.NumField(); index++ {
			if value.Type().Field(index).IsExported() {
				firstLinkFunctionReferences(value.Field(index), value.Type().Name()+"."+value.Type().Field(index).Name, seen, note)
			}
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			firstLinkFunctionReferences(value.Index(index), key, seen, note)
		}
	case reflect.Map:
		entries := value.MapRange()
		for entries.Next() {
			firstLinkFunctionReferences(entries.Key(), key, seen, note)
			firstLinkFunctionReferences(entries.Value(), key, seen, note)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if offset, names := functionReferenceFields[key]; names && value.Int()-int64(offset) >= 0 {
			note(int(value.Int()) - offset)
		}
	}
}

// firstLinkHelperOwnerWheres is where each live owner of a helper lies, in a first-link lowering: the unit whose
// lowering made it, then the unit of every use of it, and through a helper that uses it, that helper's owners,
// transitively, each owner once and each trapped one left out. A use firstLinkHelperUses finds is a call, a closure
// made of it, which passes, stores or returns its value, a bound method's factory and a closure call's direct code,
// in a function's body or a top-level statement's IR. Placed is false when some use lies in no unit: the program's
// tables, a function's field other than its body, or a helper no unit made. Then no owner list is whole, and the stop
// is unplaced, a Gap, never placed at a part of its owners.
func (l *lowering) firstLinkHelperOwnerWheres(helper int) (wheres []string, placed bool) {
	uses := l.firstLinkHelperUses()
	seen := map[int]bool{}
	var owners []*ast.Node
	var visit func(int) bool
	visit = func(index int) bool {
		if seen[index] {
			return true
		}
		seen[index] = true
		maker := l.firstLinkHelperUnits[index]
		if maker == nil {
			return false
		}
		owners = append(owners, maker)
		for _, use := range uses[index] {
			switch {
			case use.function >= 0 && l.functionNodes[use.function] != nil:
				owners = append(owners, l.functionNodes[use.function])
			case use.function >= 0:
				if !visit(use.function) {
					return false
				}
			case use.statement != nil:
				owners = append(owners, use.statement)
			default:
				return false
			}
		}
		return true
	}
	if !visit(helper) {
		return nil, false
	}
	named := map[string]bool{}
	for _, owner := range owners {
		if _, trapped := l.firstLinkTrappedAt(owner); trapped {
			continue
		}
		if where := l.program.Where(owner); !named[where] {
			named[where] = true
			wheres = append(wheres, where)
		}
	}
	return wheres, true
}
