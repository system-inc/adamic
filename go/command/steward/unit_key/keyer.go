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

// Policy is the gate's policy files, each as the base holds it and as the candidate holds it. A unit's reads and its
// compilers are the union of the two: a candidate's lines only add, so a change can declare a read of its own and never
// hide one the base declared. A file that is empty or nil declares nothing.
type Policy struct {
	BaseExecutors        []byte
	CandidateExecutors   []byte
	BaseCompilerMap      []byte
	CandidateCompilerMap []byte
}

// A Keyer keys the units of one judged tree. Open reads what every unit shares once, the index and the whole listing of
// the tree's packages, and each package's closure is read the first time it is asked and kept. It is safe for
// concurrent use.
type Keyer struct {
	tree      *Tree
	listing   *listing
	executors []executorsSource
	compilers map[string][]string
	floor     *build_floor.Floor

	run Runner

	mutex      sync.Mutex
	closures   map[string]*packageClosure
	owned      map[string][]string
	moduleKeys map[string]moduleKeying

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
// policy's reads lines and compiler maps. It refuses a tree that isn't its commit, a policy file that doesn't read, and
// a listing go can't give.
func Open(root string, run Runner, policy Policy) (*Keyer, error) {
	tree, treeError := OpenTree(root, run)
	if treeError != nil {
		return nil, treeError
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
		tree:       tree,
		listing:    held,
		run:        run,
		compilers:  map[string][]string{},
		closures:   map[string]*packageClosure{},
		moduleKeys: map[string]moduleKeying{},
		floor: build_floor.New(
			build_floor.Checkout{Root: tree.Root(), Tracked: tree.Paths(), Value: tree.PathValue},
			baseline,
		),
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
		if len(source.content) == 0 {
			continue
		}
		var compilerMap compiler_census.CompilerMap
		if decodeError := json.Unmarshal(source.content, &compilerMap); decodeError != nil {
			return nil, fmt.Errorf("%s isn't the compiler map's JSON: %w", source.name, decodeError)
		}
		for directory, dependencies := range compilerMap.Packages {
			keyer.compilers[directory] = append(keyer.compilers[directory], dependencies...)
		}
	}
	return keyer, nil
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
		inModule := listed.ImportPath == keyer.listing.module ||
			strings.HasPrefix(listed.ImportPath, keyer.listing.module+"/")
		plain := listed.ForTest == "" &&
			!strings.ContainsAny(listed.ImportPath, " ") &&
			!strings.HasSuffix(listed.ImportPath, ".test")
		if inModule && plain && len(listed.TestGoFiles)+len(listed.XTestGoFiles) > 0 {
			packages = append(packages, listed.ImportPath)
		}
	}
	slices.Sort(packages)
	return slices.Compact(packages)
}

// compilerPackages are the import paths of the compilers a package's tests depend on, the base's and the candidate's
// declarations together, sorted and each once.
func (keyer *Keyer) compilerPackages(directory string) []string {
	var packages []string
	for _, dependency := range keyer.compilers[directory] {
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
// BuildSites is the floor's whole verdict on the unit's build and exec sites. ModulesWhole is why the unit's Go modules
// are keyed by their module files whole, not by the entries of the modules its build reaches, empty when by entries.
// Holds are the paths from the tree's root the key holds by their content, and HoldsByName those it holds by name
// alone, each sorted and each once (Holding); with Parts.WholeTree set it holds every tracked path whatever they name.
type Result struct {
	Parts        Parts
	Key          string
	Wide         []string
	Shadowed     []string
	BuildSites   build_floor.Verdict
	ModulesWhole string
	Holds        []string
	HoldsByName  []string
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
	readFiles, readNames, readSetError := keyer.readSetWithCompilers(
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
		readFiles, readNames, readSetError = keyer.readSetWithCompilers(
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
	reads, readsError := keyer.readsHash(readFiles, readNames)
	if readsError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, readsError)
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
		Tools:       maps.Clone(shared.Tools),
		Environment: environment,
		GateInputs:  shared.GateInputs,
		LaunchRuns:  slices.Clone(shared.LaunchRuns),
	}
	if len(wide) > 0 {
		parts.WholeTree = keyer.tree.Object()
	}
	key, keyError := parts.Key()
	if keyError != nil {
		return Result{}, keyError
	}
	holds, holdsError := keyer.holding(unit.Package, reached, modules, readFiles)
	if holdsError != nil {
		return Result{}, fmt.Errorf("unit %s: %w", unit.Package, holdsError)
	}
	return Result{
		Parts:        parts,
		Key:          key,
		Wide:         wide,
		Shadowed:     buildSites.shadowed,
		BuildSites:   buildSites.verdict,
		ModulesWhole: modules.whole,
		Holds:        holds,
		HoldsByName:  readNames,
	}, nil
}

// holding are the paths from the tree's root a unit's key holds by their content, sorted and each once: its closure's
// files that sit in the tree (checkoutFiles), its reads, and the module files its modules are keyed from. Keyed by
// entries, those are the module graph's files (graphFiles), whose lines the entries hold; keyed whole, each module
// file whole. It is what an audit of the unit's real reads holds them to (steward audit-reads): a tracked file the
// unit's tests read that is none of these, nor a name the key holds, is a read the key can't see move.
func (keyer *Keyer) holding(
	importPath string,
	reached []*listedPackage,
	modules moduleKeying,
	readFiles []string,
) ([]string, error) {
	checkout, checkoutError := keyer.checkoutFiles(importPath)
	if checkoutError != nil {
		return nil, checkoutError
	}
	held := map[string]bool{}
	for _, files := range [][]string{checkout, readFiles} {
		for _, file := range files {
			held[file] = true
		}
	}
	if modules.way == modulesByEntries {
		maps.Copy(held, keyer.graphFiles())
		return slices.Sorted(maps.Keys(held)), nil
	}
	whole, wholeError := keyer.moduleFilesWhole(reached)
	if wholeError != nil {
		return nil, wholeError
	}
	for _, file := range whole {
		relative, inside, relativeError := keyer.tree.Relative(file)
		if relativeError != nil {
			return nil, relativeError
		}
		if inside {
			held[relative] = true
		}
	}
	return slices.Sorted(maps.Keys(held)), nil
}

// PackageDirectory is the directory of an import path of the tree's module, for a caller that names units by directory.
func (keyer *Keyer) PackageDirectory(importPath string) (string, error) {
	directory, directoryError := keyer.directoryOf(importPath)
	if directoryError != nil {
		return "", directoryError
	}
	return path.Clean(directory), nil
}
