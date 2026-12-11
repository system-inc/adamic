// Package fresh proves writes can't close a cycle, for the cycle finder's relaxation for fresh
// writes (documentation/memory.md): over each function's control-flow graph (go/internal/flow), which objects a
// value can reach, and which the function made and nobody else holds.
package fresh

import (
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
)

// ProveWrites judges every write into a slot that can hold a reference: whether it's proven not to
// close a cycle (documentation/memory.md, "Relaxing the finder for fresh writes"). The cycle finder refuses
// every mutable slot whose type can reach back to its holder; it lets one stand when every write into
// it is proven here.
//
// A cycle needs a last write, the one that closes it: before it, nothing reached itself. So it's
// enough that at every write, the value written can't reach the object written into. Then no write
// ever closes a cycle, and by induction over the program's writes none forms.
//
// # How it's proven
//
// Each function is interpreted over abstract objects, flow-sensitively over its graph, exception
// edges included. An abstract object is an allocation site in the function (a literal, new Map(), a
// result a summarized call made fresh, below), split by recency into its newest instance and all its
// older ones, or outside: anything this function didn't make, or made and let escape. The state at
// each point is what each variable may hold, what each object's fields and elements may hold, and
// which objects have escaped: been handed to a call, stored in a global or a captured variable, thrown,
// or stored into anything outside or escaped. A call can only reach what's escaped, so an object
// that hasn't escaped (confined) is held only by this function's variables and by other confined
// objects, and the function sees everything done to it.
//
// A write is proven when no object the written value can reach strongly may be the holder: the
// confined objects the value reaches aren't the holder, and if the value can reach anything outside
// or escaped, the holder is confined. That's both of the design's proofs at once. A fresh value
// reaches only confined objects, none of them the holder; a fresh holder is confined, so nothing
// outside reaches it, and only the function's own stores could have put it inside the value. A Weak
// keeps nothing, so a value reaching the holder only weakly doesn't close a cycle; what a Weak points
// at still escapes with the Weak, since whoever holds the Weak can read it.
//
// # Summaries
//
// A function returns fresh values when what it returns is confined at its exit: then only its caller
// holds it. Its summary is the confined objects its result reaches, by where they were first made,
// with outside for anything else. A call is the summary, made anew at the call site, so a value from
// new Node() or a helper that builds one is as fresh as a literal. Arguments still escape: a callee
// may keep them. Summaries are found to a fixed point over the call graph from "returns nothing",
// recursion included, and fall back to "returns something outside" if that takes too long.
func ProveWrites(program *ir.Program) []Write {
	return prepare(program, false).writeResults()
}

// summaryRounds bounds the fixed point over summaries.
const summaryRounds = 32

func prepare(program *ir.Program, ownership bool) *freshness {
	proof := &freshness{
		program:   program,
		summaries: map[int]*summary{},
		origins:   map[originKey]int{},
		direct:    directlyCalled(program),
		top:       program.HasAsync(),
		ownership: ownership,
	}
	functions := []int{}
	for index := range program.Functions {
		functions = append(functions, index)
	}
	functions = append(functions, -1)
	graphs := map[int]*flow.Function{}
	for _, function := range functions {
		graphs[function] = flow.Build(program, function)
	}
	for round := 0; ; round++ {
		proof.writes = map[writeKey]*Write{}
		proof.queries = nil
		changed := false
		for _, function := range functions {
			returned := proof.analyze(function, graphs[function])
			if function < 0 || proof.top {
				continue
			}
			if !returned.equal(proof.summaries[function]) {
				proof.summaries[function] = returned
				changed = true
			}
		}
		if !changed {
			break
		}
		if round == summaryRounds {
			// A fixed point this slow to reach isn't worth waiting for: every call's result is outside,
			// which is what a call was before summaries, and sound.
			proof.top = true
		}
	}
	return proof
}

// directlyCalled is every function whose every call the graph sees as an ir.Call with its arguments:
// not a closure (called through a function value), not a sort comparator (called by the runtime with
// the array's elements), and with no reference parameter a closure captures (whose cell the summary
// couldn't follow).
func directlyCalled(program *ir.Program) map[int]bool {
	direct := map[int]bool{}
	for index, function := range program.Functions {
		if function.Closure || function.RestElement != 0 {
			continue
		}
		direct[index] = true
		for _, local := range function.Parameters {
			if declared := program.Locals[local]; declared.Captured && mutable(declared.Type) {
				delete(direct, index)
			}
		}
	}
	var walk func(node reflect.Value)
	walk = func(node reflect.Value) {
		switch node.Kind() {
		case reflect.Interface, reflect.Pointer:
			if !node.IsNil() {
				walk(node.Elem())
			}
		case reflect.Struct:
			if sorted, ok := node.Interface().(ir.ArraySort); ok {
				targets := program.ClosureTargets(sorted)
				if targets.Unknown {
					clear(direct)
				}
				for _, target := range targets.Functions {
					delete(direct, target)
				}
			}
			for index := 0; index < node.NumField(); index++ {
				walk(node.Field(index))
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < node.Len(); index++ {
				walk(node.Index(index))
			}
		}
	}
	for _, class := range program.Classes {
		for _, method := range class.Methods {
			delete(direct, method)
		}
	}
	walk(reflect.ValueOf(program.Main))
	for _, function := range program.Functions {
		walk(reflect.ValueOf(function.Body))
	}
	return direct
}

// WriteKind is what a write writes into.
type WriteKind uint8

const (
	// WriteField is object.name = value.
	WriteField WriteKind = iota + 1
	// WriteElement is an array's element: push, an index, splice's items, fill.
	WriteElement
	// WriteMapEntry is map.set: a key and a value.
	WriteMapEntry
	// WriteSetElement is set.add.
	WriteSetElement
	// WriteUnknown is an IR node this pass doesn't know, which may write anything anywhere: it keeps
	// every slot refused.
	WriteUnknown
)

// Write is one write in the program, and whether it's proven not to close a cycle.
type Write struct {
	Kind WriteKind

	// Site is the IR node's Site: which of lowering's writes it is, to find the type written into.
	Site int

	// Name is a field's name, for WriteField.
	Name string

	// Function is the IR function the write is in, -1 for the top level.
	Function int

	// Proven is set when, everywhere the write runs, the value can't reach what it's written into.
	Proven bool

	// Why says, when it isn't proven, what the value and the holder were found to be.
	Why string
}

// object is an abstract object: outside, an allocation site's newest instance or older ones, or,
// below zero, a placeholder for what a parameter is or reaches (see analysis.placeholder).
type object int32

const outside object = 0

func newest(site int) object   { return object(2*site + 1) }
func older(site int) object    { return object(2*site + 2) }
func siteOf(object object) int { return int(object-1) / 2 }

func outsideValue() value {
	return value{strong: objects{outside: true}, weak: objects{outside: true}}
}

// anyField is the key for fields a spread copied in, whatever their names: a read of any field
// reads it too. An array's elements and a map's keys and values are under elementKey.
const (
	anyField   = ""
	elementKey = "[]"
)

func newState() *state {
	return &state{locals: map[int]value{}, heap: map[object]map[string]value{}, escaped: objects{}, leaked: objects{}}
}

// originKey is where an object was first made: a function, an instruction there, and which of the
// instruction's allocations it is.
type originKey struct {
	function    int
	instruction flow.InstructionId
	ordinal     int
}

type writeKey struct {
	function    int
	instruction flow.InstructionId
	ordinal     int
}

// siteKey is an allocation site in one function: an instruction, and the origin of what it makes
// there (its own allocation, or an object a summarized call makes).
type siteKey struct {
	instruction flow.InstructionId
	origin      int
}

// term is a placeholder: parameter number parameter itself (level 0), what it holds in field (level 1),
// or everything below that (level 2).
type term struct {
	parameter int
	field     string
	level     int
}

// deferral is a write left to the callers to judge, with what it writes into and what it writes.
type deferral struct {
	write          Write
	holder, stored value
}

// expressionsIn is every expression an IR node holds directly, in the order its fields are declared.
func expressionsIn(expression ir.Expression) []ir.Expression {
	var found []ir.Expression
	var walk func(value reflect.Value)
	walk = func(value reflect.Value) {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() {
				return
			}
			if inner, ok := value.Interface().(ir.Expression); ok {
				found = append(found, inner)
				return
			}
			walk(value.Elem())
		case reflect.Struct:
			for index := 0; index < value.NumField(); index++ {
				walk(value.Field(index))
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				walk(value.Index(index))
			}
		}
	}
	walk(reflect.ValueOf(expression))
	return found
}

func newestOf(made value) object {
	for key := range made.strong {
		return key
	}
	return outside
}

type summaryValue struct {
	strong, weak           []int
	strongTerms, weakTerms []term
}

type summaryDeferral struct {
	write          Write
	holder, stored summaryValue
}

func sortTerms(list []term) {
	slices.SortFunc(list, func(left, right term) int {
		if left.parameter != right.parameter {
			return left.parameter - right.parameter
		}
		if left.level != right.level {
			return left.level - right.level
		}
		return strings.Compare(left.field, right.field)
	})
}

func sortWriteKeys(keys []writeKey) {
	slices.SortFunc(keys, func(left, right writeKey) int {
		if left.function != right.function {
			return left.function - right.function
		}
		if left.instruction != right.instruction {
			return int(left.instruction) - int(right.instruction)
		}
		return left.ordinal - right.ordinal
	})
}

func sortedKeys(set map[int]bool) []int {
	list := []int{}
	for key := range set {
		list = append(list, key)
	}
	sort.Ints(list)
	return list
}

// mutable reports whether a value of a type can hold another: an object, an array, a map, a closure
// (whose cells can), a union that may be one, or a Weak. Numbers, booleans and strings can't.
func mutable(valueType ir.Type) bool {
	return valueType.IsReference() && valueType != ir.String
}
