package fresh

import (
	"slices"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
)

// An object's layout holds a slot for an optional field its factory writes, on any path, inside the
// construction window: from the allocation until the object first escapes (Adamic's ruling on #w8nanzw,
// Adamic.md#shapes.factory-unwritten-fields applied). The window is this package's escape walk, never a second one: the
// object escapes where the walk says whoever is outside may hold it, stored in a global or a captured
// variable, into anything escaped, thrown, or handed to a call. A function leaving by a return closes
// the window too, since its caller holds what it made from then on. A write after the window never adds
// a slot.
//
// ConstructionWindow interprets one function with every call taken as one the walk can't see into (the
// walk's top, as prepare falls back to): a call the object is handed closes the window at that call,
// and so does any call reaching it some other way, and only the function's own statements are read. So
// lowering can ask it of a function before the program around it is whole, and a callee's summary never
// widens a window.

// WindowWrite is how a construction window writes a field.
type WindowWrite uint8

const (
	// WindowUnwritten is a field no write inside the window stores, on any path.
	WindowUnwritten WindowWrite = iota
	// WindowSomePaths is a field a write inside the window may store, though not on every path that
	// lets the object be seen.
	WindowSomePaths
	// WindowEveryPath is a field every path that lets the object be seen has written before it does.
	WindowEveryPath
)

// Window is what a construction window writes.
type Window struct {
	// Written is each field a write inside the window may store, on some path.
	Written map[string]bool

	// Settled is set when every path that lets the object be seen has written the same fields, in
	// Order, and nothing it only may have: then each of them is an own key before anyone can look, in
	// Order, the first-write order each path took.
	Settled bool
	Order   []string

	// every is each field every path that lets the object be seen has written.
	every map[string]bool
}

// Writes is the one predicate over (allocation, field): whether the construction window writes the
// field, on every path that lets the object be seen, on some path, or not at all. A write after the
// window is no write here.
func (window Window) Writes(field string) WindowWrite {
	switch {
	case window.every[field]:
		return WindowEveryPath
	case window.Written[field]:
		return WindowSomePaths
	}
	return WindowUnwritten
}

// ConstructionWindow is the construction window of the object function's allocation statement makes:
// a Declare or an Assign of a local, whose value is the allocation, a statement of the function's
// own body (or a block's in it) by its address there. An allocation the walk finds escaping as it's
// made, or never reaching a local it tracks, has a window that writes nothing.
func ConstructionWindow(program *ir.Program, function int, allocation *ir.Statement) Window {
	watch := &windowWatch{
		allocation:   allocation,
		site:         -1,
		facts:        map[flow.InstructionId]*windowFact{},
		entryExposed: map[flow.BlockId]bool{},
		exitExposed:  map[flow.BlockId]bool{},
		judged:       map[flow.BlockId]bool{},
	}
	proof := &freshness{
		program:   program,
		summaries: map[int]*summary{},
		origins:   map[originKey]int{},
		writes:    map[writeKey]*Write{},
		top:       true,
		window:    watch,
	}
	graph := flow.Build(program, function)
	proof.analyze(function, graph)
	return watch.settle(graph)
}

// windowFact is one instruction's part in the window: whether it makes the object, the stores into
// it while it's confined, in the order they run, and whether whoever is outside may hold it after.
type windowFact struct {
	opens   bool
	stores  []windowStore
	exposed bool
}

// windowStore is a store into the confined object: the field, and whether it surely runs and surely
// stores into this object, a statement whose receiver can be nothing else.
type windowStore struct {
	name  string
	exact bool
}

// joinWindows is the window where two paths meet: the fields both surely wrote, in one order only when
// both wrote the same ones in it. An open path meeting a closed one keeps nothing surely written.
func joinWindows(x, y windowState) windowState {
	switch {
	case !x.reached:
		return y
	case !y.reached:
		return x
	case !x.open && !y.open:
		return x
	case x.open != y.open:
		return windowState{reached: true, open: true}
	}
	joined := windowState{
		reached: true,
		open:    true,
		ordered: x.ordered && y.ordered && slices.Equal(x.written, y.written),
	}
	for _, name := range x.written {
		if slices.Contains(y.written, name) {
			joined.written = append(joined.written, name)
		}
	}
	return joined
}
