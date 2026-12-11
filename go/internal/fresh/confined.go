package fresh

import (
	"reflect"
	"slices"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
)

// Confined reports whether the object function's allocation statement makes stays the function's own on
// every path: held only by the function's own locals and by other objects it made that stay its own, so
// nothing outside the function can reach it. The allocation statement is a Declare or an Assign of a local
// whose value is the allocation, a statement of the function's own body (or a block's in it) by its
// address there, as ConstructionWindow takes it; function is -1 for the top level.
//
// It's this package's escape walk, never a second one, run as ConstructionWindow runs it: every call
// taken as one the walk can't see into, and only the function's own statements read. The object is
// handed off, and the answer is no, where the walk says whoever is outside may hold it: handed to any
// call, the object itself or anything holding it, stored in a global or a captured variable (a closure
// that captures the local holds it), stored into anything outside or handed off, thrown, or held across
// a suspension. A return hands it off too, since the caller holds what the function returns, and so does
// returning anything that holds it. An array method on the object is a hand-off where it calls a
// function: map, filter, forEach, reduce and sort hand the callback the array as its third argument (or
// the elements, to sort's comparator), so the walk takes each as a call. Slice, push, join, length and an
// index read call nothing and hand nothing off.
//
// A view made over anything that holds the object hands it off too, since the view gives out what it holds
// as the view's type (Adamic's ruling (a) on #ga8cxre, Language's must). views are the values the program's
// views are made from (its view origins and the reads its narrowing views were made for), and every local
// one of them reads, at any depth, is a local whose every read in the walk hands off what it holds. That
// takes each view by what it's made from, whatever IR shape carries it to its use, and more than the view
// itself: a read of the same local elsewhere hands off too. A view whose value is a call's result reads
// what the call was handed, which the call has already handed off. The locals are taken by index from every
// view in the program, while the walk is one function's, so a view in another function whose local shares an
// index with one here marks it too. That only adds hand-offs, which fail closed, so keep it: narrowing it to
// this function's own views needs each view's function, and a view taken as another's would be a hole
// (Adamic's note on #ga8cxre).
//
// Anything the walk can't judge answers no: an allocation it never sees run, or a value it doesn't hold as
// the one object the statement made.
func Confined(program *ir.Program, function int, allocation *ir.Statement, views []ir.Expression) bool {
	watch := &windowWatch{
		allocation:   allocation,
		site:         -1,
		viewed:       map[int]bool{},
		facts:        map[flow.InstructionId]*windowFact{},
		entryExposed: map[flow.BlockId]bool{},
		exitExposed:  map[flow.BlockId]bool{},
		judged:       map[flow.BlockId]bool{},
	}
	for _, view := range views {
		for _, local := range localsRead(reflect.ValueOf(view)) {
			watch.viewed[local] = true
		}
	}
	proof := &freshness{
		program:   program,
		summaries: map[int]*summary{},
		origins:   map[originKey]int{},
		writes:    map[writeKey]*Write{},
		top:       true,
		window:    watch,
	}
	returned := proof.analyze(function, flow.Build(program, function))
	if watch.site < 0 {
		return false
	}
	for _, fact := range watch.facts {
		if fact.exposed {
			return false
		}
	}
	for _, exposed := range watch.entryExposed {
		if exposed {
			return false
		}
	}
	for _, exposed := range watch.exitExposed {
		if exposed {
			return false
		}
	}
	// What the function returns, and every object it made that the result reaches (summarize gathers them).
	return returned == nil || !slices.Contains(returned.origins(), watch.origin)
}

// localsRead is each local an IR value reads, at any depth, statements inside an expression's effects
// included, a local read twice named twice.
func localsRead(value reflect.Value) []int {
	var locals []int
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !value.IsNil() {
			locals = localsRead(value.Elem())
		}
	case reflect.Struct:
		if read, isRead := value.Interface().(ir.Read); isRead {
			return []int{read.Local}
		}
		for index := 0; index < value.NumField(); index++ {
			if value.Type().Field(index).IsExported() {
				locals = append(locals, localsRead(value.Field(index))...)
			}
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			locals = append(locals, localsRead(value.Index(index))...)
		}
	case reflect.Map:
		entries := value.MapRange()
		for entries.Next() {
			locals = append(locals, localsRead(entries.Value())...)
		}
	}
	return locals
}
