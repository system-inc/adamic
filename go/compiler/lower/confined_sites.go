package lower

import (
	"reflect"
	"slices"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/fresh"
)

// confinedSites answers, for checkViewArrays, whether an allocation site's object never leaves the function
// that made it (Adamic's ruling on #ga8cxre). Such an object is reachable only through that function's own
// locals, so no view built from a value that came from outside can hand it out, and no view made inside the
// function holds it either, since a view over anything holding it is a hand-off: it's viewed only through what
// the function itself stores into it, which the fixpoint's marks already catch. So where the viewed set is
// Unknown, an array whose every site is confined isn't demanded for that alone.
//
// A site is confined only where its allocation is the value of a Declare or an Assign of a local, in Main or a
// function, and fresh's escape walk says the object stays the function's own (fresh.Confined): never handed to a
// call (map, filter, forEach, reduce and sort hand the callback the array), stored where anything outside may
// reach it, captured by a closure, thrown, returned, or held by a local some view's value reads. views are those
// values: every non-nil view origin and every value a narrowing view's read lowered to (ViewNarrowings), resolved
// or not. A view with no value of its own, a predicate's, is made over what its call was handed, which the call
// already hands off. Every other site may escape, failing closed. program is the program as checkViewArrays
// began, a copy whose bodies its rewrite never replaces, so each statement is asked of the function it's in by its
// address there; statements, views and answers are made the first time asked.
type confinedSites struct {
	program    *ir.Program
	statements map[int]confinedStatement
	views      []ir.Expression
	answers    map[int]bool
}

// confinedStatement is where an allocation site is made: its function (-1 for Main) and the Declare or Assign
// whose value it is, or no statement where more than one names the site.
type confinedStatement struct {
	function  int
	statement *ir.Statement
}

// newConfinedSites keeps program as it stands, its bodies' slices as they are now.
func newConfinedSites(program *ir.Program) *confinedSites {
	kept := *program
	kept.Functions = slices.Clone(program.Functions)
	return &confinedSites{program: &kept}
}

// every reports whether reaches names some site and every one is confined.
func (sites *confinedSites) every(reaches []int) bool {
	if len(reaches) == 0 {
		return false
	}
	for _, site := range reaches {
		if !sites.confined(site) {
			return false
		}
	}
	return true
}

// confined is whether site's object is confined, asked of fresh once per site.
func (sites *confinedSites) confined(site int) bool {
	if sites.statements == nil {
		sites.statements = map[int]confinedStatement{}
		sites.answers = map[int]bool{}
		sites.collect(-1, sites.program.Main)
		for function := range sites.program.Functions {
			sites.collect(function, sites.program.Functions[function].Body)
		}
		for _, origin := range sites.program.ViewOrigins {
			if origin != nil {
				sites.views = append(sites.views, origin)
			}
		}
		for _, narrowing := range sites.program.ViewNarrowings {
			sites.views = append(sites.views, narrowing.Value)
		}
	}
	if answer, asked := sites.answers[site]; asked {
		return answer
	}
	made, named := sites.statements[site]
	answer := named &&
		made.statement != nil &&
		fresh.Confined(sites.program, made.function, made.statement, sites.views)
	sites.answers[site] = answer
	return answer
}

// collect records each Declare or Assign in statements, and in the statement blocks nested in them, whose value
// is an allocation with a site, by the statement's address in its slice, the address fresh's graph names it by.
// Statements inside an expression aren't the graph's own, so they're never recorded.
func (sites *confinedSites) collect(function int, statements []ir.Statement) {
	for index := range statements {
		at := &statements[index]
		var value ir.Expression
		switch statement := (*at).(type) {
		case ir.Declare:
			value = statement.Value
		case ir.Assign:
			value = statement.Value
		default:
			// Every other statement holds no local's value, so it names no site here; its nested blocks are below.
		}
		if site, allocated := allocationSite(value); allocated {
			if _, seen := sites.statements[site]; seen {
				sites.statements[site] = confinedStatement{function: function}
			} else {
				sites.statements[site] = confinedStatement{function: function, statement: at}
			}
		}
		sites.collectNested(function, reflect.ValueOf(*at))
	}
}

// collectNested finds the statement blocks a statement holds (an if's arms, a loop's body, a switch's cases),
// never looking inside an expression.
func (sites *confinedSites) collectNested(function int, value reflect.Value) {
	switch value.Kind() {
	case reflect.Interface:
		if !value.IsNil() && value.Type() == statementType {
			sites.collectNested(function, value.Elem())
		}
	case reflect.Struct:
		for index := 0; index < value.NumField(); index++ {
			sites.collectNested(function, value.Field(index))
		}
	case reflect.Slice:
		if value.Type().Elem() == statementType {
			// ir declares no named slice type over ir.Statement, so this is []ir.Statement. A slice of another type
			// would be walked element by element below, its sites unnamed and so never confined, failing closed.
			if statements, isStatements := value.Interface().([]ir.Statement); isStatements {
				sites.collect(function, statements)
				return
			}
		}
		for index := 0; index < value.Len(); index++ {
			sites.collectNested(function, value.Index(index))
		}
	}
}

// allocationSite is the site of an allocation the flow graph tracks, an object or array literal, as the graph's
// follow reads it.
func allocationSite(value ir.Expression) (int, bool) {
	switch literal := value.(type) {
	case ir.ArrayLiteral:
		if ids := literal.GraphTypes; len(ids) != 0 && ids[len(ids)-1] < 0 {
			return ids[len(ids)-1], true
		}
	case ir.ObjectLiteral:
		if ids := literal.GraphTypes; len(ids) != 0 && ids[len(ids)-1] < 0 {
			return ids[len(ids)-1], true
		}
	default:
		// Every other expression is no allocation the flow graph tracks.
	}
	return 0, false
}
