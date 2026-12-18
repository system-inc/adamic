package unit_key

import (
	"slices"
	"strings"
	"testing"
)

// A unit whose closure reaches modules outside the tree, each pinned by the tree's own go.mod and go.sum, is keyed by
// the entries of those modules: no unit says it is keyed by the module files whole, the key is a sha256, and the
// keying of each unit's modules is the entries one. Mutant: keyModules takes the module files whole for every closure
// (the `whole == ""` branch never taken).
func TestAUnitWhoseModulesTheTreePinsIsKeyedByEntries(test *testing.T) {
	test.Parallel()
	keyer := openModulesTestKeyer(test, newModulesTestSetup(test, nil))
	results := modulesTestKeysOf(test, keyer)
	modulesTestExpectEntries(test, results)
	for _, importPath := range modulesTestUnits {
		if !modulesTestHex.MatchString(results[importPath].Key) {
			test.Errorf("the key of %s isn't 64 lowercase hex", importPath)
		}
		keying := modulesTestKeying(test, keyer, importPath)
		if keying.way != modulesByEntries || keying.whole != "" {
			test.Errorf("the modules of %s are keyed %q, whole %q, want %q and none",
				importPath, keying.way, keying.whole, modulesByEntries)
		}
	}
}

// A bump of a module moves the keys of the units whose closure reaches it and no other. unused is required by the
// tree's go.mod and imported by no package, so a bump of its require line and its go.sum lines moves no key, which the
// module files whole would not hold; a bump of dep, which a, b and c import (d imports nothing), moves exactly the
// three. Mutant: moduleKeyOf keys the module files whole, so the unused bump moves every unit.
func TestAModuleBumpMovesOnlyTheUnitsWhoseClosureReachesIt(test *testing.T) {
	test.Parallel()
	unusedBumped := modulesTestBase
	unusedBumped.unused = "v1.1.0"
	dependencyBumped := modulesTestBase
	dependencyBumped.dependency = "v1.1.0"
	for _, row := range []struct {
		name   string
		bumped modulesTestVersions
		want   []string
	}{
		{"a module no package imports", unusedBumped, []string{}},
		{"a module a, b and c reach", dependencyBumped, []string{modulesTestA, modulesTestB, modulesTestC}},
	} {
		test.Run(row.name, func(subtest *testing.T) {
			subtest.Parallel()
			setup := newModulesTestSetup(subtest, nil)
			before := modulesTestKeys(subtest, setup)
			after := modulesTestKeys(subtest, modulesTestBump(setup, row.bumped))
			modulesTestExpectEntries(subtest, before)
			modulesTestExpectEntries(subtest, after)
			if moved := modulesTestMoved(before, after); !slices.Equal(moved, row.want) {
				subtest.Errorf("the keys of %q moved, want %q", moved, row.want)
			}
		})
	}
}

// A selection that moves moves only the units that reach the module it moves for, with every file of the tree the
// same: go selects a newer dep, which a, b and c reach, and a newer unused or compilerdep, which no unit's closure
// reaches. Mutant: the selection is left out of a module's entry (selectedValue holds the graph's lines alone).
func TestASelectionThatMovesMovesOnlyTheUnitsThatReachTheModule(test *testing.T) {
	test.Parallel()
	dependencySelected := modulesTestBase
	dependencySelected.dependency = "v1.1.0"
	unusedSelected := modulesTestBase
	unusedSelected.unused = "v1.1.0"
	compilerDependencySelected := modulesTestBase
	compilerDependencySelected.compilerDependency = "v1.1.0"
	for _, row := range []struct {
		name     string
		selected modulesTestVersions
		want     []string
	}{
		{"dep", dependencySelected, []string{modulesTestA, modulesTestB, modulesTestC}},
		{"unused", unusedSelected, []string{}},
		{"compilerdep, which no unit declares a compiler for", compilerDependencySelected, []string{}},
	} {
		test.Run(row.name, func(subtest *testing.T) {
			subtest.Parallel()
			setup := newModulesTestSetup(subtest, nil)
			before := modulesTestKeys(subtest, setup)
			setup.runner = newModulesTestRunner(row.selected, "")
			after := modulesTestKeys(subtest, setup)
			modulesTestExpectEntries(subtest, after)
			if moved := modulesTestMoved(before, after); !slices.Equal(moved, row.want) {
				subtest.Errorf("the keys of %q moved, want %q", moved, row.want)
			}
		})
	}
}

// A line of the graph that names no module (a go line of go.mod or of go.work) moves the key of every unit, even d,
// whose closure reaches no module outside the tree: the graph is an entry of every key. Mutant: keyModules leaves the
// graph's entry out of the pairs it hashes.
func TestAGoLineOfTheGraphMovesEveryUnitsKey(test *testing.T) {
	test.Parallel()
	goMod := modulesTestModuleFiles(modulesTestBase)["go.mod"]
	for _, row := range []struct {
		name   string
		change map[string]string
	}{
		{"go.work", map[string]string{"go.work": "go 1.28\n\nuse .\n"}},
		{"go.mod", map[string]string{"go.mod": strings.Replace(goMod, "go 1.27", "go 1.28", 1)}},
	} {
		test.Run(row.name, func(subtest *testing.T) {
			subtest.Parallel()
			setup := newModulesTestSetup(subtest, nil)
			before := modulesTestKeys(subtest, setup)
			setup.repository.Commit(row.change)
			after := modulesTestKeys(subtest, setup)
			modulesTestExpectEntries(subtest, after)
			if moved := modulesTestMoved(before, after); !slices.Equal(moved, modulesTestUnits) {
				subtest.Errorf("after an edit to the go line of %s the keys of %q moved, want all", row.name, moved)
			}
		})
	}
}

// A unit that declares a compiler holds the compiler's modules too: tool, d's compiler, imports compilerdep, which only
// the compiler's closure reaches, so a bump of compilerdep moves d and no other unit, and moves no unit at all when no
// compiler is declared. Mutant: Key hands moduleKeyOf only the unit's own packages, not the compilers' as well.
func TestAUnitHoldsTheModulesItsCompilersClosureReaches(test *testing.T) {
	test.Parallel()
	with := newModulesTestSetup(test, nil)
	with.options.compilers = map[string][]string{"d": {"tool"}}
	without := with
	without.options.compilers = nil
	beforeWith := modulesTestKeys(test, with)
	beforeWithout := modulesTestKeys(test, without)
	bumped := modulesTestBase
	bumped.compilerDependency = "v1.1.0"
	with = modulesTestBump(with, bumped)
	without = with
	without.options.compilers = nil
	afterWith := modulesTestKeys(test, with)
	afterWithout := modulesTestKeys(test, without)
	modulesTestExpectEntries(test, afterWith)
	if moved := modulesTestMoved(beforeWith, afterWith); !slices.Equal(moved, []string{modulesTestD}) {
		test.Errorf("with d's compiler declared the keys of %q moved, want only d's", moved)
	}
	if moved := modulesTestMoved(beforeWithout, afterWithout); len(moved) != 0 {
		test.Errorf("with no compiler declared the keys of %q moved for a module no closure reaches, want none", moved)
	}
}

// The keying of one set of modules is made once: a, b and c reach the same modules (the tree's own and dep), so the
// three units' keyings agree, go is asked for its flags and its selection once, and the keyer keeps one keying for the
// set, and one more for d's, which reaches the tree's own module alone. A keyer asked again for a set it holds returns
// the keying it made, even when the tree's go.sum on disk has since changed, where a keying made afresh would read it.
// Mutant: moduleKeyOf never stores or never reads the keyings it made.
func TestTheKeyingOfOneSetOfModulesIsMadeOnce(test *testing.T) {
	test.Parallel()
	setup := newModulesTestSetup(test, nil)
	keyer := openModulesTestKeyer(test, setup)
	first := modulesTestKeying(test, keyer, modulesTestA)
	second := modulesTestKeying(test, keyer, modulesTestB)
	third := modulesTestKeying(test, keyer, modulesTestC)
	if first != second || first != third {
		test.Errorf("the keyings of a, b and c are %v, %v and %v, want them equal", first, second, third)
	}
	if first.way != modulesByEntries {
		test.Fatalf("the modules of a are keyed %q, want %q", first.way, modulesByEntries)
	}
	if kept := len(keyer.moduleKeys); kept != 1 {
		test.Errorf("the keyer keeps %d keyings after three units with one set of modules, want 1", kept)
	}
	modulesTestKeying(test, keyer, modulesTestD)
	if kept := len(keyer.moduleKeys); kept != 2 {
		test.Errorf("the keyer keeps %d keyings after a unit with another set of modules, want 2", kept)
	}
	for _, command := range []string{modulesTestFlagsCommand, modulesTestSelectionCommand} {
		if asked := setup.runner.asked(command); asked != 1 {
			test.Errorf("go was asked %q %d times for four units, want once", command, asked)
		}
	}
	writeTreeTestFile(test, keyer.tree.Root(), "go.sum", "example.org/dep v1.0.0 h1:edited=\n")
	if again := modulesTestKeying(test, keyer, modulesTestA); again != first {
		test.Error("the keying of a set of modules made before an edit to go.sum on disk was made again")
	}
}

// The way the modules are keyed is part of a unit's closure: one keyer opened on a tree whose go answers with no flags
// keys a unit by entries, another on the same tree whose `GOFLAGS` is -mod=mod keys it by the files, with no file
// of the tree different, and the two units' keys differ, and each closure part is the hash of the unit's sources and
// of its modules named by the way they were keyed. Mutant: Key leaves the way out of the name of its modules pair, so
// the pair is named "modules" alone.
func TestAUnitsKeyHoldsTheWayItsModulesAreKeyed(test *testing.T) {
	test.Parallel()
	byEntries := newModulesTestSetup(test, nil)
	byFiles := byEntries
	byFiles.runner = newModulesTestRunner(modulesTestBase, "-mod=mod")
	entriesKeyer := openModulesTestKeyer(test, byEntries)
	filesKeyer := openModulesTestKeyer(test, byFiles)
	entriesResults := modulesTestKeysOf(test, entriesKeyer)
	filesResults := modulesTestKeysOf(test, filesKeyer)
	for _, importPath := range modulesTestUnits {
		if entriesResults[importPath].Key == filesResults[importPath].Key {
			test.Errorf("%s has one key whether its modules are keyed by entries or by files", importPath)
		}
		for _, row := range []struct {
			keyer  *Keyer
			result Result
			way    string
		}{
			{entriesKeyer, entriesResults[importPath], modulesByEntries},
			{filesKeyer, filesResults[importPath], modulesByFiles},
		} {
			held, closureError := row.keyer.closureOf(importPath)
			if closureError != nil {
				test.Fatal(closureError)
			}
			keying := modulesTestKeying(test, row.keyer, importPath)
			if keying.way != row.way {
				test.Fatalf("the modules of %s are keyed %q, want %q", importPath, keying.way, row.way)
			}
			want, hashError := pairsHash([][2]string{{"sources", held.key}, {"modules " + row.way, keying.hash}})
			if hashError != nil {
				test.Fatal(hashError)
			}
			if row.result.Parts.Closure != want {
				test.Errorf("the closure part of %s keyed by %s isn't the hash of its sources and its modules %s",
					importPath, row.way, row.way)
			}
		}
	}
}
