package lower

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// viewSitesCasts makes three casts into checked views, Other's first, in .ts, which keeps a cast's first tag checked
// where .a refuses a downcast whose checks no proof erases. either.b, read at the top level after them, has the
// union One | Two for its receiver, and nothing lowers it before One's view: Other's walk judges it unchecked, One's
// viewSchema then adds One:b, and One's walk must ask it again and register the union's key for b, as job J-rs9qqfx's
// probe showed: at One's view the whole walk adds the union's b with b written once and last judged at none.
const viewSitesCasts = `interface Base {readonly kind:'one'|'two'|'other'}
interface One extends Base {readonly kind:'one';readonly b:number}
interface Two extends Base {readonly kind:'two';readonly b:number}
interface Other extends Base {readonly kind:'other';readonly c:number}
const other={kind:'other' as const,c:3};
const otherHeld:Base=other;
console.log(String((otherHeld as Other).c));
const one={kind:'one' as const,b:5};
const oneHeld:Base=one;
const viewed:One=oneHeld as One;
const two={kind:'two' as const,b:7};
const twoHeld:Base=two;
const pick:boolean=String(one.b)==="5";
const either:One|Two=pick?viewed:twoHeld as Two;
console.log(String(either.b));
`

// viewSitesTwoWrites writes a checked object field twice, on lines 5 and 6, so its view has two
// accesses to refuse. Each is a logical write, which keeps its stop: the source-slot certificate admits
// only a plain = (#2msw6t8).
const viewSitesTwoWrites = `interface Base {readonly kind:'box'|'other'}
interface Box extends Base {readonly kind:'box';child:{ready:boolean}}
const raw={kind:'box' as const,child:{ready:true,other:42}};
const held:Base=raw;const view=held as Box;
view.child&&={ready:true};
view.child&&={ready:false};
console.log(String(raw.child.other));
`

// A program's site index is built once however many casts it makes into checked views, which is the
// work #q1hyhzc took off: view walked every node of every module at each one. Mutant: the index built
// again at every view, and this counts three.
//
// Not parallel: viewSiteIndexBuilds counts every build in the package while it's set, and no parallel
// test runs beside a sequential one.
func TestViewSiteIndexIsBuiltOncePerLowering(test *testing.T) {
	var builds atomic.Int64
	viewSiteIndexBuilds.Store(&builds)
	defer viewSiteIndexBuilds.Store(nil)
	keyed, lowerKeyedError := lowerKeyed(test, writeAgreementSource(test, "main.ts", viewSitesCasts))
	if lowerKeyedError != nil {
		test.Fatal(lowerKeyedError)
	}
	if len(keyed.lowering.viewSources) < 3 {
		test.Fatalf("the fixture made %d views, not its three casts", len(keyed.lowering.viewSources))
	}
	if built := builds.Load(); built != 1 {
		test.Fatalf("%d views built the site index %d times", len(keyed.lowering.viewSources), built)
	}
}

// An access found unchecked is asked again once a key of its name is added: either.b, unchecked at Other's
// view, is checked through its union once One's view registers One:b, and One's walk registers the union's
// own key for b, as the whole walk does at that call. Mutant: the dirty-name recheck skipped, so only a name never
// judged is asked, either.b stays unchecked at One's walk, and this and TestViewWalkIndexedAgreesWithWhole_1, the shard
// holding pins/casts.ts, go red.
//
// Not parallel: it lowers with viewWalkCompare on, so One's walk is held to the whole walk's at that call, which
// tells the recheck was made at the call that owes it, not only that the key exists by the time lowering ends.
func TestViewSiteAskedAgainWhenItsNameGainsAKey(test *testing.T) {
	viewWalkCompare.Store(true)
	defer viewWalkCompare.Store(false)
	var keyed keyedProgram
	var lowerKeyedError error
	func() {
		defer func() {
			if failure := recover(); failure != nil {
				test.Fatalf("%v", failure)
			}
		}()
		keyed, lowerKeyedError = lowerKeyed(test, writeAgreementSource(test, "main.ts", viewSitesCasts))
	}()
	if lowerKeyedError != nil {
		test.Fatal(lowerKeyedError)
	}
	// The premise: Other's view comes before One's, so x.b was judged before One:b was a key.
	order := map[string]int{}
	for index, source := range keyed.lowering.viewSources {
		if _, found := order[keyed.lowering.checker.TypeToString(source.target)]; !found {
			order[keyed.lowering.checker.TypeToString(source.target)] = index
		}
	}
	otherAt, otherFound := order["Other"]
	oneAt, oneFound := order["One"]
	if !otherFound || !oneFound || otherAt > oneAt {
		test.Fatalf("the fixture's views aren't Other's before One's: %v", order)
	}
	var receiver *checker.Type
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindPropertyAccessExpression &&
			node.Name().Text() == "b" &&
			ast.IsIdentifier(node.AsPropertyAccessExpression().Expression) &&
			node.AsPropertyAccessExpression().Expression.Text() == "either" {
			receiver = keyed.lowering.checker.GetTypeAtLocation(node.AsPropertyAccessExpression().Expression)
		}
		node.ForEachChild(visit)
		return false
	}
	keyed.entry.AsNode().ForEachChild(visit)
	if receiver == nil || receiver.Flags()&checker.TypeFlagsUnion == 0 {
		test.Fatal("the fixture has no either.b through a union receiver")
	}
	if !keyed.lowering.result.CheckedFields[ir.CheckedFieldKey(int(receiver.Id()), "b")] {
		test.Fatalf(
			"either.b through %s isn't checked: One's view registered One:b after Other's walk judged x.b, and nothing asked it again",
			keyed.lowering.checker.TypeToString(receiver),
		)
	}
}

// Of two accesses a view refuses, the error names the first in the modules' preorder, as the whole walk
// did: the write on line 5, not the one on line 6. Mutant: the indexed walk going on past a refusal and
// keeping the last.
func TestViewRefusesItsFirstSiteInPreorder(test *testing.T) {
	test.Parallel()
	// Since #5qx6qv4 the view walk holds a write's stop for the statement nearest it, so in .a the cast's own
	// refusal answers first, at 4:32. The held stops' order, the first in the walk's preorder, is pinned by
	// TestSourceSlotPendingViewWriteStopsHeldTheSameWay's "two writes, the first fires".
	_, lowerSourceError := lowerSource(test, viewSitesTwoWrites)
	var refused *Refused
	if !errors.As(lowerSourceError, &refused) ||
		!strings.Contains(refused.What, "a downcast from Base to Box in .a whose checks no proof erases") {
		test.Fatalf("got %v, want the .a cast refused", lowerSourceError)
	}
	if !strings.Contains(refused.Where, "main.a:4:") {
		test.Fatalf("refused at %s, not the cast's line 4", refused.Where)
	}
}

// viewWalkShardCount is how many top-level tests share the view walk comparison. One test lowering every program
// ran 66.2 s against the 60 s unit budget on a loaded box and turned chg_7mkgh1z5 red, which never touched lowering,
// so #sq4myx1 split it into four, about 1050 programs and 17 s each by that measure.
const viewWalkShardCount = 4

// viewWalkPins are the pins' own programs, by the name their shard is chosen by. Their shard writes each to a
// temporary directory under its base name, and pins/ keeps them apart from the corpus's own casts.ts and writes.a.
var viewWalkPins = map[string]string{"pins/casts.ts": viewSitesCasts, "pins/writes.a": viewSitesTwoWrites}

// viewWalkPrograms names every program the view walk comparison lowers: the pins', then every .a and .ts program of
// internal/oracle's corpus by its slash-separated path under internal/oracle/testdata.
func viewWalkPrograms() ([]string, error) {
	names := slices.Sorted(maps.Keys(viewWalkPins))
	// load.Load follows each program's imports, which leave the corpus for eleven files: the stage-1 parser and scanner
	// (program_region's parse.a and context.a), stage3/host/fs_directory.a (node_fs_directory_*.a) and
	// internal/load/node_fs_file_system.a (optional_widening_refused's node_fs_file_*.a).
	// Reads: internal/oracle/testdata/*.a
	// Reads: internal/oracle/testdata/*.ts
	// Reads: stage1/typescript/parser/*.ts
	// Reads: stage1/typescript/scanner/*.ts
	// Reads: stage3/host/fs_directory.a
	// Reads: internal/load/node_fs_file_system.a
	walkError := filepath.WalkDir("../oracle/testdata", func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		// A .d.ts is no program, only declarations another file names.
		if !entry.IsDir() &&
			(filepath.Ext(path) == ".a" || filepath.Ext(path) == ".ts" && !strings.HasSuffix(path, ".d.ts")) {
			names = append(names, strings.TrimPrefix(filepath.ToSlash(path), "../oracle/testdata/"))
		}
		return nil
	})
	return names, walkError
}

// viewWalkShardPrograms is the programs of names in shard, those nameShard puts in it, as it divides the cycle
// finder's inputs.
func viewWalkShardPrograms(names []string, shard uint64) []string {
	var selected []string
	for _, name := range names {
		if nameShard(name, viewWalkShardCount) == shard {
			selected = append(selected, name)
		}
	}
	return selected
}

// With viewWalkCompare on, every view under no type mapper runs the whole walk and the indexed walk from
// one state and panics where their refusal, getters, CheckedFields or PlainReceivers differ. The comparison
// lowers every .a and .ts program of internal/oracle's corpus, the one internal/split's analysis is exercised
// over, the widest set of views the repository holds, and the pins' own programs, so a mutant the corpus never
// meets still meets them. This lowers one shard's share, for TestViewWalkIndexedAgreesWithWhole_0 to _3 in
// view_walk_shards_test.go. Each shard logs its own "N of M programs lowered with views", and the four sum to
// what the one test logged before #sq4myx1 split it, 211 of 4215 programs on chg_7mkgh1z5;
// TestViewWalkShardsCoverEveryProgram holds the shards to every program exactly once.
//
// Its subtests are parallel with one another, and the switch goes off only once they're done.
func runViewWalkShard(test *testing.T, shard uint64) {
	test.Helper()
	viewWalkCompare.Store(true)
	test.Cleanup(func() { viewWalkCompare.Store(false) })
	names, viewWalkProgramsError := viewWalkPrograms()
	if viewWalkProgramsError != nil {
		test.Fatal(viewWalkProgramsError)
	}
	programs := viewWalkShardPrograms(names, shard)
	var viewed atomic.Int64
	// Not parallel: the group holds its parallel programs until each has run, and the shard reads viewed, the count
	// they add to, only once the group returns.
	test.Run("programs", func(test *testing.T) {
		for _, name := range programs {
			test.Run(name, func(test *testing.T) {
				test.Parallel()
				path := filepath.Join("../oracle/testdata", filepath.FromSlash(name))
				if source, pinned := viewWalkPins[name]; pinned {
					path = writeAgreementSource(test, filepath.Base(name), source)
				}
				loaded, loadError := load.Load([]string{path})
				if loadError != nil {
					return // A program that doesn't load makes no view.
				}
				defer func() {
					if failure := recover(); failure != nil {
						test.Fatalf("%s: %v", path, failure)
					}
				}()
				if program, lowerError := Lower(
					context.Background(),
					loaded,
				); lowerError == nil && len(program.ViewOrigins) != 0 {
					viewed.Add(1)
				}
			})
		}
	})
	if viewed.Load() == 0 {
		test.Fatalf("no program of shard %d lowered with a view, so nothing was compared", shard)
	}
	test.Logf(
		"%d of %d programs lowered with views in shard %d of %d, each walk compared",
		viewed.Load(),
		len(programs),
		shard,
		viewWalkShardCount,
	)
}
