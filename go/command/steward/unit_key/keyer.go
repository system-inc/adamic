package unit_key

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// Policy is the gate's policy files, each as the base holds it and as the candidate holds it. A unit's reads, its
// compilers and the waits its settle follows are the union of the two: a candidate's lines only add, so a change can
// declare a read of its own and never hide one the base declared. A file that is empty or nil declares nothing, and so
// does a compiler map with no packages object or a product order with no waits object, but a tree with a product test
// needs the candidate's compiler map and product order to declare theirs (refuseMissingPolicy).
type Policy struct {
	BaseExecutors         []byte
	CandidateExecutors    []byte
	BaseCompilerMap       []byte
	CandidateCompilerMap  []byte
	BaseProductOrder      []byte
	CandidateProductOrder []byte
}

// A Keyer keys the units of one judged tree. Open reads what every unit shares once, the index and the whole listing of
// the tree's packages, and each package's closure is read the first time it is asked and kept. It is safe for
// concurrent use.
type Keyer struct {
	tree      *Tree
	listing   *listing
	executors []executorsSource
	compilers map[string][]string
	// waits are the product order's waits by the product test that waits, the base's and the candidate's together, and
	// directories the directory of each package of the tree, the packages a wait can bring in (settledPackages).
	waits       map[string][]string
	directories map[string]bool
	floor       *build_floor.Floor

	// inventoried are the compilers whose guard-only lines leave their consumers' keys, InventoriedCompilers as Open
	// sets them.
	inventoried map[string]bool
	// keepsEveryLine are the packages that keep every line of their compilers, ConsumersKeepingEveryLine as Open sets
	// them.
	keepsEveryLine map[string]bool

	run Runner

	mutex      sync.Mutex
	closures   map[string]*packageClosure
	owned      map[string][]string
	moduleKeys map[string]moduleKeying
	folders    map[string][][2]string

	// The module graph the tree's builds run in (graphOf) and what go selects in it (selected), each asked once.
	graphOnce      sync.Once
	graphWork      bool
	graphRefusal   *moduleRefusal
	graphFilesOnce sync.Once
	graphFilesSet  map[string]bool
	selectionOnce  sync.Once
	selection      module_graph.Selection
	selectionError error
}

// An executorsSource is one executors.txt's reads lines by package directory.
type executorsSource struct {
	entries map[string]readsEntry
}

// Open reads the tree at root: its index (OpenTree), the listing go gives of every package a test binary links, and the
// policy's reads lines, compiler maps and product orders. It refuses a tree that isn't its commit, a tree with a
// product test and no compiler map or product order of its own, a policy file that doesn't read, and a listing go can't
// give.
func Open(root string, run Runner, policy Policy) (*Keyer, error) {
	tree, treeError := OpenTree(root, run)
	if treeError != nil {
		return nil, treeError
	}
	if missingError := refuseMissingPolicy(tree, policy); missingError != nil {
		return nil, missingError
	}
	held, listingError := readListing(tree.Root(), run)
	if listingError != nil {
		return nil, listingError
	}
	baseline, baselineError := build_floor.DefaultBaseline()
	if baselineError != nil {
		return nil, fmt.Errorf("the build floor's baseline: %w", baselineError)
	}
	keyer := &Keyer{
		tree:        tree,
		listing:     held,
		run:         run,
		compilers:   map[string][]string{},
		waits:       map[string][]string{},
		directories: map[string]bool{},
		closures:    map[string]*packageClosure{},
		moduleKeys:  map[string]moduleKeying{},
		floor: build_floor.New(
			build_floor.Checkout{Root: tree.Root(), Tracked: tree.Paths(), Value: tree.PathValue},
			baseline,
		),
	}
	keyer.inventoried = map[string]bool{}
	for _, compiler := range InventoriedCompilers {
		keyer.inventoried[compiler] = true
	}
	keyer.keepsEveryLine = map[string]bool{}
	for _, consumer := range ConsumersKeepingEveryLine {
		keyer.keepsEveryLine[consumer] = true
	}
	for _, source := range []struct {
		name    string
		content []byte
	}{
		{"the base's " + reads_lines.ExecutorsPath, policy.BaseExecutors},
		{"the candidate's " + reads_lines.ExecutorsPath, policy.CandidateExecutors},
	} {
		entries, entriesError := readsEntries(source.name, source.content)
		if entriesError != nil {
			return nil, entriesError
		}
		keyer.executors = append(keyer.executors, executorsSource{entries: entries})
	}
	for _, source := range []struct {
		name    string
		content []byte
	}{
		{"the base's " + compiler_census.MapPath, policy.BaseCompilerMap},
		{"the candidate's " + compiler_census.MapPath, policy.CandidateCompilerMap},
	} {
		compilers, compilersError := mappedCompilers(source.name, source.content)
		if compilersError != nil {
			return nil, compilersError
		}
		for directory, dependencies := range compilers {
			keyer.compilers[directory] = append(keyer.compilers[directory], dependencies...)
		}
	}
	for _, source := range []struct {
		name    string
		content []byte
	}{
		{"the base's " + ProductOrderPath, policy.BaseProductOrder},
		{"the candidate's " + ProductOrderPath, policy.CandidateProductOrder},
	} {
		waits, waitsError := settleWaits(source.name, source.content)
		if waitsError != nil {
			return nil, waitsError
		}
		for test, waited := range waits {
			keyer.waits[test] = append(keyer.waits[test], waited...)
		}
	}
	// The listing holds every package a test binary links, the standard library's and other modules' too, which are no
	// directory of the tree, and each package's test variants, which are its directory again: those are left out by
	// name, and a package of the tree whose directory can't be named refuses, so no wait into it is dropped unsaid.
	for _, listed := range held.ordered {
		if !keyer.treePackage(listed) {
			continue
		}
		directory, directoryError := keyer.directoryOf(listed.ImportPath)
		if directoryError != nil {
			return nil, fmt.Errorf("a package a product order's wait can name: %w", directoryError)
		}
		keyer.directories[directory] = true
	}
	return keyer, nil
}

// mappedCompilers are a compiler map's packages, each directory with the directories its tests depend on, nil when it
// declares none: a file that is empty or nil, or whose JSON holds no packages object. One that isn't the map's JSON
// refuses.
func mappedCompilers(name string, content []byte) (map[string][]string, error) {
	if len(content) == 0 {
		return nil, nil
	}
	var compilerMap compiler_census.CompilerMap
	if decodeError := json.Unmarshal(content, &compilerMap); decodeError != nil {
		return nil, fmt.Errorf("%s isn't the compiler map's JSON: %w", name, decodeError)
	}
	return compilerMap.Packages, nil
}

// Tree is the tree the keyer keys.
func (keyer *Keyer) Tree() *Tree {
	return keyer.tree
}

// Module is the import path of the tree's module.
func (keyer *Keyer) Module() string {
	return keyer.listing.module
}

// Packages are the import paths of the tree's own packages that have tests, sorted: each has a unit.
func (keyer *Keyer) Packages() []string {
	var packages []string
	for _, listed := range keyer.listing.ordered {
		if keyer.treePackage(listed) && len(listed.TestGoFiles)+len(listed.XTestGoFiles) > 0 {
			packages = append(packages, listed.ImportPath)
		}
	}
	slices.Sort(packages)
	return slices.Compact(packages)
}

// treePackage says a listed entry is a package of the tree's own module as itself: not a test variant of one, nor the
// generated main of a test binary.
func (keyer *Keyer) treePackage(listed *listedPackage) bool {
	inModule := listed.ImportPath == keyer.listing.module ||
		strings.HasPrefix(listed.ImportPath, keyer.listing.module+"/")
	plain := listed.ForTest == "" &&
		!strings.ContainsAny(listed.ImportPath, " ") &&
		!strings.HasSuffix(listed.ImportPath, ".test")
	return inModule && plain
}

// compilerPackages are the import paths of the compilers a package's tests depend on, the base's and the candidate's
// declarations together, and each package its settle waits on beyond them (settledPackages), held as a compiler is,
// sorted and each once.
func (keyer *Keyer) compilerPackages(directory string) []string {
	var packages []string
	dependencies := slices.Concat(
		keyer.compilers[directory],
		settledPackages(keyer.waits, directory, keyer.compilers[directory], keyer.directories),
	)
	for _, dependency := range dependencies {
		packages = append(packages, keyer.listing.module+"/"+dependency)
	}
	slices.Sort(packages)
	return slices.Compact(packages)
}

// directoryOf is a package's directory from the root, "." for the root package.
func (keyer *Keyer) directoryOf(importPath string) (string, error) {
	switch {
	case importPath == keyer.listing.module:
		return ".", nil
	case strings.HasPrefix(importPath, keyer.listing.module+"/"):
		return strings.TrimPrefix(importPath, keyer.listing.module+"/"), nil
	}
	return "", fmt.Errorf("%s isn't a package of the tree's module %s", importPath, keyer.listing.module)
}

// A Unit is one package's selected tests and the environment they run in.
type Unit struct {
	Package     string
	Select      Select
	Environment map[string]string
}

// Shared is what the units of one judged tree key the same: the floor, the tools, the gate's inputs at the base and
// what the gate's declaration lets a launcher run.
type Shared struct {
	Floor      Floor
	Tools      map[string]string
	GateInputs string
	LaunchRuns []string
}

// A Result is a unit's parts and its key, and the reasons the floor keyed it on the whole tree, none when it didn't.
// Shadowed are the build sites the unit's tests have that the baseline holds: read and said, and keying nothing.
// Held are its product input sites the floor can't read that the baseline holds (build_floor's productInputSites): they
// key nothing, and while any is present the unit reuses no verdict, since an input the floor can't read may be a
// read its key doesn't hold, until a whole traced run of it reads nothing outside its key.
// BuildSites is the floor's whole verdict on the unit's build and exec sites. ModulesWhole is why the unit's Go modules
// are keyed by their module files whole, not by the entries of the modules its build reaches, empty when by entries.
// What the key holds of the tree is read from the parts that hold it, each part's matcher made by the call that values
// it (PathMatcher), as adamic-loom's read check reads its keys (#v5qe2nm). Declared is what its declared parts hold by
// content, its closure and its reads: the set a traced read is held to. Beyond is what the rest of it holds, its
// modules part and, keyed on the whole tree, every path: a read held there alone is still outside what the unit
// declares, so a trace's check fails closed (Adamic Loom's ruling 1 on #v5qe2nm, a read held only through another key).
// ReadNames are the paths its reads part holds by name alone, sorted: a lookup of one is held, and a content read never
// is, since an edit to it moves nothing. Sets are the directories its reads and folders parts hold as sets, whose every
// entry they value (SetMatcher), which a listing of a directory is held to.
type Result struct {
	Parts        Parts
	Key          string
	Wide         []string
	Shadowed     []string
	Held         []string
	BuildSites   build_floor.Verdict
	ModulesWhole string
	Declared     PathMatcher
	Beyond       PathMatcher
	ReadNames    []string
	Sets         SetMatcher
}

// Key is a unit's parts and key in the judged tree.
func (keyer *Keyer) Key(shared Shared, unit Unit) (Result, error) {
	directory, directoryError := keyer.directoryOf(unit.Package)
	if directoryError != nil {
		return Result{}, directoryError
	}
	held, closureError := keyer.closureOf(unit.Package)
	if closureError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, closureError)
	}
	// The packages the unit's builds reach: its own closure and each compiler's, whose modules the key holds beside its
	// files.
	reached := slices.Clone(held.packages)
	var compilerFiles []string
	compilerClosures := map[string]*packageClosure{}
	for _, compiler := range keyer.compilerPackages(directory) {
		files, filesError := keyer.checkoutFiles(compiler)
		if filesError != nil {
			return Result{}, fmt.Errorf("unit %s, its compiler %s: %w", unit.Package, compiler, filesError)
		}
		compilerFiles = append(compilerFiles, files...)
		compilerClosure, compilerClosureError := keyer.closureOf(compiler)
		if compilerClosureError != nil {
			return Result{}, fmt.Errorf("unit %s, its compiler %s: %w", unit.Package, compiler, compilerClosureError)
		}
		compilerClosures[compiler] = compilerClosure
		reached = append(reached, compilerClosure.packages...)
	}
	// The floor reads the unit's sites against the files its key reads by entries; a unit whose tests run go keys its
	// modules whole, and then reads the module files beside its closure's packages too.
	closureFiles, closureFilesError := keyer.closureDirectoryFiles(held, true)
	if closureFilesError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, closureFilesError)
	}
	readFiles, readNames, readSets, readSetError := keyer.readSetWithCompilers(
		directory,
		compilerFiles,
		closureFiles,
		compilerClosures,
		true,
	)
	if readSetError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, readSetError)
	}
	buildSites, buildSitesError := keyer.buildSites(unit, directory, readFiles, reached)
	if buildSitesError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, buildSitesError)
	}
	modules, modulesError := keyer.moduleKeyOfRunning(reached, buildSites.runsGo)
	if modulesError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, modulesError)
	}
	if modules.way != modulesByEntries {
		closureFiles, closureFilesError = keyer.closureDirectoryFiles(held, false)
		if closureFilesError != nil {
			return Result{}, fmt.Errorf("unit %s: %w", unit.Package, closureFilesError)
		}
		readFiles, readNames, readSets, readSetError = keyer.readSetWithCompilers(
			directory,
			compilerFiles,
			closureFiles,
			compilerClosures,
			false,
		)
		if readSetError != nil {
			return Result{}, fmt.Errorf("unit %s: %w", unit.Package, readSetError)
		}
	}
	closure, closureHashError := pairsHash([][2]string{{"sources", held.key}, {"modules " + modules.way, modules.hash}})
	if closureHashError != nil {
		return Result{}, closureHashError
	}
	reads, readsMatcher, names, readsError := keyer.readsPart(readFiles, readNames)
	if readsError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, readsError)
	}
	folders, covered, foldersError := keyer.foldersPart(reached)
	if foldersError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, foldersError)
	}
	wide, wideError := keyer.wideSites(shared.Floor, held.packages)
	if wideError != nil {
		return Result{}, wideError
	}
	wide = append(wide, buildSites.wide...)
	environment, environmentError := Environment(unit.Environment, os.ReadFile)
	if environmentError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, environmentError)
	}
	parts := Parts{
		Kind:        "test",
		Package:     unit.Package,
		Select:      unit.Select,
		Floor:       shared.Floor,
		Closure:     closure,
		Reads:       reads,
		Folders:     folders,
		Tools:       maps.Clone(shared.Tools),
		Environment: environment,
		GateInputs:  shared.GateInputs,
		LaunchRuns:  slices.Clone(shared.LaunchRuns),
	}
	declared := PathMatcher{}
	declared.Add(held.matcher)
	declared.Add(readsMatcher)
	sets := keyer.setsOf(readSets, readFiles)
	sets.Folders = covered
	beyond := PathMatcher{}
	if modules.matcher != nil {
		beyond.Add(*modules.matcher)
	}
	if len(wide) > 0 {
		parts.WholeTree = keyer.tree.Object()
		beyond.Add(PathMatcher{Anything: "it keys on its whole tree: " + strings.Join(wide, "; ")})
	}
	key, keyError := parts.Key()
	if keyError != nil {
		return Result{}, keyError
	}
	return Result{
		Parts:        parts,
		Key:          key,
		Wide:         wide,
		Shadowed:     buildSites.shadowed,
		Held:         buildSites.held,
		BuildSites:   buildSites.verdict,
		ModulesWhole: modules.whole,
		Declared:     declared,
		Beyond:       beyond,
		ReadNames:    names,
		Sets:         sets,
	}, nil
}

// setsOf is what a unit's reads part holds as sets: its read set's (readSetWithCompilers) and each submodule its reads
// hold at its commit, among every submodule of the tree.
func (keyer *Keyer) setsOf(readSets SetMatcher, readFiles []string) SetMatcher {
	sets := SetMatcher{Submodules: slices.Sorted(maps.Keys(keyer.tree.Gitlinks()))}
	sets.Add(readSets)
	for _, file := range readFiles {
		if _, gitlink := keyer.tree.Gitlinks()[file]; gitlink {
			sets.Gitlinks = appendNew(sets.Gitlinks, []string{file})
		}
	}
	return sets
}

// PackageDirectory is the directory of an import path of the tree's module, for a caller that names units by directory.
func (keyer *Keyer) PackageDirectory(importPath string) (string, error) {
	directory, directoryError := keyer.directoryOf(importPath)
	if directoryError != nil {
		return "", directoryError
	}
	return path.Clean(directory), nil
}
