package unit_key

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/internal/reads_lines"
	"github.com/system-inc/adamic/go/internal/reads_lines/reads_comment"
)

// A scaffold, never landed: what each unit's key would hold under #0g4eykb's two causes, taken one step at a time.

// A MeasureStep is one way of making the held files.
type MeasureStep struct {
	Name string
	// Seven holds, of go/tests/oracle brought in by a wait on the seven alone, what those tests reach, as if they were
	// in a package of their own.
	Seven bool
	// Tests leaves out another package's test file that nothing a settle runs reaches. Spelled counts a test whose name
	// a string spells as one that runs.
	Tests   bool
	Spelled bool
	// Waits holds, of a package only a wait brings in, what the waited tests reach. Owned keeps that package's own
	// files besides (its testdata), which no graph can tell.
	Waits bool
	Owned bool
}

// MeasureSteps are the steps, each beside the one before it.
var MeasureSteps = []MeasureStep{
	{Name: "as it is"},
	{Name: "2", Seven: true},
	{Name: "3", Tests: true, Spelled: true},
	{Name: "2+3", Seven: true, Tests: true, Spelled: true},
}

// measuredCompilers are the folders whose own test files Tests leaves out of what a consumer holds.
var measuredCompilers = map[string]bool{
	"go/compiler/load": true, "go/compiler/lower": true, "go/compiler/native": true, "go/compiler/native_runtime": true,
	"go/compiler/javascript": true, "go/compiler/ir": true, "go/internal/flow": true, "go/command/adamic": true,
}

// sevenTests are the oracle's product tests the shoulds would move to a package of their own.
var sevenTests = map[string]bool{
	"TestProduct_ProgramTscSource": true, "TestProduct_NativeRuntimesCounted0": true,
	"TestProduct_NativeRuntimesRelease0": true, "TestProduct_NativeRuntimesSanitized0": true,
	"TestProduct_NativeRuntimesShipped0": true, "TestProduct_NativeRuntimesWasi0": true,
	"TestProduct_NativeRuntimesWasiRequest0": true,
}

// A Measured is what one unit's key holds under one step.
type Measured struct {
	Files   map[string]string
	Globs   []string
	Folders []string
	Waited  map[string][]string
}

// builtTests are the packages whose test binary a package's product tests build, which then holds every test file.
var builtTests = map[string][]string{
	"go/compiler/native": {"go/command/adamic"},
	"go/tests/oracle":    {"go/compiler/lower"},
}

// waitedTests are the product tests a unit's settle waits on, by the package each is of, for the packages neither the
// unit nor its map lists (settledPackages).
func (keyer *Keyer) waitedTests(directory string) map[string][]string {
	settled := map[string]bool{directory: true}
	for _, compiler := range keyer.compilers[directory] {
		settled[compiler] = true
	}
	var queue []string
	seen := map[string]bool{}
	for _, test := range slices.Sorted(maps.Keys(keyer.waits)) {
		if settled[waitPackage(test)] {
			queue = append(queue, test)
			seen[test] = true
		}
	}
	waited := map[string][]string{}
	for len(queue) > 0 {
		test := queue[0]
		queue = queue[1:]
		for _, wait := range keyer.waits[test] {
			if seen[wait] || !keyer.directories[waitPackage(wait)] {
				continue
			}
			seen[wait] = true
			queue = append(queue, wait)
			if !settled[waitPackage(wait)] {
				_, name, _ := strings.Cut(wait, " ")
				waited[waitPackage(wait)] = append(waited[waitPackage(wait)], name)
			}
		}
	}
	return waited
}

// Measure is what the unit at importPath holds under step; said is MeasureTestFiles of the tree.
func (keyer *Keyer) Measure(importPath string, step MeasureStep, said map[string]reads_lines.MeasuredFile) (Measured, error) {
	directory, directoryError := keyer.directoryOf(importPath)
	if directoryError != nil {
		return Measured{}, directoryError
	}
	measured := Measured{Files: map[string]string{}, Waited: map[string][]string{}}
	waited := map[string][]string{}
	if step.Waits || step.Seven {
		waited = keyer.waitedTests(directory)
	}
	if step.Seven {
		only := map[string][]string{}
		for each, tests := range waited {
			if each == "go/tests/oracle" && !slices.ContainsFunc(tests, func(test string) bool { return !sevenTests[test] }) {
				only[each] = tests
			}
		}
		waited = only
	}
	everyTest := map[string]bool{}
	for _, settled := range append(slices.Clone(keyer.compilers[directory]), directory) {
		for _, built := range builtTests[settled] {
			everyTest[built] = true
		}
	}
	leaves := func(file string) bool {
		if !step.Tests || !measuredCompilers[path.Dir(file)] || !strings.HasSuffix(file, "_test.go") || path.Dir(file) == directory || everyTest[path.Dir(file)] {
			return false
		}
		held, known := said[file]
		return known && !held.Unplaced && !held.Product && !held.Unknown && !(step.Spelled && held.Spelled)
	}
	add := func(why string, files ...string) {
		for _, file := range files {
			if _, held := measured.Files[file]; !held && !leaves(file) {
				measured.Files[file] = why
			}
		}
	}
	var reached []*listedPackage
	closure := func(why string, held *packageClosure) error {
		add(why, held.matcher.files()...)
		beside, besideError := keyer.closureDirectoryFiles(held, true)
		if besideError != nil {
			return besideError
		}
		add(why+" beside", beside...)
		reached = append(reached, held.packages...)
		return nil
	}
	own, ownError := keyer.closureOf(importPath)
	if ownError != nil {
		return Measured{}, ownError
	}
	if closureError := closure("its closure", own); closureError != nil {
		return Measured{}, closureError
	}
	reads, _, sets, readsError := keyer.declaredPart(directory, false)
	if readsError != nil {
		return Measured{}, readsError
	}
	for _, file := range reads {
		measured.Files[file] = "its reads"
	}
	measured.Globs = append(measured.Globs, sets.Globs...)
	for _, compiler := range keyer.compilerPackages(directory) {
		compilerDirectory, compilerError := keyer.directoryOf(compiler)
		if compilerError != nil {
			return Measured{}, compilerError
		}
		if tests := waited[compilerDirectory]; len(tests) > 0 {
			whole, waitedError := keyer.measureWaited(compilerDirectory, tests, step, &measured, add, closure)
			if waitedError != nil {
				return Measured{}, waitedError
			}
			if !whole {
				measured.Waited[compilerDirectory] = tests
				continue
			}
		}
		held, heldError := keyer.closureOf(compiler)
		if heldError != nil {
			return Measured{}, heldError
		}
		if closureError := closure("compiler "+compilerDirectory, held); closureError != nil {
			return Measured{}, closureError
		}
		joined, _, joinedSets, joinedError := keyer.declaredPart(compilerDirectory, !keyer.keepsEveryLine[directory])
		if joinedError != nil {
			return Measured{}, joinedError
		}
		add("reads of "+compilerDirectory, joined...)
		measured.Globs = append(measured.Globs, joinedSets.Globs...)
	}
	folders, foldersError := keyer.coveredFolders(reached)
	if foldersError != nil {
		return Measured{}, foldersError
	}
	measured.Folders = folders
	slices.Sort(measured.Globs)
	measured.Globs = slices.Compact(measured.Globs)
	return measured, nil
}

// measureWaited adds what tests of the package at directory reach, or says the graph can't tell and the package is held
// whole.
func (keyer *Keyer) measureWaited(
	directory string,
	tests []string,
	step MeasureStep,
	measured *Measured,
	add func(why string, files ...string),
	closure func(why string, held *packageClosure) error,
) (bool, error) {
	reach, reachError := reads_lines.MeasureReach(keyer.tree.Root(), keyer.tree.Paths(), directory, tests, step.Seven)
	if reachError != nil || reach.Unplaced {
		return true, reachError
	}
	why := "waited " + directory
	for _, file := range reach.Files {
		measured.Files[file] = why
	}
	packages := map[string]*listedPackage{}
	hold := func(name string) {
		listed := keyer.listing.byName[name]
		if listed == nil {
			return
		}
		packages[name] = listed
		for _, dependency := range listed.Deps {
			if each := keyer.listing.byName[dependency]; each != nil {
				packages[dependency] = each
			}
		}
	}
	hold(keyer.listing.module + "/" + directory)
	for _, imported := range reach.Imports {
		hold(imported)
	}
	partial := &packageClosure{matcher: PathMatcher{Files: map[string]string{}}}
	for _, name := range slices.Sorted(maps.Keys(packages)) {
		listed := packages[name]
		if !listed.contributes() {
			continue
		}
		files := listed.files()
		if owner(listed.ImportPath) != keyer.listing.module+"/"+directory {
			maps.Copy(files, listed.testFiles())
			partial.packages = append(partial.packages, listed)
		} else {
			// What the package's test files embed isn't told apart by test, so it stays.
			for _, group := range [][]string{listed.TestEmbedFiles, listed.XTestEmbedFiles} {
				for _, file := range group {
					files["embed "+file] = listed.Directory + "/" + file
				}
			}
		}
		for _, file := range files {
			relative, inside, relativeError := keyer.tree.Relative(file)
			if relativeError != nil {
				return false, relativeError
			}
			if inside {
				partial.matcher.Files[relative] = why
			}
		}
	}
	if closureError := closure(why, partial); closureError != nil {
		return false, closureError
	}
	if step.Owned {
		owned, ownedError := keyer.ownedFiles()
		if ownedError != nil {
			return false, ownedError
		}
		add(why+" owned", owned[directory]...)
	}
	for _, declaration := range reach.Declarations {
		if declaration.Mode != reads_comment.Paths {
			add(why+" reads", matchTracked(keyer.tree.Paths(), declaration.Glob)...)
		}
		measured.Globs = append(measured.Globs, declaration.Glob)
	}
	return false, nil
}
