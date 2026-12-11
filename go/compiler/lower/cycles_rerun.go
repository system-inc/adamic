package lower

import (
	"fmt"
	"reflect"
	"sync/atomic"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A first-link lowering runs findCycles again once the units its findings name are trapped (firstLinkPass), and
// a run gathers past a stop (cycleFinder.stop), so it may mark the program's graph only partly, past a graphTypes
// stop, and leave those marks behind. A run again must start from what the first run found, never from what an
// earlier run left: graphTypes assigns GraphTypes only when it has seeds, so a run with none kept the earlier
// run's, which jsonReach, graphType and emission read; GraphCell, GraphClosure and a class's Graph are only ever
// set, so an earlier run's mark spread through the frame loop into the forwarded-frame refusal; and graphFlows
// numbers every allocation site again on top of the earlier numbering, so a stale id on one node could equal a
// planned site of another, which emission takes as a graph allocation. The cycleFinder, with every cache and memo
// its arms fill, is made afresh each run (cycleDiscovery). What the tail writes, resolveCountTypes' argument
// counts and checkLazyViewReads' contracts, is read by no arm before it and reads nothing a trap changes, so a
// run again writes the same (#wavembw, wall 9).

// findCyclesRuns, when a test sets it, counts findCycles' runs, so a test can hold a first-link lowering to the
// runs its findings take. It's nil outside that test.
var findCyclesRuns atomic.Pointer[atomic.Int64]

// findCyclesStart is what findCycles' arms write on the program, as its first run found it: the graph marks
// graphTypes makes, the Program region's marks and plan a discovery lowering's selectProgramMembership makes, and
// how many times the IR's allocation sites had been numbered (resultSitings).
type findCyclesStart struct {
	graphTypes, programTypes ir.SortedMap[int, bool]
	restGraphTypes           ir.SortedMap[ir.RestArguments, []int]
	// graphCells and programCells are each local's marks, graphClosures and programFunctions each function's,
	// and graphClasses and programClasses each class's.
	graphCells, programCells        []bool
	graphClosures, programFunctions []bool
	graphClasses, programClasses    []bool
	programPlan                     *programMembership
	sitings                         int
}

// droppedStatementSites is droppedAllocationSites over a statement list.
func droppedStatementSites(statements []ir.Statement, dropped int) []ir.Statement {
	copied := droppedAllocationSites(reflect.ValueOf(statements), dropped).Interface()
	kept, isStatements := copied.([]ir.Statement)
	if !isStatements {
		// Invariant: droppedAllocationSites copies a slice as a slice of its own type.
		panic(fmt.Sprintf("droppedAllocationSites made a %T of a statement list", copied))
	}
	return kept
}

// droppedAllocationSites copies an IR tree as graphAllocationSites does, with up to dropped of the allocation site
// ids each GraphTypes ends with taken off. A site id is negative, never a checker type's id, and every node an
// earlier run numbered took one id at its end each time, so this gives each node the ids it had before. A node
// with fewer, one an earlier run's tail made after the numbering, loses only the site ids it has.
func droppedAllocationSites(value reflect.Value, dropped int) reflect.Value {
	var drop func(reflect.Value) reflect.Value
	drop = func(value reflect.Value) reflect.Value {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() {
				return value
			}
			result := reflect.New(value.Type()).Elem()
			result.Set(drop(value.Elem()))
			return result
		case reflect.Ptr:
			if value.IsNil() {
				return value
			}
			result := reflect.New(value.Type().Elem())
			result.Elem().Set(drop(value.Elem()))
			return result
		case reflect.Map:
			if value.IsNil() {
				return value
			}
			result := reflect.MakeMapWithSize(value.Type(), value.Len())
			entries := value.MapRange()
			for entries.Next() {
				result.SetMapIndex(drop(entries.Key()), drop(entries.Value()))
			}
			return result
		case reflect.Struct:
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.NumField(); index++ {
				result.Field(index).Set(drop(value.Field(index)))
			}
			if field := result.FieldByName("GraphTypes"); field.IsValid() {
				if ids, isIds := field.Interface().([]int); isIds {
					kept := len(ids)
					for kept > 0 && len(ids)-kept < dropped && ids[kept-1] < 0 {
						kept--
					}
					if kept < len(ids) {
						field.Set(reflect.ValueOf(append([]int{}, ids[:kept]...)))
					}
				}
			}
			return result
		case reflect.Slice:
			if value.IsNil() {
				return value
			}
			result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(drop(value.Index(index)))
			}
			return result
		case reflect.Array:
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(drop(value.Index(index)))
			}
			return result
		default:
			return value
		}
	}
	return drop(value)
}
