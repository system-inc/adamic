package lower

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// countTypeReachLowered is source lowered as main.ts, which must lower.
func countTypeReachLowered(t *testing.T, source string) *ir.Program {
	t.Helper()
	program, err := lowerSourceAs(t, source, ".ts")
	if err != nil {
		t.Fatalf("Lower: %v", err)
	}
	return program
}

// countTypeReachRow is the names of the functions key's row holds, sorted, and whether it has one.
func countTypeReachRow(program *ir.Program, key int) ([]string, bool) {
	row, present := program.FunctionTypeTargets[key]
	names := []string{}
	for _, function := range row {
		names = append(names, program.Functions[function].Name)
	}
	slices.Sort(names)
	return names, present
}

// countTypeReachFind is the first IR node in program, in Main and then in each function's body, that matching takes,
// with the name of the function holding it ("" for Main).
func countTypeReachFind(program *ir.Program, matching func(node any) bool) (any, string) {
	var found any
	inside := ""
	visit := func(name string) func(node any) bool {
		return func(node any) bool {
			if found == nil && matching(node) {
				found, inside = node, name
			}
			return found == nil
		}
	}
	walk(program.Main, visit(""))
	for _, function := range program.Functions {
		if found != nil {
			break
		}
		walk(function.Body, visit(function.Name))
	}
	return found, inside
}

// countTypeReachCallIn is the key of the first CallClosure in the function named name.
func countTypeReachCallIn(t *testing.T, program *ir.Program, name string) int {
	t.Helper()
	for _, function := range program.Functions {
		if function.Name != name {
			continue
		}
		key := 0
		walk(function.Body, func(node any) bool {
			if call, isCall := node.(ir.CallClosure); isCall && key == 0 {
				key = call.FunctionType
			}
			return key == 0
		})
		if key == 0 {
			t.Fatalf("%s holds no function-value call", name)
		}
		return key
	}
	t.Fatalf("the program has no function %s", name)
	return 0
}

// countTypeReachHasFunction fails t unless the program has a function named name.
func countTypeReachHasFunction(t *testing.T, program *ir.Program, name string) {
	t.Helper()
	if !slices.ContainsFunc(program.Functions, func(function ir.Function) bool { return function.Name == name }) {
		t.Fatalf("the program has no function %s, so the pin proves nothing", name)
	}
}

// countTypeReachRuleTwoSource passes passed to apply, which calls it through its parameter, a call the allocation flow
// graph bounds by apply's one caller, and holds kept, of the same type, without passing it anywhere (#wavembw).
const countTypeReachRuleTwoSource = `type Step = (n: number) => number;
function passed(n: number): number { return n + 1; }
function kept(n: number): number { return n * 2; }
function apply(f: Step, n: number): number { return f(n); }
const held: Step = kept;
console.log(String(apply(passed, 1)) + String(held === kept));
`

// A target every call of which the allocation flow graph bounds gets the closures reached at those calls: apply's
// call through f reaches passed's function value alone, so Step's row holds passed and not kept, though kept is as
// assignable to Step and is a function value too (count_types_reach.go's rule 2, #wavembw). Before the cut the row
// held both.
func TestCountTypeReachRowHoldsTheReachedClosuresAlone(t *testing.T) {
	t.Parallel()
	program := countTypeReachLowered(t, countTypeReachRuleTwoSource)
	countTypeReachHasFunction(t, program, "kept_value")
	key := countTypeReachCallIn(t, program, "apply")
	if row, present := countTypeReachRow(program, key); !present || !slices.Equal(row, []string{"passed_value"}) {
		t.Errorf("apply's call through f is keyed by a type whose row is %v (present %t), want passed's function value alone, [passed_value]", row, present)
	}
}

// countTypeReachRuleThreeSource calls Step through apply's parameter, which the graph bounds by one, and through box's
// property, which it can't bound, so Step's row is whole (#wavembw).
const countTypeReachRuleThreeSource = `type Step = (n: number) => number;
function one(n: number): number { return n + 1; }
function two(n: number): number { return n * 2; }
function apply(f: Step, n: number): number { return f(n); }
const box: { f: Step } = { f: two };
console.log(String(apply(one, 1) + box.f(2)));
`

// A target any call of which the graph can't bound keeps its whole row, every closure the checker holds assignable:
// Step's calls are apply's through f, which reaches one, and box.f's, which reads a property the graph doesn't
// follow, so Step's row holds two's function value, which only box.f's call reaches, and the equality hook finds it
// the row the whole matrix gives (countTypeRows with no cut), as it does every rule 3 row (count_types_reach.go's rule
// 3, #wavembw). Mutant (count-types-reach.mutants.md, A): rule 3 narrowed to the known calls' reach, and the row loses
// two's function value. Not parallel: countTypeReachCompare reaches every lowering in the package while it's set.
func TestCountTypeReachWholeRowWhereACallIsUnbounded(t *testing.T) {
	comparison, failures := countTypeReachComparing(t)
	program := countTypeReachLowered(t, countTypeReachRuleThreeSource)
	key := countTypeReachCallIn(t, program, "apply")
	calls := 0
	for _, call := range countTypeCalls(program) {
		if call.key == key {
			calls++
		}
	}
	if calls != 2 {
		t.Fatalf("%d calls are keyed by apply's Step, want apply's and box.f's", calls)
	}
	if found := failures(); len(found) != 0 || comparison.compared.Load() == 0 {
		t.Fatalf("the equality hook compared %d rows and found these wrong:\n%s", comparison.compared.Load(), strings.Join(found, "\n"))
	}
	if row, present := countTypeReachRow(program, key); !present || !slices.Contains(row, "one_value") || !slices.Contains(row, "two_value") {
		t.Errorf("Step's row is %v (present %t), want its whole row, one's and two's function values among it", row, present)
	}
}

// A closure the program calls only through a call it synthesizes stays in the row that call reads (Compiler's pin on
// #wavembw): forEach's callback through ArrayVisit's CallbackType, a sort's comparator through ArraySort's, and a bound
// function through its wrapper's invoke, a CallClosure the bind made. Mutant: the walk misses one of those calls, and
// its key, called by nothing the walk sees, gets no row.
func TestCountTypeReachKeepsASynthesizedCallsTargets(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, source string
		// key is the synthesized call's key and its targets' names, read off the lowered program.
		key func(t *testing.T, program *ir.Program) (int, []string)
	}{
		{"forEach", "const seen: number[] = [];\nfunction visit(value: number): void { seen.push(value); }\n[1, 2].forEach(visit);\nconsole.log(String(seen.length));\n",
			func(t *testing.T, program *ir.Program) (int, []string) {
				visit, _ := countTypeReachFind(program, func(node any) bool { _, is := node.(ir.ArrayVisit); return is })
				if visit == nil {
					t.Fatal("forEach lowered to no ArrayVisit")
				}
				return visit.(ir.ArrayVisit).CallbackType, []string{"visit_value"}
			}},
		{"sort", "const order = (left: number, right: number): number => left - right;\nconst values = [3, 1, 2];\nvalues.sort(order);\nconsole.log(values.join(','));\n",
			func(t *testing.T, program *ir.Program) (int, []string) {
				sort, _ := countTypeReachFind(program, func(node any) bool {
					sort, is := node.(ir.ArraySort)
					return is && sort.Callback != nil
				})
				if sort == nil {
					t.Fatal("sort lowered to no ArraySort with a callback")
				}
				targets := program.ClosureTargets(sort.(ir.ArraySort))
				if targets.Unknown || len(targets.Functions) != 1 {
					t.Fatalf("the sort's comparator is %+v, not one known closure", targets)
				}
				return sort.(ir.ArraySort).CallbackType, []string{program.Functions[targets.Functions[0]].Name}
			}},
		{"bind", "type Unary = (x: number) => number;\nfunction one(x: number): number { return x + 1; }\nconst unary: Unary = one;\nconst bound = unary.bind(undefined);\nconsole.log(String(bound(1)));\n",
			func(t *testing.T, program *ir.Program) (int, []string) {
				invoke, _ := countTypeReachFind(program, func(node any) bool {
					call, is := node.(ir.CallClosure)
					return is && call.Bound
				})
				if invoke == nil {
					t.Fatal("the bind lowered to no bound invoke")
				}
				return invoke.(ir.CallClosure).FunctionType, []string{"one_value"}
			}},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			program := countTypeReachLowered(t, row.source)
			key, wanted := row.key(t, program)
			held, present := countTypeReachRow(program, key)
			for _, name := range wanted {
				if !present || !slices.Contains(held, name) {
					t.Errorf("the synthesized call's key has row %v (present %t), which doesn't hold %s", held, present, name)
				}
			}
		})
	}
}

// countTypeReachHandBuilt is a lowering built by hand over a small program's types: function 0, f's function value,
// with its closure record, and function 1, caller, whose body holds calls. It gives the lowering and Step, the
// function type f is held as, which no call in caller's empty body is keyed by.
func countTypeReachHandBuilt(t *testing.T) (*lowering, *checker.Type) {
	t.Helper()
	program, check, _ := viewedElementsProgram(t, writeAgreementSource(t, "main.ts", "type Step = (n: number) => number;\nfunction f(n: number): number { return n; }\nconst held: Step = f;\nconsole.log(String(held(1)));\n"))
	entry := program.Files()[0]
	function := countTypeClassesDeclared(t, check, entry, ast.KindFunctionDeclaration, "f")
	step := countTypeClassesDeclared(t, check, entry, ast.KindVariableDeclaration, "held")
	if !check.IsTypeAssignableTo(function, step) {
		t.Fatalf("f's %s isn't assignable to %s", check.TypeToString(function), check.TypeToString(step))
	}
	result := &ir.Program{
		Locals:    []ir.Local{{Name: "n", Type: ir.Number, Function: 0}},
		Functions: []ir.Function{{Name: "f_value", Parameters: []int{0}, Returns: ir.Number, Closure: true, Body: []ir.Statement{ir.Return{Value: ir.Read{Local: 0, Of: ir.Number}}}}, {Name: "caller"}},
	}
	lowering := &lowering{program: program, checker: check, result: result, this: -1, functionIndex: -1}
	lowering.closureRecords = []closureRecord{{proven: function, function: 0}}
	return lowering, step
}

// countTypeReachLateCall is a call of f's function value keyed by step, which caller's body takes.
func countTypeReachLateCall(step *checker.Type) ir.Statement {
	return ir.Evaluate{Value: ir.CallClosure{Closure: ir.MakeClosure{Function: 0}, Arguments: []ir.Expression{ir.NumberConstant{Value: 1}}, FunctionType: int(step.Id()), Returns: ir.Number}}
}

// A target no call is keyed by gets no row, and is recorded as uncalled; the same target with a call keyed by it gets
// the closure that call reaches (count_types_reach.go's rule 1, #wavembw).
func TestCountTypeReachGivesAnUncalledTargetNoRow(t *testing.T) {
	t.Parallel()
	uncalled, step := countTypeReachHandBuilt(t)
	if err := uncalled.countTypeTargets(map[int]*checker.Type{int(step.Id()): step}); err != nil {
		t.Fatalf("countTypeTargets: %v", err)
	}
	if row, present := uncalled.result.FunctionTypeTargets[int(step.Id())]; present {
		t.Errorf("Step, which no call is keyed by, has row %v", row)
	}
	if !uncalled.uncalledCountTargets[int(step.Id())] {
		t.Errorf("Step isn't recorded as uncalled: %v", uncalled.uncalledCountTargets)
	}
	called, step := countTypeReachHandBuilt(t)
	called.result.Functions[1].Body = []ir.Statement{countTypeReachLateCall(step)}
	if err := called.countTypeTargets(map[int]*checker.Type{int(step.Id()): step}); err != nil {
		t.Fatalf("countTypeTargets: %v", err)
	}
	if row := called.result.FunctionTypeTargets[int(step.Id())]; !slices.Equal(row, []int{0}) {
		t.Errorf("Step, called with f's function value, has row %v, want [0]", row)
	}
	if called.uncalledCountTargets[int(step.Id())] {
		t.Error("Step, called, is recorded as uncalled")
	}
}

// A call made after countTypeTargets ran, keyed by a target it saw no call of and gave no row, stops the lowering at
// its end with checkCountTargetsCalled's words, naming the function the call is in; with no such call it doesn't
// stop (#wavembw). Mutant (count-types-reach.mutants.md, B): the check dropped, and the late call is let through.
func TestCountTargetsCalledStopsALateCall(t *testing.T) {
	t.Parallel()
	lowering, step := countTypeReachHandBuilt(t)
	if err := lowering.countTypeTargets(map[int]*checker.Type{int(step.Id()): step}); err != nil {
		t.Fatalf("countTypeTargets: %v", err)
	}
	if err := lowering.checkCountTargetsCalled(); err != nil {
		t.Fatalf("no late call, yet checkCountTargetsCalled stopped: %v", err)
	}
	lowering.result.Functions[1].Body = []ir.Statement{countTypeReachLateCall(step)}
	err := lowering.checkCountTargetsCalled()
	var gap *NotYet
	if want := countTypeLateCallWords + ", in caller"; !errors.As(err, &gap) || gap.What != want {
		t.Fatalf("a call keyed by an uncalled target after the count: got %v, want a NotYet %q", err, want)
	}
}

// A call keyed by a target whose row countTypeTargets cut to its calls' reach, made to reach a closure the walk didn't
// see it reach once the rows were written, stops the lowering at its end with checkCountTargetsCalled's words, naming
// the function the call is in; the same call reaching what it did doesn't stop (#wavembw). Mutant
// (count-types-reach.mutants.md, D): the reach asked again dropped, and the grown call is let through, its row lacking
// the closure it now runs.
func TestCountTargetsCalledStopsAGrownReach(t *testing.T) {
	t.Parallel()
	lowering, step := countTypeReachHandBuilt(t)
	lowering.result.Functions[1].Body = []ir.Statement{countTypeReachLateCall(step)}
	if err := lowering.countTypeTargets(map[int]*checker.Type{int(step.Id()): step}); err != nil {
		t.Fatalf("countTypeTargets: %v", err)
	}
	if row := lowering.result.FunctionTypeTargets[int(step.Id())]; !slices.Equal(row, []int{0}) {
		t.Fatalf("Step's row is %v, want the walk's reach, f's function value alone, [0]", row)
	}
	if err := lowering.checkCountTargetsCalled(); err != nil {
		t.Fatalf("the call reaches what the walk found, yet checkCountTargetsCalled stopped: %v", err)
	}
	// A closure flow planted after the count: the call now reaches a function value the walk never saw.
	lowering.result.Functions = append(lowering.result.Functions, ir.Function{Name: "planted_value", Parameters: []int{0}, Returns: ir.Number, Closure: true, Body: []ir.Statement{ir.Return{Value: ir.Read{Local: 0, Of: ir.Number}}}})
	lowering.result.Functions[1].Body = []ir.Statement{ir.Evaluate{Value: ir.CallClosure{Closure: ir.MakeClosure{Function: 2}, Arguments: []ir.Expression{ir.NumberConstant{Value: 1}}, FunctionType: int(step.Id()), Returns: ir.Number}}}
	err := lowering.checkCountTargetsCalled()
	var gap *NotYet
	if want := countTypeGrownReachWords + ", in caller"; !errors.As(err, &gap) || gap.What != want {
		t.Fatalf("a call whose reach grew after the count: got %v, want a NotYet %q", err, want)
	}
}

// countTypeReachComparing sets countTypeReachCompare for the test, comparing every row, and gives the comparison and
// the failures it heard.
func countTypeReachComparing(t *testing.T) (*countTypeReachComparison, func() []string) {
	t.Helper()
	var mutex sync.Mutex
	var failures []string
	comparison := &countTypeReachComparison{failed: func(failure string) {
		mutex.Lock()
		defer mutex.Unlock()
		failures = append(failures, failure)
	}}
	countTypeReachCompare.Store(comparison)
	t.Cleanup(func() { countTypeReachCompare.Store(nil) })
	return comparison, func() []string {
		mutex.Lock()
		defer mutex.Unlock()
		return slices.Clone(failures)
	}
}

// Rule 2 keeps a reached closure only where the checker holds it assignable: in a lowering built by hand, Step's two
// calls reach f's function value, assignable to Step, and shout's, of (s: string) => string, which isn't, and Step's
// row holds f's alone, as the whole row does (Performance's mutant on wall 10 head 2). No source road is known to put a
// closure into a call it isn't assignable to: a cast from unknown to a function type is refused, and method
// bivariance passes the checker. Mutant (count-types-reach.mutants.md, C): the filter dropped, and Step's row holds
// shout's function value too.
func TestCountTypeReachKeepsOnlyAssignableReachedClosures(t *testing.T) {
	t.Parallel()
	program, check, _ := viewedElementsProgram(t, writeAgreementSource(t, "main.ts", "type Step = (n: number) => number;\nfunction f(n: number): number { return n; }\nfunction shout(s: string): string { return s; }\nconst held: Step = f;\nconsole.log(String(held(1)) + shout('a'));\n"))
	entry := program.Files()[0]
	function := countTypeClassesDeclared(t, check, entry, ast.KindFunctionDeclaration, "f")
	shout := countTypeClassesDeclared(t, check, entry, ast.KindFunctionDeclaration, "shout")
	step := countTypeClassesDeclared(t, check, entry, ast.KindVariableDeclaration, "held")
	if !check.IsTypeAssignableTo(function, step) || check.IsTypeAssignableTo(shout, step) {
		t.Fatalf("f's %s isn't assignable to %s, or shout's %s is, so nothing here is filtered", check.TypeToString(function), check.TypeToString(step), check.TypeToString(shout))
	}
	call := func(target int) ir.Statement {
		return ir.Evaluate{Value: ir.CallClosure{Closure: ir.MakeClosure{Function: target}, Arguments: []ir.Expression{ir.NumberConstant{Value: 1}}, FunctionType: int(step.Id()), Returns: ir.Number}}
	}
	result := &ir.Program{
		Locals: []ir.Local{{Name: "n", Type: ir.Number, Function: 0}, {Name: "s", Type: ir.String, Function: 1}},
		Functions: []ir.Function{
			{Name: "f_value", Parameters: []int{0}, Returns: ir.Number, Closure: true, Body: []ir.Statement{ir.Return{Value: ir.Read{Local: 0, Of: ir.Number}}}},
			{Name: "shout_value", Parameters: []int{1}, Returns: ir.String, Closure: true, Body: []ir.Statement{ir.Return{Value: ir.Read{Local: 1, Of: ir.String}}}},
			{Name: "caller", Body: []ir.Statement{call(0), call(1)}},
		},
	}
	lowering := &lowering{program: program, checker: check, result: result, this: -1, functionIndex: -1}
	lowering.closureRecords = []closureRecord{{proven: function, function: 0}, {proven: shout, function: 1}}
	if err := lowering.countTypeTargets(map[int]*checker.Type{int(step.Id()): step}); err != nil {
		t.Fatalf("countTypeTargets: %v", err)
	}
	if reached := lowering.reachedCountTargets[int(step.Id())]; !reached[0] || !reached[1] {
		t.Fatalf("the walk's reach at Step's calls is %v, want f's and shout's function values, 0 and 1", reached)
	}
	if row := lowering.result.FunctionTypeTargets[int(step.Id())]; !slices.Equal(row, []int{0}) {
		t.Errorf("Step's row is %v, want f's function value alone, [0]: shout's isn't assignable to Step", row)
	}
}

// countTypeReachShardCount is how many top-level tests share the equality hook's corpus comparison. One test lowering
// every program passed in 108 s against the 60 s unit budget and turned chg_70hxp33k red, so it's split into six,
// about 18 s each by that measure.
const countTypeReachShardCount = 6

// countTypeReachCorpusPrograms is the cycle finder's equality corpus less its Program stress inputs, as the corpus's
// ordinary mode leaves their Program region out (cycleProgramStressInputs).
func countTypeReachCorpusPrograms() ([]string, error) {
	paths, err := cycleComparisonInputs()
	if err != nil {
		return nil, err
	}
	var programs []string
	for _, path := range paths {
		if !cycleProgramStressInputs[path] {
			programs = append(programs, path)
		}
	}
	return programs, nil
}

// countTypeReachShardPrograms is the programs in shard, those nameShard puts in it, as it divides the cycle finder's
// inputs.
func countTypeReachShardPrograms(programs []string, shard uint64) []string {
	var selected []string
	for _, path := range programs {
		if nameShard(path, countTypeReachShardCount) == shard {
			selected = append(selected, path)
		}
	}
	return selected
}

// With countTypeReachCompare set, every program of the cycle finder's equality corpus lowers with every row it gets
// compared to the whole matrix: a rule 2 row a subset of its whole row, dropping no closure a call keyed by its target
// reaches, and a rule 3 row equal to it (#wavembw, Performance's ask 1 on wall 10 head 2). A program the loader or the
// lowering refuses has its rows compared as far as countTypeTargets ran. This lowers one shard's share, for
// TestCountTypeReachMatchesTheWholeMatrixOnTheCorpusShard0 to 5 in count_types_reach_shards_test.go, and logs its own
// compared rows and programs; TestCountTypeReachShardsCoverEveryProgram holds the shards to every program exactly
// once. Its programs lower in parallel with each other alone, and the hook goes off only once they're done.
func runCountTypeReachShard(t *testing.T, shard uint64) {
	t.Helper()
	comparison, failures := countTypeReachComparing(t)
	programs, err := countTypeReachCorpusPrograms()
	if err != nil {
		t.Fatal(err)
	}
	selected := countTypeReachShardPrograms(programs, shard)
	t.Run("corpus", func(t *testing.T) {
		for _, path := range selected {
			t.Run(path, func(t *testing.T) {
				t.Parallel()
				absolute, err := filepath.Abs(filepath.Join("../..", path))
				if err != nil {
					t.Fatal(err)
				}
				loaded, err := load.Load([]string{absolute})
				if err != nil {
					return
				}
				_, _ = Lower(t.Context(), loaded)
			})
		}
	})
	found := failures()
	if len(found) != 0 {
		t.Fatalf("the comparison found %d rows the cut made wrong in shard %d, the first:\n%s", len(found), shard, strings.Join(found[:min(20, len(found))], "\n"))
	}
	if comparison.compared.Load() == 0 {
		t.Fatalf("shard %d of the corpus compared no row", shard)
	}
	t.Logf("compared %d rows over %d programs in shard %d of %d, %d reached closures filtered as not assignable", comparison.compared.Load(), len(selected), shard, countTypeReachShardCount, comparison.filtered.Load())
}
