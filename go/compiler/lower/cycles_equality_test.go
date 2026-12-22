package lower

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/native"
)

var cycleComparisonInputs = sync.OnceValues(func() ([]string, error) {
	var paths []string
	// Every .a program of the tree is compared, wherever it sits, so one added anywhere joins the inventory.
	// Reads: *.a
	// Reads paths: *
	walkError := filepath.WalkDir("../../..", func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel("../../..", path)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() {
			if entry.Name() == ".git" || relative == "libraries/cohere" ||
				relative == "go/tests/oracle/testdata/bind_runtime" {
				return filepath.SkipDir
			}
			return nil
		}
		// The scanner reference for this size does not fit in a house box's
		// memory. The four other large stress inputs from the same generators
		// are compared; keep this exclusion explicit and limited to this name.
		if relative == "go/compiler/lower/testdata/loom-implied-target/followup/objects-4096.a" {
			return nil
		}
		fixture := strings.HasPrefix(relative, "go/tests/oracle/testdata/") ||
			strings.HasPrefix(relative, "go/compiler/lower/testdata/") ||
			strings.HasPrefix(relative, "go/tests/typescript/fixtures/cycles/")
		extension := filepath.Ext(path)
		if extension == ".a" || fixture && (extension == ".ts" || extension == ".tsx") {
			paths = append(paths, relative)
		}
		return nil
	})
	slices.Sort(paths)
	return paths, walkError
})

const cycleEqualityShardCount = 128

func cycleComparisonShard(path string) uint64 {
	return nameShard(path, cycleEqualityShardCount)
}

// nameShard is which of count shards name falls in, by its FNV-1a hash, so a name keeps its shard while others come
// and go. The cycle finder's equality shards and the view walk's divide their programs by it.
func nameShard(name string, count uint64) uint64 {
	hash64 := fnv.New64a()
	hash64.Write([]byte(name))
	return hash64.Sum64() % count
}

// Compare the entire IR as well as refusal identity, rather than just admission.
// This includes every graph/Program flag, membership-by-type map, frame, cell,
// weak field and ownership-query consequence carried by the lowered program.
// These full Program audits exceed the loaded unit budget. They remain
// reproducible with ADAMIC_CYCLE_PROGRAM_STRESS=1, -test.timeout=15m and an
// independent 900-second limit per input. Ordinary mode stays in the unit shards.
var cycleProgramStressInputs = map[string]bool{
	"go/compiler/lower/testdata/loom-implied-target/followup/objects-2048.a": true,
	"go/compiler/lower/testdata/loom-implied-target/objects.a":               true,
	"go/compiler/lower/testdata/loom-implied-target/objects-sequential.a":    true,
	"go/tests/oracle/testdata/moves/accepted/objects.a":                      true,
}

func cycleCompareProgram(test *testing.T, path string) {
	test.Helper()
	regions := []bool{false, true}
	if cycleProgramStressInputs[path] && os.Getenv("ADAMIC_CYCLE_PROGRAM_STRESS") != "1" {
		regions = []bool{false}
		test.Log(
			"budget: Program stress audit is opt-in with ADAMIC_CYCLE_PROGRAM_STRESS=1 and a per-input 900-second limit",
		)
	}
	cycleCompareProgramModes(test, path, regions...)
}

// cycleFrozenGeneratorGuard is the frozen scanning reference's stop for a Program region in a program
// with generators, a guard the real pipeline lifted (#8xcz03h). With the region on, the reference
// still stops there, so that mode has nothing to compare against.
const cycleFrozenGeneratorGuard = "a Program region in a program with generator functions (#qk8rztp)"

// cycleFrozenViewGuard is the frozen scanning reference's refusal of a checked view in a graph program,
// which the real pipeline lifted in slice 3 (#ef727kr): there, viewPairGuard sees every view instead.
const cycleFrozenViewGuard = "a checked-view adapter in a graph program"

// cycleRegionlessAllocationGuards are graphAdoptionBoundary's stops for allocations the runtime makes
// outside every region, and for a record's entries, whose pairs the plan holds only through the array
// (#bvsjdte 2a, #djwd1t2, Memory's e3 on #y7wexf5), guards the real pipeline added after the scanning
// reference was frozen. Where the indexed side stops on one and the reference lowers, the two differ by
// the guard alone, so that mode has nothing to compare.
var cycleRegionlessAllocationGuards = []string{
	" in a graph program, whose decoded values the runtime makes outside the program's graph regions",
	" in a graph program, whose result lowering makes outside the program's graph regions",
}

// cycleRegionlessAllocationGuard reports whether err is one of cycleRegionlessAllocationGuards' stops.
func cycleRegionlessAllocationGuard(indexError error) bool {
	var notYet *NotYet
	if !errors.As(indexError, &notYet) {
		return false
	}
	for _, guard := range cycleRegionlessAllocationGuards {
		if strings.Contains(notYet.What, guard) {
			return true
		}
	}
	return false
}

// cycleExhaustiveFlowStop reports whether err is graphFlows' stop for a graph value through an
// expression its plan doesn't follow (#y7wexf5), which the frozen scanning reference predates: its
// follow returned silently there, and the allocation went unplanned.
func cycleExhaustiveFlowStop(indexError error) bool {
	var notYet *NotYet
	return errors.As(indexError, &notYet) &&
		strings.HasPrefix(notYet.What, "a graph value through ir.") &&
		strings.HasSuffix(notYet.What, " the plan doesn't follow")
}

// cycleLooseSlotStop reports whether err is lower's loose-slot stop (loose_slots.go, #kaz4pk8), which the
// frozen scanning reference predates: its finder has no H and no stop, so it goes on past findCycles and
// lowers the cycle through unknown or object that leaks. Every wall before findCycles is the same code in
// both, so where the indexed side stops here, the two differ by the stop alone.
func cycleLooseSlotStop(candidateError error) bool {
	var notYet *NotYet
	return errors.As(candidateError, &notYet) && strings.HasSuffix(notYet.What, looseStopWords)
}

// cycleRecordSlotStop reports whether err is judgeRecordSlots' stop for a seed write into a graph slot
// whose type can hold a record the program's graph doesn't select (graph_records.go:53, #t5q4prw).
// Memory's read on #bbssdcy at 2026-11-26 21:02:38Z confirms the stop fails closed by the slot's type.
// The frozen scanning reference predates it, so where it lowers and the indexed side stops here, the
// two differ by the stop alone.
func cycleRecordSlotStop(candidateError error) bool {
	var notYet *NotYet
	return errors.As(candidateError, &notYet) &&
		notYet.What == "a record written into a graph slot, where the write at "+
			notYet.Where+
			" may close a cycle through it, in a graph program: a record of a type the program's graph doesn't select can't join a graph region"
}

func TestCycleRecordSlotStopMatchesTheWholeStop(test *testing.T) {
	test.Parallel()
	const words = "a record written into a graph slot, where the write at p.ts:6:5 may close a cycle through it, in a graph program: a record of a type the program's graph doesn't select can't join a graph region"
	for _, row := range []struct {
		name           string
		candidateError error
		want           bool
	}{
		{"exact", &NotYet{Where: "p.ts:6:5", What: words}, true},
		{"wrong_position", &NotYet{Where: "p.ts:7:5", What: words}, false},
		{"truncated", &NotYet{
			Where: "p.ts:6:5",
			What:  "a record written into a graph slot, where the write at p.ts:6:5 may close a cycle through it",
		}, false},
		{"extra_text", &NotYet{Where: "p.ts:6:5", What: words + " with another reason"}, false},
		{"unrecorded_write", &NotYet{
			Where: "p.ts:1:1",
			What:  "a record written into a graph slot, where a write in close may close a cycle through it, in a graph program: a record of a type the program's graph doesn't select can't join a graph region",
		}, false},
		{"captured_cell", &NotYet{
			Where: "p.ts:6:5",
			What:  "a record held by 'record', a variable a function value captures and the program assigns again, on a cycle, in a graph program: a record of a type the program's graph doesn't select can't join a graph region",
		}, false},
		{"refused", &Refused{Where: "p.ts:6:5", What: words}, false},
		{"nil", nil, false},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if got := cycleRecordSlotStop(row.candidateError); got != row.want {
				test.Errorf("cycleRecordSlotStop(%v) = %t, want %t", row.candidateError, got, row.want)
			}
		})
	}
}

// cycleExhaustiveFlowSites takes out of the indexed program's GraphTypes the allocation sites (the
// negative keys, which only graphFlows sets) the scanning reference's plan lacks, and returns them.
// graphFlows' follow enters wrappers and record calls the reference's never reached (#y7wexf5), and
// demands what's passed to a function value whose targets are Unknown (#41vb71c), so the indexed plan
// is a superset; what's left, checker identities and every other field included,
// must still be equal, and the emitted C with it.
func cycleExhaustiveFlowSites(scanning, indexed *ir.Program) []int {
	var extra []int
	for id := range indexed.GraphTypes {
		if id < 0 && !scanning.GraphTypes[id] {
			extra = append(extra, id)
		}
	}
	for _, id := range extra {
		delete(indexed.GraphTypes, id)
	}
	slices.Sort(extra)
	return extra
}

// cycleFrozenRecordRefusal is the frozen scanning reference's refusal of a cycle closed by a write into
// a record, which the real pipeline seeds instead, as a map's, since records joined graph regions
// (#1vb0x5s).
const cycleFrozenRecordRefusal = ", a record whose values can reach back to its holder: "

// cycleMaskRecords takes out of a program's GraphTypes every record type and every value type a record
// holds, an arm of a union value type among them, and names what it took. The real pipeline selects a
// record type on a cycle or holding graph values, and links a record to its values as an array's to its
// elements, so a record's value type can join a component it didn't before (method_bind.a's
// (() => number) | undefined); the frozen scanning reference selects a record only as a view related to a
// member (#1vb0x5s). Each side is masked by its own types, and the rest is compared as before, so any
// difference outside the records and what they hold still fails.
func cycleMaskRecords(program *ir.Program, types map[int]string, records map[int]bool) []string {
	var masked []string
	for id := range records {
		if program.GraphTypes[id] {
			delete(program.GraphTypes, id)
			masked = append(masked, types[id])
		}
	}
	slices.Sort(masked)
	return masked
}

func cycleCompareProgramModes(test *testing.T, path string, regions ...bool) {
	test.Helper()
	absolute, absolutePathError := filepath.Abs(filepath.Join("../../..", path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	loaded, loadError := load.Load([]string{absolute})
	if loadError != nil {
		test.Logf("%s: common loader refusal: %v", path, loadError)
		return
	}
	for mode, region := range regions {
		// Use fresh, independently initialized checkers. Reusing one checker changes
		// fresh literal type IDs on the second lowering, even for scanner vs scanner.
		if mode > 0 {
			loaded, loadError = load.Load([]string{absolute})
			if loadError != nil {
				test.Fatal(loadError)
			}
		}
		options := Options{ProgramRegion: region, OwnershipQuery: true}
		before, scanTypes, scanRecords, scanError := cycleLowerForComparison(loaded, options, false)
		// Only the IR and resolved strings are compared below. Do not retain the
		// scanning checker's quadratic relation cache while building the indexed copy.
		loaded = nil
		var frozenGuard *NotYet
		if region && errors.As(scanError, &frozenGuard) && frozenGuard.What == cycleFrozenGeneratorGuard {
			test.Logf(
				"%s: ProgramRegion=true not compared: the frozen scanning reference refuses a Program region with generators, a guard the real pipeline lifted in #8xcz03h",
				path,
			)
			continue
		}
		if cycleProgramStressInputs[path] {
			test.Logf("%s: scanning snapshot ready, ProgramRegion=%t; release its checker", path, region)
			runtime.GC()
		}
		indexedInput, loadError := load.Load([]string{absolute})
		if loadError != nil {
			test.Fatal(loadError)
		}
		after, indexTypes, indexRecords, indexError := cycleLowerForComparison(indexedInput, options, true)
		if cycleProgramStressInputs[path] {
			test.Logf("%s: indexed snapshot ready, ProgramRegion=%t", path, region)
		}
		text := func(sourceError error) string {
			if sourceError == nil {
				return ""
			}
			return fmt.Sprintf("%T: %v", sourceError, sourceError)
		}
		var frozenView *Refused
		if errors.As(scanError, &frozenView) && frozenView.What == cycleFrozenViewGuard {
			test.Logf(
				"%s: ProgramRegion=%t not compared: the frozen scanning reference refuses a checked view in a graph program, which the real pipeline admits since slice 3 (#ef727kr); indexed: %v",
				path,
				region,
				indexError,
			)
			continue
		}
		var frozenRecord *Refused
		if errors.As(scanError, &frozenRecord) && strings.Contains(frozenRecord.What, cycleFrozenRecordRefusal) {
			test.Logf(
				"%s: ProgramRegion=%t not compared: the frozen scanning reference refuses a cycle closed by a write into a record, which the real pipeline seeds since records joined graph regions (#1vb0x5s); indexed: %v",
				path,
				region,
				indexError,
			)
			continue
		}
		if scanError == nil && indexError == nil {
			scanning, indexing := cycleMaskRecords(
				before,
				scanTypes,
				scanRecords,
			), cycleMaskRecords(after, indexTypes, indexRecords)
			if !slices.Equal(scanning, indexing) {
				test.Logf(
					"%s: ProgramRegion=%t: compared without record types and the values they hold, which the real pipeline selects as %v and the frozen scanning reference as %v (#1vb0x5s)",
					path,
					region,
					indexing,
					scanning,
				)
			}
		}
		if scanError == nil && cycleRegionlessAllocationGuard(indexError) {
			test.Logf(
				"%s: ProgramRegion=%t not compared: the indexed pipeline stops on a regionless allocation guard the frozen scanning reference predates: %v",
				path,
				region,
				indexError,
			)
			continue
		}
		if cycleLooseSlotStop(indexError) && !cycleLooseSlotStop(scanError) {
			test.Logf(
				"%s: ProgramRegion=%t not compared: the indexed pipeline stops at the loose-slot stop the frozen scanning reference predates (#kaz4pk8): %v; scanning: %v",
				path,
				region,
				indexError,
				scanError,
			)
			continue
		}
		if scanError == nil && cycleRecordSlotStop(indexError) {
			test.Logf(
				"%s: ProgramRegion=%t not compared: the indexed pipeline stops at the record-slot stop the frozen scanning reference predates (#t5q4prw): %v",
				path,
				region,
				indexError,
			)
			continue
		}
		if scanError == nil && cycleExhaustiveFlowStop(indexError) {
			test.Logf(
				"%s: ProgramRegion=%t not compared: the indexed pipeline stops on a graph value its exhaustive plan doesn't follow, which the frozen scanning reference left unplanned (#y7wexf5): %v",
				path,
				region,
				indexError,
			)
			continue
		}
		if scanError == nil && indexError == nil {
			if extra := cycleExhaustiveFlowSites(before, after); len(extra) != 0 {
				test.Logf(
					"%s: ProgramRegion=%t: the indexed pipeline plans allocation sites %v the frozen scanning reference's follow doesn't reach (#y7wexf5); compared without them",
					path,
					region,
					extra,
				)
			}
		}
		var scanRefused *Refused
		var indexRefused *Refused
		errors.As(scanError, &scanRefused)
		errors.As(indexError, &indexRefused)
		cycle := func(refused *Refused) bool { return refused != nil && refused.cycle }
		if text(scanError) != text(indexError) || cycle(scanRefused) != cycle(indexRefused) {
			test.Fatalf(
				"cycle equality difference: %s ProgramRegion=%t\nscanning: %s (cycle=%t)\nindexed: %s (cycle=%t)",
				path,
				region,
				text(scanError),
				cycle(scanRefused),
				text(indexError),
				cycle(indexRefused),
			)
		}
		if difference := cycleFirstDifferenceResolved(
			reflect.ValueOf(before),
			reflect.ValueOf(after),
			"program",
			scanTypes,
			indexTypes,
		); difference != "" {
			test.Fatalf("cycle equality difference: %s ProgramRegion=%t: %s", path, region, difference)
		}
		if scanError == nil && native.C(before) != native.C(after) {
			test.Fatalf("cycle equality difference: %s ProgramRegion=%t: emitted C differs", path, region)
		}
	}
	test.Logf("%s: equal scanning/indexed outcomes in modes %v", path, regions)
}

// Checker IDs are assigned lazily, and indexing changes query order. Compare
// GraphTypes, ProgramTypes and the checker-keyed function target table by
// resolved type and declaration identity, never ID.
func cycleLowerForComparison(
	program *load.Program,
	options Options,
	indexed bool,
) (*ir.Program, map[int]string, map[int]bool, error) {
	entry := program.Files()[0]
	checked, release := program.Checker(context.Background(), entry)
	defer release()
	types := map[int]*checker.Type{}
	lower := scanLowerCheckedWithCycleTypes
	if indexed {
		// The frozen scanning reference compares unmarked IR.
		lower = func(
			program *load.Program,
			checked *checker.Checker,
			entry *ast.SourceFile,
			plan *programMembership,
			discovery bool,
			types map[int]*checker.Type,
			ownershipQuery ...bool,
		) (*lowering, error) {
			return lowerCheckedWithCycleTypes(
				program,
				checked,
				entry,
				plan,
				discovery,
				false,
				ModuleFormatEcmaScript,
				false,
				types,
				ownershipQuery...,
			)
		}
	}
	var plan *programMembership
	if options.ProgramRegion {
		discovery, lowerError := lower(program, checked, entry, nil, true, types)
		if lowerError != nil {
			return nil, nil, nil, lowerError
		}
		plan = discovery.programPlan
	}
	built, lowerError := lower(program, checked, entry, plan, false, types, options.OwnershipQuery)
	if lowerError != nil {
		return nil, nil, nil, lowerError
	}
	resolved := map[int]string{}
	// records is every record type and every value type a record holds, an arm of a union one among them,
	// which cycleMaskRecords takes out of the comparison.
	records := map[int]bool{}
	ids := map[*checker.Type]int{}
	for id, proven := range types {
		ids[proven] = id
	}
	for id, proven := range types {
		element := built.recordElement(proven)
		if element == nil {
			continue
		}
		records[id] = true
		arms := []*checker.Type{element}
		if element.Flags()&checker.TypeFlagsUnion != 0 {
			arms = append(arms, element.Types()...)
		}
		for _, arm := range arms {
			if value, known := ids[arm]; known {
				records[value] = true
			}
		}
	}
	for id, proven := range types {
		identity := checked.TypeToStringEx(proven, nil, checker.TypeFormatFlagsNoTruncation, nil)
		if symbol := proven.Symbol(); symbol != nil {
			name := ast.SymbolName(symbol)
			// Computed names carry checker-local unique-symbol numbers. Their
			// source spelling and declaration spans identify the same symbol across checkers.
			if len(symbol.Declarations()) != 0 {
				if declared := symbol.Declarations()[0].Name(); declared != nil {
					if source := ast.GetSourceFileOfNode(declared); source != nil {
						name = strings.TrimSpace(source.Text()[declared.Pos():declared.End()])
					}
				}
			}
			identity += " symbol=" + name
			for _, declaration := range symbol.Declarations() {
				identity += fmt.Sprintf(" %s:%d:%d", program.Where(declaration), declaration.Pos(), declaration.End())
			}
		}
		resolved[id] = identity
	}
	return built.result, resolved, records, nil
}

func cycleFirstDifferenceResolved(
	scanning, indexed reflect.Value,
	path string,
	scanTypes, indexTypes map[int]string,
) string {
	if !scanning.IsValid() || !indexed.IsValid() {
		return fmt.Sprintf("%s: validity %t/%t", path, scanning.IsValid(), indexed.IsValid())
	}
	if scanning.Type() != indexed.Type() {
		return fmt.Sprintf("%s: types %v/%v", path, scanning.Type(), indexed.Type())
	}
	if strings.HasSuffix(path, ".GraphTypes") ||
		strings.HasSuffix(path, ".ProgramTypes") ||
		strings.HasSuffix(path, ".FunctionTypeTargets") {
		resolve := func(value reflect.Value, types map[int]string) ([]string, error) {
			var result []string
			add := func(id int, suffix string) error {
				// Negative values are deterministic IR allocation-site identities,
				// not lazily numbered checker types; preserve them exactly.
				if id < 0 {
					result = append(result, fmt.Sprintf("allocation-site:%d%s", id, suffix))
					return nil
				}
				identity, ok := types[id]
				if !ok {
					return fmt.Errorf("unresolved checker type %d", id)
				}
				result = append(result, identity+suffix)
				return nil
			}
			if value.Kind() == reflect.Map {
				for _, key := range value.MapKeys() {
					if addError := add(
						int(key.Int()),
						fmt.Sprintf("=%#v", value.MapIndex(key).Interface()),
					); addError != nil {
						return nil, addError
					}
				}
			} else {
				for index := 0; index < value.Len(); index++ {
					if addError := add(int(value.Index(index).Int()), ""); addError != nil {
						return nil, addError
					}
				}
			}
			slices.Sort(result)
			return result, nil
		}
		left, resolveError := resolve(scanning, scanTypes)
		if resolveError != nil {
			return path + ": scanning " + resolveError.Error()
		}
		right, resolveError := resolve(indexed, indexTypes)
		if resolveError != nil {
			return path + ": indexed " + resolveError.Error()
		}
		if !slices.Equal(left, right) {
			return fmt.Sprintf("%s: scanning=%v indexed=%v", path, left, right)
		}
		return ""
	}
	if scanning.Kind() != reflect.Pointer &&
		scanning.Kind() != reflect.Interface &&
		scanning.Kind() != reflect.Struct &&
		scanning.Kind() != reflect.Slice &&
		scanning.Kind() != reflect.Array &&
		scanning.Kind() != reflect.Map &&
		scanning.CanInterface() &&
		indexed.CanInterface() &&
		reflect.DeepEqual(scanning.Interface(), indexed.Interface()) {
		return ""
	}
	switch scanning.Kind() {
	case reflect.Pointer, reflect.Interface:
		if scanning.IsNil() && indexed.IsNil() {
			return ""
		}
		if scanning.IsNil() || indexed.IsNil() {
			return fmt.Sprintf("%s: nil scanning=%t indexed=%t", path, scanning.IsNil(), indexed.IsNil())
		}
		return cycleFirstDifferenceResolved(scanning.Elem(), indexed.Elem(), path, scanTypes, indexTypes)
	case reflect.Struct:
		for index := 0; index < scanning.NumField(); index++ {
			if !scanning.Field(index).CanInterface() {
				continue
			}
			if difference := cycleFirstDifferenceResolved(
				scanning.Field(index),
				indexed.Field(index),
				path+"."+scanning.Type().Field(index).Name,
				scanTypes,
				indexTypes,
			); difference != "" {
				return difference
			}
		}
	case reflect.Slice, reflect.Array:
		if scanning.Len() != indexed.Len() {
			return fmt.Sprintf("%s: scanning length=%d indexed length=%d", path, scanning.Len(), indexed.Len())
		}
		for index := 0; index < scanning.Len(); index++ {
			if difference := cycleFirstDifferenceResolved(
				scanning.Index(index),
				indexed.Index(index),
				fmt.Sprintf("%s[%d]", path, index),
				scanTypes,
				indexTypes,
			); difference != "" {
				return difference
			}
		}
	case reflect.Map:
		if scanning.Len() != indexed.Len() {
			return fmt.Sprintf("%s: scanning=%v indexed=%v", path, scanning.Interface(), indexed.Interface())
		}
		for _, key := range scanning.MapKeys() {
			if difference := cycleFirstDifferenceResolved(
				scanning.MapIndex(key),
				indexed.MapIndex(key),
				fmt.Sprintf("%s[%v]", path, key),
				scanTypes,
				indexTypes,
			); difference != "" {
				return difference
			}
		}
	case reflect.Float32, reflect.Float64:
		if math.IsNaN(scanning.Float()) && math.IsNaN(indexed.Float()) {
			return ""
		}
		return fmt.Sprintf("%s: scanning=%v indexed=%v", path, scanning.Float(), indexed.Float())
	default:
		if scanning.CanInterface() && indexed.CanInterface() {
			return fmt.Sprintf("%s: scanning=%#v indexed=%#v", path, scanning.Interface(), indexed.Interface())
		}
	}
	return "" // Unexported IR analysis caches do not carry ownership answers.
}

func cycleComparisonShardPaths(paths []string, shard uint64) []string {
	var selected []string
	for _, path := range paths {
		if cycleComparisonShard(path) == shard {
			selected = append(selected, path)
		}
	}
	return selected
}

func runCycleFinderEqualityShard(test *testing.T, shard uint64) {
	test.Helper()
	paths, cycleComparisonInputsError := cycleComparisonInputs()
	if cycleComparisonInputsError != nil {
		test.Fatal(cycleComparisonInputsError)
	}
	if len(paths) < 3500 {
		test.Fatalf("cycle comparison inventory shrank: %d", len(paths))
	}
	for _, path := range cycleComparisonShardPaths(paths, shard) {
		// Not parallel: the shard stops at the first program whose comparison fails, and Run reports that failure
		// only for a subtest that runs to its end before Run returns.
		if !test.Run(path, func(test *testing.T) { cycleCompareProgramRecorded(test, path) }) {
			return
		}
	}
}

func TestCycleIndexCandidateEdgeEquality(test *testing.T) {
	test.Parallel()
	indexed, types := cycleIndexTypes(
		test,
		`declare const view:{visible:number};declare const actual:{visible:number;hidden:{target:true}};declare const target:{target:true};`,
	)
	indexed.shapes = []*checker.Type{types["actual"]}
	scanning := &scanCycleFinder{lowering: indexed.lowering, where: indexed.where, shapes: indexed.shapes}
	target := cycleNode{proven: types["target"]}
	before, after := scanning.reaches(types["view"], target), indexed.reaches(types["view"], target)
	if !before || cycleFirstDifferenceResolved(
		reflect.ValueOf(before),
		reflect.ValueOf(after),
		"candidate edge",
		nil,
		nil,
	) != "" {
		test.Fatalf("candidate-edge equality: scanning=%t indexed=%t", before, after)
	}
}

func TestCycleIndexArgumentsFunctionEquality(test *testing.T) {
	test.Parallel()
	cycleCompareProgram(test, "go/compiler/lower/testdata/cycle_index_arguments_function.a")
}

func TestCycleIndexLibraryFunctionLinks(test *testing.T) {
	test.Parallel()
	absolute, absolutePathError := filepath.Abs("testdata/cycle_index_arguments_function.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	loaded, loadError := load.Load([]string{absolute})
	if loadError != nil {
		test.Fatal(loadError)
	}
	checked, release := loaded.Checker(context.Background(), loaded.Files()[0])
	defer release()
	built, scanLowerCheckedError := scanLowerChecked(loaded, checked, loaded.Files()[0], nil, true)
	if scanLowerCheckedError != nil {
		test.Fatal(scanLowerCheckedError)
	}
	var arguments *ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsIdentifier(node) && node.Text() == "arguments" {
			arguments = node
		}
		return node.ForEachChild(visit)
	}
	loaded.Files()[0].AsNode().ForEachChild(visit)
	if arguments == nil {
		test.Fatal("missing arguments reference")
	}
	holder := checked.GetTypeAtLocation(arguments)
	callee := checked.GetPropertyOfType(holder, "callee")
	if callee == nil {
		test.Fatal("IArguments.callee is missing")
	}
	function := checked.GetTypeOfSymbol(callee)
	indexed := &cycleFinder{lowering: built, where: map[*checker.Type]*ast.Node{}}
	scanning := &scanCycleFinder{lowering: built, where: map[*checker.Type]*ast.Node{}}
	indexed.use(holder, arguments)
	scanning.use(holder, arguments)
	test.Logf(
		"Function shape candidate: scanning=%t indexed=%t; cached function classification=%t",
		slices.Contains(scanning.shapes, function),
		slices.Contains(indexed.shapes, function),
		indexed.functionCache[function],
	)
	calls := len(checked.GetSignaturesOfType(function, checker.SignatureKindCall))
	constructs := len(checked.GetSignaturesOfType(function, checker.SignatureKindConstruct))
	test.Logf(
		"arguments at %s -> %s.callee -> %s; call signatures=%d construct signatures=%d",
		loaded.Where(arguments),
		checked.TypeToString(holder),
		checked.TypeToString(function),
		calls,
		constructs,
	)
	if calls != 0 || constructs != 0 || !built.isLibraryType(function, "Function") {
		test.Fatal("fixture lost its signature-free library Function")
	}
	if _, ok := indexed.where[function]; !ok {
		test.Fatal("indexed discovery omitted IArguments.callee")
	}
	if _, ok := scanning.where[function]; !ok {
		test.Fatal("scanning discovery omitted IArguments.callee")
	}
	for _, field := range indexed.fields(function) {
		test.Logf("Function field %s -> %s", field.Name(), checked.TypeToString(checked.GetTypeOfSymbol(field)))
	}
	before, after := scanning.programOwningLinks(
		cycleNode{proven: function},
	), indexed.programOwningLinks(cycleNode{proven: function})
	test.Logf(
		"Function classified callable: scanning=%t indexed=%t; owning links: scanning=%d indexed=%d",
		scanning.isFunction(function),
		indexed.isFunction(function),
		len(before),
		len(after),
	)
	for _, link := range after {
		if link.proven != nil {
			test.Logf("indexed Function owns %s", checked.TypeToString(link.proven))
		}
	}
	if !scanning.isFunction(function) ||
		indexed.isFunction(function) != scanning.isFunction(function) ||
		len(before) != 0 ||
		!slices.Equal(before, after) {
		test.Fatal("library Function must use the scanning finder's closure-only ownership path")
	}
}

func TestCycleIndexCountTargetsEquality(test *testing.T) {
	test.Parallel()
	cycleCompareProgram(test, "go/tests/oracle/testdata/miscompile_2a/controls.a")
}

func TestCycleIndexResolvedTargetsKeepAnswers(test *testing.T) {
	test.Parallel()
	type program struct{ FunctionTypeTargets map[int][]int }
	scanning := program{map[int][]int{1: {0, 1}}}
	indexed := program{map[int][]int{2: {0, 1}}}
	before, after := map[int]string{
		1: "resolved function declaration",
	}, map[int]string{2: "resolved function declaration"}
	compare := func() string {
		return cycleFirstDifferenceResolved(
			reflect.ValueOf(scanning),
			reflect.ValueOf(indexed),
			"program",
			before,
			after,
		)
	}
	if difference := compare(); difference != "" {
		test.Fatal(difference)
	}
	indexed.FunctionTypeTargets[2] = []int{0}
	if compare() == "" {
		test.Fatal("resolving type keys hid a changed function target set")
	}
}

func TestCycleIndexIteratorTargetsEquality(test *testing.T) {
	test.Parallel()
	cycleCompareProgram(test, "go/tests/oracle/testdata/user_iterators.a")
}
