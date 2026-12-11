package load

import (
	"reflect"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// relationOverflowCode is TS2859, the checker's Excessive_complexity_comparing_types_0_and_1.
const relationOverflowCode = 2859

// relationOverflowMark is RelationComparisonResultComplexityOverflow (relater.go:72), the mark the
// checker caches on a pair whose comparison spent its budget, whether or not its diagnostic was kept.
const relationOverflowMark = 1 << 5

// relationTables are the checker's relation caches: the five relations and the enum relation.
var relationTables = []string{
	"subtypeRelation",
	"strictSubtypeRelation",
	"assignableRelation",
	"comparableRelation",
	"identityRelation",
}

// RelationOverflowMarked is whether any of the checker's relation caches holds a pair marked as having
// spent its budget. The caches are unexported, so they're read by name as the diagnostics are, and a
// cache that isn't where it's expected counts as marked, which fails closed.
func RelationOverflowMarked(typeChecker *checker.Checker) bool {
	value := reflect.ValueOf(typeChecker).Elem()
	marked := func(results reflect.Value) bool {
		if !results.IsValid() || results.Kind() != reflect.Map {
			return true
		}
		switch results.Type().Elem().Kind() {
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		default:
			return true // A result that isn't a flag word can't be read, so it counts as marked.
		}
		for iterator := results.MapRange(); iterator.Next(); {
			if iterator.Value().Uint()&relationOverflowMark != 0 {
				return true
			}
		}
		return false
	}
	for _, name := range relationTables {
		relation := value.FieldByName(name)
		if !relation.IsValid() || relation.Kind() != reflect.Pointer {
			return true
		}
		if relation.IsNil() {
			continue
		}
		if marked(relation.Elem().FieldByName("results")) {
			return true
		}
	}
	return marked(value.FieldByName("enumRelation"))
}
