package lower

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/compiler/ir"
	"github.com/system-inc/adamic/compiler/load"
)

// referenceViewContractNames is the walk viewContractNames replaced (#3znvza1), kept here alone as the reference:
// it adds every field name a contract checks, through its fields and members, crossing every contract it reaches
// again for each root. Visits, when it isn't nil, counts the contracts it enters.
// Mutates: names is the set of field names the caller gathers, which the walk adds each one it meets to.
// Mutates: seen is the walk's record of the contracts it has entered, shared down the recursion so a cycle of
// contracts ends the walk.
// Mutates: visits is the caller's count of the contracts entered, which each one the walk enters adds to.
func referenceViewContractNames(
	contracts []ir.ViewContract,
	id ir.ViewContractId,
	names map[string]bool,
	seen map[ir.ViewContractId]bool,
	visits *int64,
) {
	if id == 0 || int(id) > len(contracts) || seen[id] {
		return
	}
	seen[id] = true
	if visits != nil {
		*visits++
	}
	contract := contracts[id-1]
	for _, field := range contract.Fields {
		names[field.Name] = true
		referenceViewContractNames(contracts, field.Contract, names, seen, visits)
	}
	for _, member := range contract.Members {
		referenceViewContractNames(contracts, member, names, seen, visits)
	}
}

// referenceViewLie is viewLie as it was before the names were kept by component, walking each property's contract
// afresh.
func referenceViewLie(lowering *lowering, view viewSource, visits *int64) viewLie {
	lie := viewLie{
		liedTop:    map[string]bool{},
		liedInside: map[string]bool{},
		honest:     map[string]bool{},
		held:       map[string]*checker.Type{},
	}
	var source *checker.Type
	if view.source != nil {
		source = lowering.checker.GetNonNullableType(lowering.concrete(view.source))
	}
	contracts := map[string]ir.ViewContractId{}
	if id := lowering.result.ViewContractTypes[int(view.target.Id())]; id != 0 {
		for _, field := range lowering.result.ViewContracts[id-1].Fields {
			contracts[field.Name] = field.Contract
		}
	}
	for _, property := range lowering.checker.GetPropertiesOfType(view.target) {
		var held *ast.Symbol
		if source != nil &&
			!lowering.result.CheckedField(lowering.viewFieldReceiverTypeId(nil, source), property.Name()) {
			held = lowering.checker.GetPropertyOfType(source, property.Name())
		}
		if held == nil {
			lie.liedTop[property.Name()] = true
		} else {
			lie.held[property.Name()] = lowering.checker.GetTypeOfSymbol(held)
		}
		if held == nil ||
			!lowering.checker.IsTypeAssignableTo(
				lowering.checker.GetTypeOfSymbol(held),
				lowering.checker.GetTypeOfSymbol(property),
			) {
			referenceViewContractNames(
				lowering.result.ViewContracts,
				contracts[property.Name()],
				lie.liedInside,
				map[ir.ViewContractId]bool{},
				visits,
			)
		} else {
			referenceViewContractNames(
				lowering.result.ViewContracts,
				contracts[property.Name()],
				lie.honest,
				map[ir.ViewContractId]bool{},
				visits,
			)
		}
	}
	return lie
}

// viewNamesDifference says how two name sets differ, or "" when they don't.
func viewNamesDifference(what string, got, want map[string]bool) string {
	if maps.Equal(got, want) {
		return ""
	}
	return fmt.Sprintf("%s: got %v, the walk's %v", what, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
}

// viewLieDifference says how a lie differs from the reference's, or "" when it doesn't.
func viewLieDifference(got, want viewLie) string {
	var differences []string
	for _, difference := range []string{
		viewNamesDifference("lied at the top", got.liedTop, want.liedTop),
		viewNamesDifference("lied inside", got.liedInside, want.liedInside),
		viewNamesDifference("honest", got.honest, want.honest),
	} {
		if difference != "" {
			differences = append(differences, difference)
		}
	}
	if !maps.EqualFunc(got.held, want.held, func(one, other *checker.Type) bool { return one.Id() == other.Id() }) {
		differences = append(differences, fmt.Sprintf(
			"held: got %v, the walk's %v",
			slices.Sorted(maps.Keys(got.held)),
			slices.Sorted(maps.Keys(want.held)),
		))
	}
	return strings.Join(differences, "; ")
}

// memoizedViewContractNames is contractNames' names for id, read from its components as viewLie takes them, without
// counting a step.
func memoizedViewContractNames(contractNames *viewContractNames, id ir.ViewContractId) map[string]bool {
	names := map[string]bool{}
	if id == 0 || int(id) > len(contractNames.component) {
		return names
	}
	for _, name := range contractNames.names[contractNames.component[id-1]] {
		names[name] = true
	}
	return names
}

// viewContractNamesDifference holds contractNames to the walk for every id of contracts, and 0 and two past the
// last besides, which name none. It says the first id whose names differ, or "".
func viewContractNamesDifference(contracts []ir.ViewContract, contractNames *viewContractNames) string {
	for id := ir.ViewContractId(0); int(id) <= len(contracts)+2; id++ {
		want := map[string]bool{}
		referenceViewContractNames(contracts, id, want, map[ir.ViewContractId]bool{}, nil)
		if difference := viewNamesDifference(
			fmt.Sprintf("contract %d of %d", id, len(contracts)),
			memoizedViewContractNames(contractNames, id),
			want,
		); difference != "" {
			return difference
		}
	}
	return ""
}

// viewContractNamesRecord is what the comparison saw of one program's lowering: how many views it compared, and the
// contracts of the last.
type viewContractNamesRecord struct {
	views     int
	contracts []ir.ViewContract
}

// viewContractNamesComparison holds every view's lie, while it's installed, to the one the walk would have made, and
// every contract's names to the walk's, panicking where they differ. Visits counts the contracts the reference lies'
// walks entered.
type viewContractNamesComparison struct {
	visits  atomic.Int64
	checked sync.Map // *viewContractNames to true, each held to the walk at every id once
	records sync.Map // *load.Program to *viewContractNamesRecord, touched only by its own lowering's goroutine
}

// install sets viewLieCompared to the comparison until t ends. Its caller isn't parallel, as viewLieCompared changes
// every lowering in the package.
func (comparison *viewContractNamesComparison) install(test *testing.T) {
	test.Helper()
	compare := func(lowering *lowering, contractNames *viewContractNames, view viewSource, lie viewLie) {
		var visits int64
		reference := referenceViewLie(lowering, view, &visits)
		comparison.visits.Add(visits)
		recorded, _ := comparison.records.LoadOrStore(lowering.program, &viewContractNamesRecord{})
		record, isRecord := recorded.(*viewContractNamesRecord)
		if !isRecord {
			// Invariant: this LoadOrStore is records' only writer, and it stores a *viewContractNamesRecord.
			panic(fmt.Sprintf("view contract names: records holds a %T", recorded))
		}
		record.views++
		record.contracts = lowering.result.ViewContracts
		if difference := viewLieDifference(lie, reference); difference != "" {
			panic("view contract names (#3znvza1): the lie of the view of " +
				lowering.checker.TypeToString(view.target) +
				" isn't the walk's; " +
				difference)
		}
		if _, done := comparison.checked.LoadOrStore(contractNames, true); !done {
			if difference := viewContractNamesDifference(
				lowering.result.ViewContracts,
				contractNames,
			); difference != "" {
				panic("view contract names (#3znvza1): " + difference)
			}
		}
	}
	viewLieCompared.Store(&compare)
	test.Cleanup(func() { viewLieCompared.Store(nil) })
}

// lower lowers loaded with the comparison installed, and gives what it saw of it. Whether the program lowers is
// beside the point; a panic, a difference the comparison found, fails t.
func (comparison *viewContractNamesComparison) lower(
	test *testing.T,
	path string,
	loaded *load.Program,
) *viewContractNamesRecord {
	test.Helper()
	func() {
		defer func() {
			if failure := recover(); failure != nil {
				test.Fatalf("%s: %v", path, failure)
			}
		}()
		// Ignored: whether the program lowers is beside the point; what fails the test is a panic, a difference the
		// installed comparison found, which the recover above turns into the failure.
		Lower(context.Background(), loaded)
	}()
	recorded, ok := comparison.records.Load(loaded)
	if !ok {
		return &viewContractNamesRecord{}
	}
	record, isRecord := recorded.(*viewContractNamesRecord)
	if !isRecord {
		test.Fatalf("%s: records holds a %T", path, recorded)
	}
	return record
}

// lowerSource lowers source, written to a .ts file of its own, with the comparison installed.
func (comparison *viewContractNamesComparison) lowerSource(test *testing.T, source string) *viewContractNamesRecord {
	test.Helper()
	path := writeAgreementSource(test, "main.ts", source)
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	return comparison.lower(test, path, loaded)
}

// viewContractNamesHolder is the contract of contracts holding a field named field, or 0.
func viewContractNamesHolder(contracts []ir.ViewContract, field string) ir.ViewContractId {
	for index, contract := range contracts {
		for _, held := range contract.Fields {
			if held.Name == field {
				return ir.ViewContractId(index + 1)
			}
		}
	}
	return 0
}

// The names kept by component are the walk's for every contract, on graphs written here: a cycle, a contract holding
// itself, a diamond, a cycle through a union's members, a cycle reached only from outside it, and ids of 0 and past
// the contracts, which add nothing. Mutant: each contract its own component as it finishes, with no merge (the
// condition that only a component's root pops it dropped), so a contract on a cycle keeps the partial set it had
// when it was first finished, and the cycle row goes red: B, finished inside A's search, misses aName and toB.
func TestViewContractNamesAgreeWithTheWalk(test *testing.T) {
	test.Parallel()
	field := func(name string, contract ir.ViewContractId) ir.ViewFieldContract {
		return ir.ViewFieldContract{Name: name, Contract: contract}
	}
	for _, row := range []struct {
		name      string
		contracts []ir.ViewContract
	}{
		{"cycle", []ir.ViewContract{
			{Name: "A", Fields: []ir.ViewFieldContract{field("aName", 0), field("toB", 2)}},
			{Name: "B", Fields: []ir.ViewFieldContract{field("bName", 0), field("toA", 1)}},
		}},
		{"self", []ir.ViewContract{
			{Name: "Link", Fields: []ir.ViewFieldContract{field("value", 0), field("next", 1)}},
		}},
		{"diamond", []ir.ViewContract{
			{Name: "Top", Fields: []ir.ViewFieldContract{field("left", 2), field("right", 3)}},
			{Name: "Left", Fields: []ir.ViewFieldContract{field("leftName", 0), field("bottom", 4)}},
			{Name: "Right", Fields: []ir.ViewFieldContract{field("rightName", 0), field("bottom", 4)}},
			{Name: "Bottom", Fields: []ir.ViewFieldContract{field("depth", 0)}},
		}},
		{"members", []ir.ViewContract{
			{Name: "X | Y", Members: []ir.ViewContractId{2, 3}},
			{Name: "X", Fields: []ir.ViewFieldContract{field("x", 0)}},
			{Name: "Y", Fields: []ir.ViewFieldContract{field("y", 0), field("back", 1)}},
		}},
		{"cycle reached late", []ir.ViewContract{
			{Name: "Before", Fields: []ir.ViewFieldContract{field("before", 3)}},
			{Name: "After", Fields: []ir.ViewFieldContract{field("after", 0)}},
			{Name: "A", Fields: []ir.ViewFieldContract{field("aName", 2), field("toB", 4)}},
			{Name: "B", Fields: []ir.ViewFieldContract{field("bName", 0), field("toA", 3)}},
		}},
		{"none", []ir.ViewContract{
			{Name: "A", Fields: []ir.ViewFieldContract{field("a", 0), field("far", 9)}},
			{Name: "B", Fields: []ir.ViewFieldContract{field("b", 3)}, Members: []ir.ViewContractId{0, 7}},
			{Name: "C"},
		}},
		{"empty", nil},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if difference := viewContractNamesDifference(
				row.contracts,
				newViewContractNames(row.contracts),
			); difference != "" {
				test.Fatal(difference)
			}
		})
	}
}

// viewContractNamesCycle views A and B, whose fields hold each other, so their contracts make a cycle, and a view of
// either takes the other's names.
const viewContractNamesCycle = `interface Node { readonly kind: number; readonly pos: number; }
interface A extends Node { readonly kind: 1; readonly aName: string; readonly toB: B | undefined; }
interface B extends Node { readonly kind: 2; readonly bName: string; readonly toA: A | undefined; }
function show(n: Node): void {
	if (n.kind === 1) { const a = n as A; console.log(a.aName + String(a.toB === undefined)); }
	if (n.kind === 2) { const b = n as B; console.log(b.bName + String(b.toA === undefined)); }
}
const b = { kind: 2, pos: 1, bName: 'b', toA: undefined };
const a = { kind: 1, pos: 0, aName: 'a', toB: b };
show(a);
show(b);
`

// viewContractNamesDiamond views Top, whose l and r both hold Bottom, through a source that holds l as Top does, so
// l's names are honest and r's lied inside.
const viewContractNamesDiamond = `interface Node { readonly kind: number; readonly pos: number; }
interface Bottom { readonly depth: number; }
interface Left { readonly leftName: string; readonly bottom: Bottom; }
interface Right { readonly rightName: string; readonly bottom: Bottom; }
interface Holder extends Node { readonly l: Left; }
interface Top extends Holder { readonly kind: 3; readonly r: Right; }
function show(n: Holder): void { if (n.kind === 3) { const t = n as Top; console.log(String(t.l.bottom.depth + t.r.bottom.depth)); } }
const v = { kind: 3, pos: 0, l: { leftName: 'l', bottom: { depth: 1 } }, r: { rightName: 'r', bottom: { depth: 2 } } };
show(v);
`

// The names kept by component make the lie the walk made for every view of programs written here, a contract cycle
// and a diamond, each held to having the graph it's written for. Mutant: as TestViewContractNamesAgreeWithTheWalk's,
// and the cycle program's contract on the cycle finished first misses the names of the one its search began at.
//
// Not parallel: viewLieCompared changes every lowering in the package while it's set, and no parallel test runs
// beside a sequential one.
func TestViewContractNamesKeepEveryLieOfWrittenPrograms(test *testing.T) {
	comparison := &viewContractNamesComparison{}
	comparison.install(test)
	test.Run("cycle", func(test *testing.T) {
		test.Parallel()
		record := comparison.lowerSource(test, viewContractNamesCycle)
		if record.views < 2 {
			test.Fatalf("%d views compared, want the casts to A and B", record.views)
		}
		holdsB, holdsA := viewContractNamesHolder(
			record.contracts,
			"toB",
		), viewContractNamesHolder(record.contracts, "toA")
		reachedFromA, reachedFromB := map[string]bool{}, map[string]bool{}
		referenceViewContractNames(record.contracts, holdsB, reachedFromA, map[ir.ViewContractId]bool{}, nil)
		referenceViewContractNames(record.contracts, holdsA, reachedFromB, map[ir.ViewContractId]bool{}, nil)
		if holdsA == 0 || holdsB == 0 || !reachedFromA["toA"] || !reachedFromB["toB"] {
			test.Fatalf(
				"A's contract %d reaches %v and B's %d reaches %v, not a cycle through both",
				holdsB,
				slices.Sorted(maps.Keys(reachedFromA)),
				holdsA,
				slices.Sorted(maps.Keys(reachedFromB)),
			)
		}
	})
	test.Run("diamond", func(test *testing.T) {
		test.Parallel()
		record := comparison.lowerSource(test, viewContractNamesDiamond)
		if record.views < 1 {
			test.Fatal("no view compared, want the cast to Top")
		}
		left, right := viewContractNamesHolder(
			record.contracts,
			"leftName",
		), viewContractNamesHolder(record.contracts, "rightName")
		if left == 0 || right == 0 {
			test.Fatalf("Left's contract %d and Right's %d, want both", left, right)
		}
		bottom := func(id ir.ViewContractId) ir.ViewContractId {
			for _, held := range record.contracts[id-1].Fields {
				if held.Name == "bottom" {
					return held.Contract
				}
			}
			return 0
		}
		if bottom(left) == 0 || bottom(left) != bottom(right) {
			test.Fatalf(
				"Left's bottom is contract %d and Right's %d, not one Bottom both reach",
				bottom(left),
				bottom(right),
			)
		}
	})
}

// viewContractNamesProgramShape is a source that may take a checked view: a cast to a named type, or a predicate.
var viewContractNamesProgramShape = regexp.MustCompile(`\bas [A-Z]|\): [a-z]+ is [A-Z]`)

// The names kept by component make the lie the walk made for every view of internal/oracle's corpus that may take
// one, every program under a path naming a view and every other whose source casts to a named type or declares a
// predicate, and every contract's names are the walk's. Mutant: as TestViewContractNamesAgreeWithTheWalk's.
//
// Not parallel: viewLieCompared changes every lowering in the package while it's set, and no parallel test runs
// beside a sequential one. Its subtests are parallel with one another, and the comparison goes off only once they're
// done.
func TestViewContractNamesKeepEveryLieOfTheCorpus(test *testing.T) {
	comparison := &viewContractNamesComparison{}
	comparison.install(test)
	names, viewWalkProgramsError := viewWalkPrograms()
	if viewWalkProgramsError != nil {
		test.Fatal(viewWalkProgramsError)
	}
	var programs []string
	for _, name := range names {
		if _, pinned := viewWalkPins[name]; pinned {
			continue
		}
		// Reads: internal/oracle/testdata/*.a
		// Reads: internal/oracle/testdata/*.ts
		source, readError := os.ReadFile(filepath.Join("../../internal/oracle/testdata", filepath.FromSlash(name)))
		if readError != nil {
			test.Fatal(readError)
		}
		if strings.Contains(strings.ToLower(name), "view") || viewContractNamesProgramShape.Match(source) {
			programs = append(programs, name)
		}
	}
	var viewed atomic.Int64
	var views atomic.Int64
	// Not parallel: viewed and views, which every program's subtest adds to and this test reads once the group,
	// which waits for all of them, returns.
	test.Run("programs", func(test *testing.T) {
		for _, name := range programs {
			test.Run(name, func(test *testing.T) {
				test.Parallel()
				path := filepath.Join("../../internal/oracle/testdata", filepath.FromSlash(name))
				loaded, loadError := load.Load([]string{path})
				if loadError != nil {
					return // A program that doesn't load makes no view.
				}
				if record := comparison.lower(test, path, loaded); record.views != 0 {
					viewed.Add(1)
					views.Add(int64(record.views))
				}
			})
		}
	})
	if viewed.Load() < 100 {
		test.Fatalf(
			"%d of %d programs compared a view, too few to stand for the corpus's views",
			viewed.Load(),
			len(programs),
		)
	}
	test.Logf("%d views of %d of %d programs compared", views.Load(), viewed.Load(), len(programs))
}

// viewContractNamesChain is a program whose contracts are a chain of size, each C holding the next, seen through
// size views, each V's head holding the first. The walk crossed the whole chain again for every view, size times
// size contracts; the names kept by component take each contract once and each view's names in one look.
func viewContractNamesChain(size int) string {
	var source strings.Builder
	source.WriteString("interface Node { readonly kind: number; readonly pos: number; }\n")
	for index := range size {
		if index+1 < size {
			fmt.Fprintf(&source, "interface C%d { readonly value: number; readonly next: C%d; }\n", index, index+1)
		} else {
			fmt.Fprintf(&source, "interface C%d { readonly value: number; }\n", index)
		}
		fmt.Fprintf(&source, "interface V%d extends Node { readonly kind: %d; readonly head: C0; }\n", index, index)
	}
	source.WriteString("function show(n: Node): void {\n")
	for index := range size {
		fmt.Fprintf(
			&source,
			"\tif (n.kind === %d) { const v = n as V%d; console.log(String(v.head.value)); }\n",
			index,
			index,
		)
	}
	source.WriteString("}\nconst v = { kind: 0, pos: 0, head: ")
	for range size - 1 {
		source.WriteString("{ value: 1, next: ")
	}
	source.WriteString("{ value: 1 }")
	source.WriteString(strings.Repeat(" }", size-1))
	source.WriteString(" };\nshow(v);\n")
	return source.String()
}

// The names kept by component take steps linear in the program, where the walk's visits were quadratic: on a chain of
// contracts seen through as many views, doubling the chain doubles the steps and quadruples the walk's visits. The
// steps are viewContractNameSteps' count, each contract and edge the components cross and each name a component or a
// lie takes in; the visits are the reference walk's, each contract it enters, over the same lowering.
//
// Not parallel: viewContractNameSteps and viewLieCompared count and change every lowering in the package while
// they're set, and no parallel test runs beside a sequential one.
func TestViewContractNamesTakeLinearSteps(test *testing.T) {
	comparison := &viewContractNamesComparison{}
	comparison.install(test)
	var steps atomic.Int64
	viewContractNameSteps.Store(&steps)
	test.Cleanup(func() { viewContractNameSteps.Store(nil) })
	measure := func(size int) (taken, visited int64) {
		steps.Store(0)
		comparison.visits.Store(0)
		record := comparison.lowerSource(test, viewContractNamesChain(size))
		if record.views < size {
			test.Fatalf("a chain of %d compared %d views, want one for each V", size, record.views)
		}
		return steps.Load(), comparison.visits.Load()
	}
	// Small, so the old walk's side costs nothing: the counts, not a clock, show the growth.
	const size = 16
	smallSteps, smallVisits := measure(size)
	largeSteps, largeVisits := measure(2 * size)
	test.Logf(
		"a chain of %d: %d steps, the walk's %d visits; of %d: %d steps, the walk's %d visits",
		size,
		smallSteps,
		smallVisits,
		2*size,
		largeSteps,
		largeVisits,
	)
	if 2*smallVisits < size*size || 2*largeVisits < 7*smallVisits {
		test.Fatalf(
			"the walk visited %d contracts at %d and %d at %d, not the quadratic walk this program was written to make",
			smallVisits,
			size,
			largeVisits,
			2*size,
		)
	}
	if 2*largeSteps > 5*smallSteps {
		test.Fatalf(
			"the names took %d steps at %d and %d at %d, against the walk's %d and %d visits: not linear",
			smallSteps,
			size,
			largeSteps,
			2*size,
			smallVisits,
			largeVisits,
		)
	}
}
