package unit_key

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// wholeKeyModule is the module of the fixture every end-to-end test of this file keys.
const wholeKeyModule = "example.test/m"

// wholeKeyHex is a key or a hash as the package writes one: sha256, 64 lowercase hex.
var wholeKeyHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// wholeKeyPackages are the packages of the fixture that have tests, each a unit, by their path below the module.
var wholeKeyPackages = []string{"lib", "mid", "runner", "solo", "top", "viarunner"}

// wholeKeySource is a package's one source file: its imports (each blank, so the file needs nothing of them), a marker
// comment a test edits to change the file, and one function.
func wholeKeySource(name string, marker string, imports ...string) string {
	var source strings.Builder
	source.WriteString("package " + name + "\n\n")
	for _, imported := range imports {
		source.WriteString("import _ \"" + imported + "\"\n")
	}
	source.WriteString("\n// " + marker + "\nfunc Name() string { return \"" + name + "\" }\n")
	return source.String()
}

// wholeKeyTestSource is a package's one test file, with a marker comment a test edits to change the file.
func wholeKeyTestSource(name string, marker string) string {
	return "package " +
		name +
		"\n\nimport \"testing\"\n\n// " +
		marker +
		"\nfunc TestName(test *testing.T) {\n\t_ = Name()\n}\n"
}

// wholeKeyFiles are the files of a module of Go packages that import only the standard library and one another: lib at
// the bottom, mid importing lib, top importing mid, solo importing nothing, runner importing os/exec, viarunner
// importing runner, and two packages with no tests, compiler and other, which a compiler map can name. Each package
// with tests has a test file; lib has testdata files, one in a directory of its own, and mid one; shared holds a file
// some reads line names.
func wholeKeyFiles() map[string]string {
	return map[string]string{
		"go.mod":                      "module " + wholeKeyModule + "\n\ngo 1.21\n",
		"README.md":                   "readme\n",
		"shared/data.txt":             "shared data\n",
		"lib/lib.go":                  wholeKeySource("lib", "original"),
		"lib/lib_test.go":             wholeKeyTestSource("lib", "original"),
		"lib/testdata/data.txt":       "lib's own data\n",
		"lib/testdata/deep/data.txt":  "lib's deeper data\n",
		"mid/mid.go":                  wholeKeySource("mid", "original", wholeKeyModule+"/lib"),
		"mid/mid_test.go":             wholeKeyTestSource("mid", "original"),
		"mid/testdata/data.txt":       "mid's own data\n",
		"top/top.go":                  wholeKeySource("top", "original", wholeKeyModule+"/mid"),
		"top/top_test.go":             wholeKeyTestSource("top", "original"),
		"solo/solo.go":                wholeKeySource("solo", "original"),
		"solo/solo_test.go":           wholeKeyTestSource("solo", "original"),
		"runner/runner.go":            wholeKeySource("runner", "original", "os/exec"),
		"runner/runner_test.go":       wholeKeyTestSource("runner", "original"),
		"viarunner/viarunner.go":      wholeKeySource("viarunner", "original", wholeKeyModule+"/runner"),
		"viarunner/viarunner_test.go": wholeKeyTestSource("viarunner", "original"),
		"compiler/compiler.go":        wholeKeySource("compiler", "original"),
		"other/other.go":              wholeKeySource("other", "original"),
	}
}

// wholeKeyShared is what the units of one tree share, as a gate that sets each field would give it.
func wholeKeyShared() Shared {
	return Shared{
		Floor:      FloorNone,
		Tools:      map[string]string{"go": "go1.27.1"},
		GateInputs: "gate-inputs-1",
		LaunchRuns: []string{"a"},
	}
}

// wholeKeyRepository is a repository whose one commit holds wholeKeyFiles.
func wholeKeyRepository(test *testing.T) gate_fixture.Repository {
	test.Helper()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(wholeKeyFiles())
	return repository
}

// wholeKeyOpen opens the repository's checkout with the real runner, which runs the real go and git.
func wholeKeyOpen(test *testing.T, repository gate_fixture.Repository, policy Policy) *Keyer {
	test.Helper()
	keyer, openError := Open(repository.Root, closure.RunCommand, policy)
	if openError != nil {
		test.Fatal(openError)
	}
	return keyer
}

// wholeKeyResults are the keys of every unit of keyer, each by its package's path below the module.
func wholeKeyResults(test *testing.T, keyer *Keyer, shared Shared) map[string]Result {
	test.Helper()
	results := map[string]Result{}
	for _, importPath := range keyer.Packages() {
		result, keyError := keyer.Key(shared, Unit{Package: importPath})
		if keyError != nil {
			test.Fatalf("the key of %s: %v", importPath, keyError)
		}
		results[strings.TrimPrefix(importPath, wholeKeyModule+"/")] = result
	}
	return results
}

// wholeKeyMoved are the packages, sorted, whose key in after isn't the key they had in before.
func wholeKeyMoved(before map[string]Result, after map[string]Result) []string {
	moved := []string{}
	for name, result := range after {
		if before[name].Key != result.Key {
			moved = append(moved, name)
		}
	}
	slices.Sort(moved)
	return moved
}

// wholeKeyMovedBy keys every unit of a fresh fixture under policy and shared, commits change (and removes removed) on
// top, keys every unit again from a fresh open of the new commit, and is the packages whose key moved.
func wholeKeyMovedBy(
	test *testing.T,
	policy Policy,
	shared Shared,
	change map[string]string,
	removed ...string,
) []string {
	test.Helper()
	repository := wholeKeyRepository(test)
	before := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), shared)
	repository.Commit(change, removed...)
	after := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), shared)
	return wholeKeyMoved(before, after)
}

func TestAUnitKeyListsThePackagesWithTestsAndTheModule(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(test, wholeKeyRepository(test), Policy{})
	if keyer.Module() != wholeKeyModule {
		test.Errorf("Module() is %q, want %q", keyer.Module(), wholeKeyModule)
	}
	var got []string
	for _, importPath := range keyer.Packages() {
		got = append(got, strings.TrimPrefix(importPath, wholeKeyModule+"/"))
	}
	readsExpectList(test, "Packages()", got, wholeKeyPackages)
}

func TestAUnitKeyIsTheSameWhenTheSameTreeIsKeyedTwice(test *testing.T) {
	test.Parallel()
	repository := wholeKeyRepository(test)
	shared := wholeKeyShared()
	keyer := wholeKeyOpen(test, repository, Policy{})
	first := wholeKeyResults(test, keyer, shared)
	again := wholeKeyResults(test, keyer, shared)
	fresh := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), shared)
	if len(first) != len(wholeKeyPackages) {
		test.Fatalf("the fixture keyed %d units, want %d", len(first), len(wholeKeyPackages))
	}
	seen := map[string]string{}
	for name, result := range first {
		if again[name].Key != result.Key || fresh[name].Key != result.Key {
			test.Errorf(
				"%s keys as %s, then %s on the same keyer and %s on a fresh open",
				name,
				result.Key,
				again[name].Key,
				fresh[name].Key,
			)
		}
		if !wholeKeyHex.MatchString(result.Key) {
			test.Errorf("%s's key %q isn't 64 lowercase hex", name, result.Key)
		}
		if other, taken := seen[result.Key]; taken {
			test.Errorf("%s and %s share the key %s", name, other, result.Key)
		}
		seen[result.Key] = name
		// The key is the key of the parts the result holds, and the parts name what the unit is.
		partsKey, partsError := result.Parts.Key()
		if partsError != nil {
			test.Fatal(partsError)
		}
		if partsKey != result.Key {
			test.Errorf("%s's key %s isn't the key of its parts, %s", name, result.Key, partsKey)
		}
		parts := result.Parts
		if parts.Kind != "test" || parts.Package != wholeKeyModule+"/"+name || parts.Floor != FloorNone {
			test.Errorf(
				"%s's parts name kind %q, package %q, floor %q, want a test of the package under no floor",
				name,
				parts.Kind,
				parts.Package,
				parts.Floor,
			)
		}
		if !wholeKeyHex.MatchString(parts.Closure) || !wholeKeyHex.MatchString(parts.Reads) {
			test.Errorf("%s's closure %q and reads %q aren't each 64 lowercase hex", name, parts.Closure, parts.Reads)
		}
		if parts.WholeTree != "" || len(result.Wide) != 0 {
			test.Errorf("%s is keyed on the whole tree %q (%q) with no floor set", name, parts.WholeTree, result.Wide)
		}
		if parts.GateInputs != shared.GateInputs ||
			parts.Tools["go"] != shared.Tools["go"] ||
			!slices.Equal(parts.LaunchRuns, shared.LaunchRuns) {
			test.Errorf(
				"%s's parts hold gate inputs %q, tools %q, launch runs %q, want the shared ones",
				name,
				parts.GateInputs,
				parts.Tools,
				parts.LaunchRuns,
			)
		}
	}
}

func TestAUnitKeyMovesForExactlyThePackagesWhoseClosureHoldsAnEditedFile(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name   string
		change map[string]string
		want   []string
	}{
		{
			"a source file of the package every other imports",
			map[string]string{"lib/lib.go": wholeKeySource("lib", "edited")},
			[]string{"lib", "mid", "top"},
		},
		{
			"a source file of a package between two others",
			map[string]string{"mid/mid.go": wholeKeySource("mid", "edited", wholeKeyModule+"/lib")},
			[]string{"mid", "top"},
		},
		{
			"a source file of a package nothing imports",
			map[string]string{"solo/solo.go": wholeKeySource("solo", "edited")},
			[]string{"solo"},
		},
		{
			"a source file that imports os/exec",
			map[string]string{"runner/runner.go": wholeKeySource("runner", "edited", "os/exec")},
			[]string{"runner", "viarunner"},
		},
		{
			"a test file of a package another imports",
			map[string]string{"mid/mid_test.go": wholeKeyTestSource("mid", "edited")},
			[]string{"mid", "top"},
		},
		{
			"a test file of the package at the bottom",
			map[string]string{"lib/lib_test.go": wholeKeyTestSource("lib", "edited")},
			[]string{"lib", "mid", "top"},
		},
		{
			"a test file of a package another imports, its package clause made an external test package's",
			map[string]string{
				"mid/mid_test.go": strings.Replace(
					wholeKeyTestSource("mid", "original"),
					"package mid",
					"package mid_test",
					1,
				),
			},
			[]string{"mid", "top"},
		},
		{
			"a test file of a package nothing imports",
			map[string]string{"solo/solo_test.go": wholeKeyTestSource("solo", "edited")},
			[]string{"solo"},
		},
		{
			"a file in the testdata of a package another imports",
			map[string]string{"mid/testdata/data.txt": "mid's own data, edited\n"},
			[]string{"mid", "top"},
		},
		{
			"a file in the testdata of the package every other imports",
			map[string]string{"lib/testdata/data.txt": "lib's own data, edited\n"},
			[]string{"lib", "mid", "top"},
		},
		{
			"a file in a directory below the testdata of the package every other imports",
			map[string]string{"lib/testdata/deep/data.txt": "lib's deeper data, edited\n"},
			[]string{"lib", "mid", "top"},
		},
		{
			"a script added beside the package every other imports",
			map[string]string{"lib/fixture.sh": "echo fixture\n"},
			[]string{"lib", "mid", "top"},
		},
		{
			"a file added beside a package nothing imports",
			map[string]string{"solo/notes.txt": "notes\n"},
			[]string{"solo"},
		},
		{"a test file added to a package", map[string]string{
			"solo/extra_test.go": "package solo\n\nimport \"testing\"\n\nfunc TestExtra(test *testing.T) {}\n",
		}, []string{"solo"}},
		{
			"the module's go.mod",
			map[string]string{"go.mod": "module " + wholeKeyModule + "\n\ngo 1.22\n"},
			wholeKeyPackages,
		},
		{"a package no unit's closure holds", map[string]string{
			"compiler/compiler.go": wholeKeySource("compiler", "edited"),
			"other/other.go":       wholeKeySource("other", "edited"),
		}, []string{}},
		{
			"a file no closure and no reads line holds",
			map[string]string{"README.md": "readme, edited\n", "shared/data.txt": "shared data, edited\n"},
			[]string{},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			moved := wholeKeyMovedBy(test, Policy{}, wholeKeyShared(), row.change)
			readsExpectList(test, "the packages whose key moved", moved, row.want)
		})
	}
}

// A package's own testdata is held by the names in it as well as what they hold, with no reads line naming it: a file
// added there, in a directory it has or a new one, one taken out, and one renamed with its bytes the same each move the
// key of the package and of those that import it, and of no other. So a test that lists a folder of its own testdata
// reuses no pass from before the listing changed. Mutants: a package's testdata left out of its own files; a read held
// by its value without its name.
func TestAUnitKeyMovesWithTheNamesInAPackagesOwnTestdata(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name    string
		change  map[string]string
		removed []string
	}{
		{"a file added", map[string]string{"mid/testdata/added.txt": "added\n"}, nil},
		{"an empty file added", map[string]string{"mid/testdata/empty.txt": ""}, nil},
		{"a file added in a directory of its own", map[string]string{"mid/testdata/new/added.txt": "added\n"}, nil},
		{"a file taken out", nil, []string{"mid/testdata/data.txt"}},
		{
			"a file renamed, its bytes the same",
			map[string]string{"mid/testdata/date.txt": wholeKeyFiles()["mid/testdata/data.txt"]},
			[]string{"mid/testdata/data.txt"},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			moved := wholeKeyMovedBy(test, Policy{}, wholeKeyShared(), row.change, row.removed...)
			readsExpectList(test, "the packages whose key moved", moved, []string{"mid", "top"})
		})
	}
}

func TestAUnitKeyMovesForThePackageAReadsLineNamesWhenItsFileChanges(test *testing.T) {
	test.Parallel()
	change := map[string]string{"shared/data.txt": "shared data, edited\n"}
	for _, row := range []struct {
		name   string
		policy Policy
		want   []string
	}{
		{
			"a line of the candidate's executors.txt",
			Policy{CandidateExecutors: []byte("reads mid shared/data.txt\n")},
			[]string{"mid"},
		},
		{
			"a line of the base's executors.txt",
			Policy{BaseExecutors: []byte("reads mid shared/data.txt\n")},
			[]string{"mid"},
		},
		{
			"a line naming another package",
			Policy{BaseExecutors: []byte("# a comment\nreads solo shared/*.txt\n")},
			[]string{"solo"},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			moved := wholeKeyMovedBy(test, row.policy, wholeKeyShared(), change)
			readsExpectList(test, "the packages whose key moved", moved, row.want)
		})
	}
}

func TestAUnitKeyRefusesAPackageWhoseReadsLineTheGrammarRefuses(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(
		test,
		wholeKeyRepository(test),
		Policy{BaseExecutors: []byte("reads top shared/data.txt bogus\n")},
	)
	if _, keyError := keyer.Key(wholeKeyShared(), Unit{Package: wholeKeyModule + "/top"}); keyError == nil {
		test.Error("Key of top keyed it with a reads line of its own that the grammar refuses, want the line's error")
	}
	if _, keyError := keyer.Key(wholeKeyShared(), Unit{Package: wholeKeyModule + "/solo"}); keyError != nil {
		test.Errorf("Key of solo failed for top's reads line: %v", keyError)
	}
}

func TestAUnitKeyMovesForAPackageWhoseCompilerHoldsAnEditedFile(test *testing.T) {
	test.Parallel()
	const solosCompiler = `{"version":1,"packages":{"solo":["compiler"]}}`
	const solosOtherCompiler = `{"version":1,"packages":{"solo":["other"]}}`
	for _, row := range []struct {
		name   string
		policy Policy
		change map[string]string
		want   []string
	}{
		{
			"a compiler of the base's map",
			Policy{BaseCompilerMap: []byte(solosCompiler)},
			map[string]string{"compiler/compiler.go": wholeKeySource("compiler", "edited")},
			[]string{"solo"},
		},
		{
			"a compiler of the candidate's map",
			Policy{CandidateCompilerMap: []byte(solosCompiler)},
			map[string]string{"compiler/compiler.go": wholeKeySource("compiler", "edited")},
			[]string{"solo"},
		},
		{
			"the base's compiler when the candidate adds another",
			Policy{BaseCompilerMap: []byte(solosCompiler), CandidateCompilerMap: []byte(solosOtherCompiler)},
			map[string]string{"compiler/compiler.go": wholeKeySource("compiler", "edited")}, []string{"solo"},
		},
		{
			"the candidate's compiler when the base declares another",
			Policy{BaseCompilerMap: []byte(solosCompiler), CandidateCompilerMap: []byte(solosOtherCompiler)},
			map[string]string{"other/other.go": wholeKeySource("other", "edited")}, []string{"solo"},
		},
		{
			"a compiler no map declares",
			Policy{BaseCompilerMap: []byte(solosCompiler)},
			map[string]string{"other/other.go": wholeKeySource("other", "edited")},
			[]string{},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			moved := wholeKeyMovedBy(test, row.policy, wholeKeyShared(), row.change)
			readsExpectList(test, "the packages whose key moved", moved, row.want)
		})
	}
}

func TestAUnitKeyMovesWhenACompilerMapDeclaresACompilerForAPackage(test *testing.T) {
	test.Parallel()
	repository := wholeKeyRepository(test)
	without := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
	with := wholeKeyResults(test, wholeKeyOpen(
		test,
		repository,
		Policy{BaseCompilerMap: []byte(`{"version":1,"packages":{"solo":["compiler"]}}`)},
	), wholeKeyShared())
	readsExpectList(test, "the packages whose key moved", wholeKeyMoved(without, with), []string{"solo"})
}

func TestAnOpenRefusesACompilerMapThatIsNotJson(test *testing.T) {
	test.Parallel()
	repository := wholeKeyRepository(test)
	for _, policy := range []Policy{
		{BaseCompilerMap: []byte("{")},
		{CandidateCompilerMap: []byte(`{"version":1,"packages":[]}`)},
	} {
		if keyer, openError := Open(repository.Root, closure.RunCommand, policy); openError == nil {
			test.Errorf(
				"Open(%+v) opened %v, want an error for a compiler map that isn't the map's JSON",
				policy,
				keyer,
			)
		}
	}
}

func TestAUnitKeyMovesWhenAnySharedFieldMoves(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(test, wholeKeyRepository(test), Policy{})
	base := wholeKeyResults(test, keyer, wholeKeyShared())
	for _, row := range []struct {
		name   string
		change func(shared *Shared)
	}{
		{"a tool's value", func(shared *Shared) { shared.Tools = map[string]string{"go": "go1.28.0"} }},
		{
			"a tool added",
			func(shared *Shared) { shared.Tools = map[string]string{"go": "go1.27.1", "wasmtime": "38.0.3"} },
		},
		{"the gate's inputs", func(shared *Shared) { shared.GateInputs = "gate-inputs-2" }},
		{"a launch run added", func(shared *Shared) { shared.LaunchRuns = []string{"a", "b"} }},
		{"the floor", func(shared *Shared) { shared.Floor = FloorExec }},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			shared := wholeKeyShared()
			row.change(&shared)
			moved := wholeKeyMoved(base, wholeKeyResults(test, keyer, shared))
			readsExpectList(test, "the packages whose key moved", moved, wholeKeyPackages)
		})
	}
}

func TestAUnitKeyHoldsTheUnitsSelectionAndItsAdamicSwitches(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(test, wholeKeyRepository(test), Policy{})
	keyOf := func(unit Unit) string {
		test.Helper()
		unit.Package = wholeKeyModule + "/lib"
		result, keyError := keyer.Key(wholeKeyShared(), unit)
		if keyError != nil {
			test.Fatalf("the key of %+v: %v", unit, keyError)
		}
		return result.Key
	}
	scratch := test.TempDir()
	changedFiles := map[string]string{"one.txt": "lib/lib.go\n", "two.txt": "mid/mid.go\n", "copy.txt": "lib/lib.go\n"}
	for name, content := range changedFiles {
		if writeError := os.WriteFile(filepath.Join(scratch, name), []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	changed := func(name string) Unit {
		return Unit{Environment: map[string]string{"ADAMIC_GATE_CHANGED": filepath.Join(scratch, name)}}
	}
	base := keyOf(Unit{})
	moving := map[string]Unit{
		"a test to run":         {Select: Select{Run: "TestName"}},
		"a test to skip":        {Select: Select{Skip: "TestName"}},
		"a switch":              {Environment: map[string]string{"ADAMIC_GATE_SAMPLE": "1"}},
		"the switch's value":    {Environment: map[string]string{"ADAMIC_GATE_SAMPLE": "2"}},
		"another switch":        {Environment: map[string]string{"ADAMIC_GATE_UNCACHED": "1"}},
		"a changed-paths file":  changed("one.txt"),
		"another one's content": changed("two.txt"),
	}
	seen := map[string]string{base: "no selection and no switch"}
	for name, unit := range moving {
		key := keyOf(unit)
		if other, taken := seen[key]; taken {
			test.Errorf("a unit with %s keys as %s, the key of a unit with %s", name, key, other)
		}
		seen[key] = name
	}
	for _, row := range []struct {
		name string
		unit Unit
		want string
	}{
		{
			"a variable that isn't an ADAMIC_ switch",
			Unit{Environment: map[string]string{"HOME": "/somewhere", "PATH": "/bin"}},
			base,
		},
		{"no environment at all", Unit{Environment: map[string]string{}}, base},
		{"a changed-paths file of the same content in another path", changed("copy.txt"), keyOf(changed("one.txt"))},
	} {
		if got := keyOf(row.unit); got != row.want {
			test.Errorf("a unit with %s keys as %s, want %s", row.name, got, row.want)
		}
	}
	for name, unit := range map[string]Unit{
		"a switch outside the closed set": {Environment: map[string]string{"ADAMIC_NOT_A_SWITCH": "1"}},
		"a changed-paths file that isn't there": {
			Environment: map[string]string{"ADAMIC_GATE_CHANGED": filepath.Join(scratch, "missing.txt")},
		},
	} {
		unit.Package = wholeKeyModule + "/lib"
		if result, keyError := keyer.Key(wholeKeyShared(), unit); keyError == nil {
			test.Errorf("Key keyed a unit with %s as %s, want an error", name, result.Key)
		}
	}
	unit := Unit{Package: wholeKeyModule + "/lib", Environment: map[string]string{"ADAMIC_NOT_A_SWITCH": "1"}}
	if _, keyError := keyer.Key(
		wholeKeyShared(),
		unit,
	); keyError == nil || !strings.Contains(keyError.Error(), "ADAMIC_NOT_A_SWITCH") {
		test.Errorf("the error for an unknown switch is %v, want it to name ADAMIC_NOT_A_SWITCH", keyError)
	}
}

func TestAUnitKeyOfAPackageWhoseClosureImportsOsExecIsKeyedOnTheWholeTree(test *testing.T) {
	test.Parallel()
	repository := wholeKeyRepository(test)
	keyer := wholeKeyOpen(test, repository, Policy{})
	shared := wholeKeyShared()
	shared.Floor = FloorExec
	results := wholeKeyResults(test, keyer, shared)
	treeObject := repository.Git("rev-parse", "HEAD^{tree}")
	if keyer.Tree().Object() != treeObject {
		test.Fatalf("the tree's object is %s, want HEAD's tree %s", keyer.Tree().Object(), treeObject)
	}
	// runner imports os/exec itself, and its test binary links it as the variant its tests recompile, so go names the
	// site by that name. viarunner reaches os/exec through runner, which its test binary links as it is.
	direct := results["runner"]
	if len(direct.Wide) != 1 ||
		!strings.HasPrefix(direct.Wide[0], wholeKeyModule+"/runner") ||
		!strings.HasSuffix(direct.Wide[0], " imports os/exec") {
		test.Errorf("runner's wide sites are %q, want one: a package of the module that imports os/exec", direct.Wide)
	}
	readsExpectList(
		test,
		"viarunner's wide sites",
		results["viarunner"].Wide,
		[]string{wholeKeyModule + "/runner imports os/exec"},
	)
	for _, name := range []string{"runner", "viarunner"} {
		if results[name].Parts.WholeTree != treeObject {
			test.Errorf(
				"%s's whole tree is %q, want the tree object %s",
				name,
				results[name].Parts.WholeTree,
				treeObject,
			)
		}
		if results[name].Parts.Floor != FloorExec {
			test.Errorf("%s's floor is %q, want %q", name, results[name].Parts.Floor, FloorExec)
		}
	}
	for _, name := range []string{"lib", "mid", "solo", "top"} {
		if len(results[name].Wide) != 0 || results[name].Parts.WholeTree != "" {
			test.Errorf(
				"%s is keyed on the whole tree %q for %q, though nothing in its closure imports os/exec",
				name,
				results[name].Parts.WholeTree,
				results[name].Wide,
			)
		}
	}
}

func TestAUnitKeyOnTheWholeTreeMovesForAnyChangeToTheTreeAndOnlyThere(test *testing.T) {
	test.Parallel()
	repository := wholeKeyRepository(test)
	execShared := wholeKeyShared()
	execShared.Floor = FloorExec
	beforeNone := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
	beforeExec := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), execShared)
	// A file no closure and no reads line holds.
	repository.Commit(map[string]string{"README.md": "readme, edited\n"})
	opened := wholeKeyOpen(test, repository, Policy{})
	readsExpectList(test, "with no floor, the packages whose key moved for a file nothing reads",
		wholeKeyMoved(beforeNone, wholeKeyResults(test, opened, wholeKeyShared())), []string{})
	readsExpectList(test, "under the exec floor, the packages whose key moved for a file nothing reads",
		wholeKeyMoved(beforeExec, wholeKeyResults(test, opened, execShared)), []string{"runner", "viarunner"})
}

func TestAnOpenRefusesATreeThatIsNotItsCommitAndKeepsAnUntrackedFileOutOfTheKey(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name    string
		prepare func(test *testing.T, repository gate_fixture.Repository)
	}{
		{"a modified tracked file", func(test *testing.T, repository gate_fixture.Repository) {
			if writeError := os.WriteFile(
				filepath.Join(repository.Root, "lib", "lib.go"),
				[]byte("package lib\n"),
				0o644,
			); writeError != nil {
				test.Fatal(writeError)
			}
		}},
		{"a staged change", func(test *testing.T, repository gate_fixture.Repository) {
			if writeError := os.WriteFile(
				filepath.Join(repository.Root, "README.md"),
				[]byte("staged\n"),
				0o644,
			); writeError != nil {
				test.Fatal(writeError)
			}
			repository.Git("add", "README.md")
		}},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			repository := wholeKeyRepository(test)
			row.prepare(test, repository)
			if keyer, openError := Open(repository.Root, closure.RunCommand, Policy{}); openError == nil {
				test.Errorf("Open opened %v with %s, want an error", keyer, row.name)
			}
		})
	}
	test.Run("an untracked file", func(test *testing.T) {
		test.Parallel()
		repository := wholeKeyRepository(test)
		before := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
		if writeError := os.WriteFile(
			filepath.Join(repository.Root, "notes.txt"),
			[]byte("untracked\n"),
			0o644,
		); writeError != nil {
			test.Fatal(writeError)
		}
		after := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
		readsExpectList(
			test,
			"the packages whose key moved for a file nothing tracks or reads",
			wholeKeyMoved(before, after),
			[]string{},
		)
	})
}

func TestAUnitKeyRefusesAPackageOutsideTheModuleAndOneGoDoesNotList(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(test, wholeKeyRepository(test), Policy{})
	for _, row := range []struct {
		importPath string
		wanted     string
	}{
		{"other.test/x", "isn't a package of the tree's module"},
		{"example.test/mx", "isn't a package of the tree's module"},
		{wholeKeyModule + "/nothing", "doesn't list"},
	} {
		result, keyError := keyer.Key(wholeKeyShared(), Unit{Package: row.importPath})
		if keyError == nil || !strings.Contains(keyError.Error(), row.wanted) {
			test.Errorf(
				"Key of %s is %q, %v, want an error saying %q",
				row.importPath,
				result.Key,
				keyError,
				row.wanted,
			)
		}
	}
}

func TestAPackagesAreTheTreesOwnWithTestsSortedAndEachOnce(test *testing.T) {
	test.Parallel()
	ordered := []*listedPackage{
		{ImportPath: "example.test/m/z", XTestGoFiles: []string{"z_test.go"}},
		{ImportPath: "example.test/m", TestGoFiles: []string{"m_test.go"}},
		{ImportPath: "example.test/m/a", TestGoFiles: []string{"a_test.go"}},
		{ImportPath: "example.test/m/a", TestGoFiles: []string{"a_test.go"}},
		{ImportPath: "example.test/m/a [example.test/m/a.test]", TestGoFiles: []string{"a_test.go"}},
		{ImportPath: "example.test/m/a.test", TestGoFiles: []string{"a_test.go"}},
		{ImportPath: "example.test/m/b", ForTest: "example.test/m/c", TestGoFiles: []string{"b_test.go"}},
		{ImportPath: "example.test/m/notests", GoFiles: []string{"notests.go"}},
		{ImportPath: "example.test/mx", TestGoFiles: []string{"x_test.go"}},
		{ImportPath: "fmt", Standard: true, TestGoFiles: []string{"fmt_test.go"}},
	}
	keyer := &Keyer{
		run:        closureTestRunner,
		moduleKeys: map[string]moduleKeying{},
		listing:    &listing{module: "example.test/m", ordered: ordered},
	}
	readsExpectList(
		test,
		"Packages()",
		keyer.Packages(),
		[]string{"example.test/m", "example.test/m/a", "example.test/m/z"},
	)
}

func TestAPackageDirectoryIsTheImportPathBelowTheModuleAndNoOtherPathHasOne(test *testing.T) {
	test.Parallel()
	keyer := &Keyer{
		run:        closureTestRunner,
		moduleKeys: map[string]moduleKeying{},
		listing:    &listing{module: "example.test/m"},
	}
	for _, row := range []struct {
		importPath string
		want       string
	}{
		{"example.test/m", "."},
		{"example.test/m/a", "a"},
		{"example.test/m/a/b", "a/b"},
	} {
		got, directoryError := keyer.PackageDirectory(row.importPath)
		if directoryError != nil || got != row.want {
			test.Errorf("PackageDirectory(%q) = %q, %v, want %q", row.importPath, got, directoryError, row.want)
		}
	}
	for _, importPath := range []string{"example.test/mx", "other.test/x", "example.test", ""} {
		if got, directoryError := keyer.PackageDirectory(importPath); directoryError == nil {
			test.Errorf("PackageDirectory(%q) = %q, want an error: it is no package of the module", importPath, got)
		}
	}
}

func TestACompilerPackagesAreTheModulesPathsOfTheDeclaredDirectoriesSortedAndEachOnce(test *testing.T) {
	test.Parallel()
	keyer := &Keyer{
		run:        closureTestRunner,
		moduleKeys: map[string]moduleKeying{},
		listing:    &listing{module: "example.test/m"},
		compilers:  map[string][]string{"a": {"y", "x", "y"}, "b": {"z"}},
	}
	readsExpectList(
		test,
		"compilerPackages(a)",
		keyer.compilerPackages("a"),
		[]string{"example.test/m/x", "example.test/m/y"},
	)
	readsExpectList(test, "compilerPackages(none)", keyer.compilerPackages("c"), nil)
}
