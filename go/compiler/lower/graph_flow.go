package lower

import (
	"fmt"
	"reflect"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// graphAllocationSites copies the IR tree before assigning unique allocation
// IDs. Pointer and map children must be copied too, so their sites do not depend
// solely on a checker identity. Nil containers preserve their original shape.
//
// Mutates: next is the run's next allocation site id, counted down across every tree the run copies.
func graphAllocationSites(value reflect.Value, next *int) reflect.Value {
	var sites func(reflect.Value) reflect.Value
	sites = func(value reflect.Value) reflect.Value {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() {
				return value
			}
			mapped := sites(value.Elem())
			result := reflect.New(value.Type()).Elem()
			result.Set(mapped)
			return result
		case reflect.Ptr:
			if value.IsNil() {
				return value
			}
			result := reflect.New(value.Type().Elem())
			result.Elem().Set(sites(value.Elem()))
			return result
		case reflect.Map:
			if value.IsNil() {
				return value
			}
			result := reflect.MakeMapWithSize(value.Type(), value.Len())
			entries := value.MapRange()
			for entries.Next() {
				result.SetMapIndex(sites(entries.Key()), sites(entries.Value()))
			}
			return result
		case reflect.Struct:
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.NumField(); index++ {
				result.Field(index).Set(sites(value.Field(index)))
			}
			if field := result.FieldByName("GraphTypes"); field.IsValid() && field.Type() == reflect.TypeOf([]int{}) {
				*next--
				grown := reflect.AppendSlice(reflect.MakeSlice(field.Type(), 0, field.Len()+1), field)
				field.Set(reflect.Append(grown, reflect.ValueOf(*next)))
			}
			return result
		case reflect.Slice:
			if value.IsNil() {
				return value
			}
			result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(sites(value.Index(index)))
			}
			return result
		case reflect.Array:
			// A fixed array of expressions, as MapNew's [key, value] entries are, holds allocations too:
			// left uncopied, they had no site and follow stopped on them (#dnb0yhj, s1).
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(sites(value.Index(index)))
			}
			return result
		default:
			return value
		}
	}
	return sites(value)
}

// graphStatementSites is statements copied by graphAllocationSites, with a unique allocation site on every node.
func graphStatementSites(statements []ir.Statement, next *int) []ir.Statement {
	made := graphAllocationSites(reflect.ValueOf(statements), next)
	sited, isStatements := made.Interface().([]ir.Statement)
	if !isStatements {
		// Invariant: graphAllocationSites gives back a value of the type it was given, a nil slice as it came.
		panic(fmt.Sprintf("lower: graph allocation sites made a %s of a []ir.Statement", made.Type()))
	}
	return sited
}

// graphLocalWrites is how graphFlows' collect takes every IR field that writes a local, keyed as
// view_flow.go's flowLocalWrites is: empty for a source, a node whose Value collect seeds as the
// local's (Declare and Assign), and otherwise how collect takes it, and why. Its rows are exactly
// local_uses.go's localFields' write rows (TestGraphLocalWritesAreLocalFieldsWrites), so an IR node
// that comes to write a local is classified here before a graph value can reach a demanded local
// through a writer collect doesn't follow, a leak or worse (#hny64km).
var graphLocalWrites = map[string]string{
	"Declare.Local": "",
	"Assign.Local":  "",
	// collect's ForOf case.
	"ForOf.Local": "over an array literal, its elements are the binding's sources; over anything else, an element was planned where it was stored",
	// graphUnknownWriters, which a demand of the local stops at.
	"Binding.Local":  "a pattern over an array literal is unknown, its elements' parts never seeded; over anything else, an element was planned where it was stored",
	"Try.CatchLocal": "unknown: the binding takes what was thrown",
}

// graphUnknownWriters records, by local plus one, each local node writes with a value collect doesn't
// follow, with the stop a graph-typed demand of it is (graphLocalWrites' unknown rows). A thrown value
// is always an Error today (lowering_exceptions.go) and none is graph-typed, so a catch's stop is defense; a
// pattern over an array literal binds its elements' parts, which no source names (#hny64km).
//
// Mutates: unknown is graphFlows' table of unknown writers, which this fills for each node of its walk.
func graphUnknownWriters(node any, unknown map[int]string) {
	switch value := node.(type) {
	case ir.Try:
		if value.HasCatch && value.CatchLocal >= 0 {
			unknown[value.CatchLocal+1] = "a graph value a catch binding takes, which the plan doesn't follow"
		}
	case ir.ForOf:
		if _, isLiteral := value.Iterable.(ir.ArrayLiteral); isLiteral {
			for _, binding := range value.Pattern {
				unknown[binding.Local+
					1] = "a graph value a for-of pattern takes from an array literal, which the plan doesn't follow"
			}
		}
	}
}

// graphReachScalar is every flag of a type no value of which holds anything: a string, a number, a
// bigint, a boolean, an enum's member, their literals, undefined, null, void and never.
const graphReachScalar = checker.TypeFlagsStringLike | checker.TypeFlagsNumberLike | checker.TypeFlagsBigIntLike |
	checker.TypeFlagsBooleanLike | checker.TypeFlagsEnumLike | checker.TypeFlagsUndefined | checker.TypeFlagsNull |
	checker.TypeFlagsVoid | checker.TypeFlagsNever

// graphReachMethod is whether a property is a method a value can hold as a closure of its own: one an
// interface, a type literal or an object literal declares. A class's is its prototype's.
func graphReachMethod(property *ast.Symbol) bool {
	if property.Flags()&ast.SymbolFlagsMethod == 0 {
		return false
	}
	for _, declaration := range property.Declarations() {
		if declaration.Kind != ast.KindMethodDeclaration ||
			declaration.Parent == nil ||
			!ast.IsClassLike(declaration.Parent) {
			return true
		}
	}
	return false
}
