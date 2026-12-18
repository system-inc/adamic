package unit_key

import (
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// midIsSolosCompiler declares the fixture's mid, which links lib, as the compiler of solo, a package that imports
// nothing: whatever solo's key holds of mid and lib it holds because mid is declared.
const midIsSolosCompiler = `{"version":1,"packages":{"solo":["mid"]}}`

func TestAUnitKeyMovesForAPackageWhoseCompilerHoldsAFileBesideAPackageItLinks(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name   string
		policy Policy
		change map[string]string
		want   []string
	}{
		{
			"a testdata file beside a package the compiler links",
			Policy{BaseCompilerMap: []byte(midIsSolosCompiler)},
			map[string]string{"lib/testdata/data.txt": "lib's data, edited\n"},
			[]string{"lib", "mid", "solo", "top"},
		},
		{
			"a testdata file in a directory below one the compiler links",
			Policy{BaseCompilerMap: []byte(midIsSolosCompiler)},
			map[string]string{"lib/testdata/deep/data.txt": "lib's deeper data, edited\n"},
			[]string{"lib", "mid", "solo", "top"},
		},
		{
			"a testdata file beside the compiler's own package",
			Policy{BaseCompilerMap: []byte(midIsSolosCompiler)},
			map[string]string{"mid/testdata/data.txt": "mid's data, edited\n"},
			[]string{"mid", "solo", "top"},
		},
		{
			"a file added beside a package the compiler links",
			Policy{CandidateCompilerMap: []byte(midIsSolosCompiler)},
			map[string]string{"lib/fixture.sh": "echo fixture\n"},
			[]string{"lib", "mid", "solo", "top"},
		},
		{
			"the same edit when no map declares the compiler",
			Policy{},
			map[string]string{"lib/testdata/data.txt": "lib's data, edited\n"},
			[]string{"lib", "mid", "top"},
		},
		{
			"a file beside no package the compiler links",
			Policy{BaseCompilerMap: []byte(midIsSolosCompiler)},
			map[string]string{"solo/notes.txt": "notes\n", "README.md": "readme, edited\n"},
			[]string{"solo"},
		},
		{
			"a package nothing the compiler links imports",
			Policy{BaseCompilerMap: []byte(midIsSolosCompiler)},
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

func TestAUnitKeyMovesForAPackageWhoseCompilerHasAReadsLine(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name   string
		policy Policy
		change map[string]string
		want   []string
	}{
		{
			"a file the compiler's reads line names, edited",
			Policy{
				BaseCompilerMap:    []byte(midIsSolosCompiler),
				CandidateExecutors: []byte("reads mid shared/data.txt\n"),
			},
			map[string]string{"shared/data.txt": "shared data, edited\n"},
			[]string{"mid", "solo"},
		},
		{
			"a file the compiler's reads line names in the base's file, edited",
			Policy{
				BaseCompilerMap: []byte(midIsSolosCompiler),
				BaseExecutors:   []byte("reads mid shared/data.txt\n"),
			},
			map[string]string{"shared/data.txt": "shared data, edited\n"},
			[]string{"mid", "solo"},
		},
		{
			"the same edit when no reads line names the file",
			Policy{BaseCompilerMap: []byte(midIsSolosCompiler)},
			map[string]string{"shared/data.txt": "shared data, edited\n"},
			[]string{},
		},
		{
			"the same edit when the line is a package's that isn't the compiler",
			Policy{
				BaseCompilerMap: []byte(midIsSolosCompiler),
				BaseExecutors:   []byte("reads lib shared/data.txt\n"),
			},
			map[string]string{"shared/data.txt": "shared data, edited\n"},
			[]string{"lib"},
		},
		{
			"a path the compiler's paths line names, added",
			Policy{
				BaseCompilerMap: []byte(midIsSolosCompiler),
				BaseExecutors:   []byte("reads mid shared/*.txt paths\n"),
			},
			map[string]string{"shared/more.txt": "more\n"},
			[]string{"mid", "solo"},
		},
		{
			"a path the compiler's paths line names, edited",
			Policy{
				BaseCompilerMap: []byte(midIsSolosCompiler),
				BaseExecutors:   []byte("reads mid shared/*.txt paths\n"),
			},
			map[string]string{"shared/data.txt": "shared data, edited\n"},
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

func TestAUnitKeyHoldsAFileByContentOnceWhenItsCompilerNamesItAndItReadsItsOwn(test *testing.T) {
	test.Parallel()
	repository := wholeKeyRepository(test)
	unit := Unit{Package: wholeKeyModule + "/solo"}
	keyOf := func(executors string) string {
		keyer := wholeKeyOpen(test, repository, Policy{
			BaseCompilerMap: []byte(midIsSolosCompiler),
			BaseExecutors:   []byte(executors),
		})
		result, keyError := keyer.Key(wholeKeyShared(), unit)
		if keyError != nil {
			test.Fatal(keyError)
		}
		return result.Key
	}
	const solosRead = "reads solo shared/data.txt\n"
	alone := keyOf(solosRead)
	named := keyOf(solosRead + "reads mid shared/*.txt paths\n")
	if named != alone {
		test.Errorf("solo keys as %s when its compiler names a file solo reads by content, want %s as without", named, alone)
	}
}

func TestAUnitKeyRefusesAPackageWhoseCompilersReadsLineTheGrammarRefuses(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(
		test,
		wholeKeyRepository(test),
		Policy{
			BaseCompilerMap: []byte(midIsSolosCompiler),
			BaseExecutors:   []byte("reads mid shared/data.txt bogus\n"),
		},
	)
	if _, keyError := keyer.Key(wholeKeyShared(), Unit{Package: wholeKeyModule + "/solo"}); keyError == nil {
		test.Error("Key of solo keyed it with a compiler whose reads line the grammar refuses, want the line's error")
	}
	if _, keyError := keyer.Key(wholeKeyShared(), Unit{Package: wholeKeyModule + "/lib"}); keyError != nil {
		test.Errorf("Key of lib failed for a line of mid's, a package that isn't lib's compiler: %v", keyError)
	}
}

func TestAUnitKeyMovesForAPackageWhoseCompilerHoldsAFileBesideAPackageItLinksWhenItsModulesAreKeyedWhole(
	test *testing.T,
) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	files := wholeKeyFiles()
	files["vendor/modules.txt"] = "\n"
	repository.Commit(files)
	policy := Policy{BaseCompilerMap: []byte(midIsSolosCompiler)}
	before := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), wholeKeyShared())
	if before["solo"].ModulesWhole == "" {
		test.Fatal("solo's modules are keyed by entries beside a tracked vendor/modules.txt, want the module files whole")
	}
	repository.Commit(map[string]string{"lib/testdata/data.txt": "lib's data, edited\n"})
	after := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), wholeKeyShared())
	readsExpectList(
		test,
		"the packages whose key moved",
		wholeKeyMoved(before, after),
		[]string{"lib", "mid", "solo", "top"},
	)
}
