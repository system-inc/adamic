package unit_key

import (
	"maps"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// foldersPackage is a package's one source file, in a package no unit of the fixture imports or tests.
func foldersPackage(name string) string {
	return "package " + name + "\n"
}

// foldersRepository is wholeKeyRepository with a package beneath lib that nothing imports, lib/inner, and one beneath
// the compiler, compiler/inner.
func foldersRepository(test *testing.T) gate_fixture.Repository {
	test.Helper()
	files := wholeKeyFiles()
	maps.Copy(files, map[string]string{
		"lib/inner/inner.go":      foldersPackage("inner"),
		"compiler/inner/inner.go": foldersPackage("inner"),
	})
	repository := gate_fixture.NewRepository(test)
	repository.Commit(files)
	return repository
}

// A unit's key moves for a name that comes or goes directly in the folder of a package its builds reach, its own, one
// its closure links and one its compiler links, and for nothing further down: lib is linked by mid and top, and solo's
// tests build the compiler. A package beneath a folder is no unit's and no file any key reads, so only the folder's
// names say it's there. Mutants: a subfolder left out of the names, so a package added beneath one moves nothing; the
// folders of the unit's own closure held alone, so one added beneath the compiler moves nothing; and each file further
// down held by its name, so a file added inside a folder that is there already moves the key.
func TestAUnitKeyMovesForANameInTheFolderOfAPackageItsBuildsReach(test *testing.T) {
	test.Parallel()
	policy := Policy{BaseCompilerMap: []byte(`{"version":1,"packages":{"solo":["compiler"]}}`)}
	for _, row := range []struct {
		name    string
		change  map[string]string
		removed []string
		want    []string
	}{
		{
			name:   "a package added beneath a package others link",
			change: map[string]string{"lib/added/added.go": foldersPackage("added")},
			want:   []string{"lib", "mid", "top"},
		},
		{
			name:   "a package added beneath a unit's own",
			change: map[string]string{"top/added/added.go": foldersPackage("added")},
			want:   []string{"top"},
		},
		{
			name:   "a package added beneath a unit's compiler",
			change: map[string]string{"compiler/added/added.go": foldersPackage("added")},
			want:   []string{"solo"},
		},
		{
			name:    "the one package beneath a package taken away",
			removed: []string{"lib/inner/inner.go"},
			want:    []string{"lib", "mid", "top"},
		},
		{
			name: "a file added inside folders that are there already",
			change: map[string]string{
				"lib/inner/more.go":      foldersPackage("inner"),
				"compiler/inner/more.go": foldersPackage("inner"),
			},
			want: []string{},
		},
		{
			name:   "a package added two folders down",
			change: map[string]string{"lib/inner/deeper/deeper.go": foldersPackage("deeper")},
			want:   []string{},
		},
		{
			name:   "a package added beneath one no unit reaches",
			change: map[string]string{"other/added/added.go": foldersPackage("added")},
			want:   []string{},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			repository := foldersRepository(test)
			before := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), wholeKeyShared())
			repository.Commit(row.change, row.removed...)
			after := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), wholeKeyShared())
			readsExpectList(test, "the packages whose key moved", wholeKeyMoved(before, after), row.want)
			for name, result := range after {
				// Nothing but the folders says these changes: every other part of the key stays as it was.
				parts := result.Parts
				parts.Folders = before[name].Parts.Folders
				key, keyError := parts.Key()
				if keyError != nil {
					test.Fatal(keyError)
				}
				if key != before[name].Key {
					test.Errorf("%s's key moves by more than its folders", name)
				}
			}
		})
	}
}

// The folders a key holds are said by its sets, each itself and nothing beneath it, and inside a submodule the tree
// tracks no name, so a package's folder there is held by nothing but the submodule's commit. A subfolder is held by
// its name, a file by its name and mode. Mutant: a folder inside a submodule held by the names the tree tracks there,
// which are none.
func TestAUnitKeysSetsHoldThePackageFoldersItNames(test *testing.T) {
	test.Parallel()
	repository := foldersRepository(test)
	readsPinGitlink(test, repository, "vendored/sub", "1111111111111111111111111111111111111111")
	keyer := wholeKeyOpen(test, repository, Policy{})
	result, keyError := keyer.Key(wholeKeyShared(), Unit{Package: wholeKeyModule + "/mid"})
	if keyError != nil {
		test.Fatal(keyError)
	}
	readsExpectList(test, "the folders mid's key holds", result.Sets.Folders, []string{"lib", "mid"})
	for directory, want := range map[string]bool{
		"lib":          true,
		"mid":          true,
		"lib/inner":    false,
		"lib/testdata": false,
		"top":          false,
		".":            false,
	} {
		if held, rule := result.Sets.Holds(directory); held != want {
			test.Errorf("Sets.Holds(%q) is %t (%s), want %t", directory, held, rule, want)
		}
	}
	names, namesError := keyer.folderNames("lib")
	if namesError != nil {
		test.Fatal(namesError)
	}
	if want := [][2]string{
		{"lib/inner/", "folder"},
		{"lib/lib.go", "name 100644"},
		{"lib/lib_test.go", "name 100644"},
		{"lib/testdata/", "folder"},
	}; !slices.Equal(names, want) {
		test.Errorf("lib's folder holds the names %q, want %q", names, want)
	}
	root := keyer.Tree().Root()
	folders, foldersError := keyer.coveredFolders([]*listedPackage{
		{ImportPath: wholeKeyModule + "/lib", Directory: root + "/lib"},
		{ImportPath: "example.test/sub", Directory: root + "/vendored/sub"},
		{ImportPath: "fmt", Directory: root + "/solo", Standard: true},
	})
	if foldersError != nil {
		test.Fatal(foldersError)
	}
	readsExpectList(test, "the folders the tree can name", folders, []string{"lib"})
}
