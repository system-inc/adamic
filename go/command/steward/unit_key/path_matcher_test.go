package unit_key

import (
	"testing"
)

// A unit's key says what each part holds by content, from the call that values it: its closure holds the files its
// test binary compiles, its reads part its declared reads, its own files and the files beside its closure's packages,
// and its modules part the module graph's files, which the key holds beyond what the unit declares. A path a paths line
// names is held by name alone, and nothing else the tree tracks is held at all. Mutants: the reads part's matcher left
// out of Declared (shared/data.txt goes unheld), and the modules part's read as declared (go.mod is declared).
func TestAUnitKeysMatchersHoldWhatEachPartValuesAndNothingElse(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(test, wholeKeyRepository(test), Policy{
		CandidateExecutors: []byte("reads mid shared/data.txt\nreads mid README.md paths\n"),
	})
	result, keyError := keyer.Key(wholeKeyShared(), Unit{Package: wholeKeyModule + "/mid"})
	if keyError != nil {
		test.Fatal(keyError)
	}
	for _, row := range []struct {
		path    string
		matcher PathMatcher
		want    string
	}{
		{"lib/lib.go", result.Declared, "its closure part reads lib/lib.go"},
		{"lib/lib_test.go", result.Declared, "its closure part reads lib/lib_test.go"},
		{"mid/mid.go", result.Declared, "its closure part reads mid/mid.go"},
		{"lib/testdata/deep/data.txt", result.Declared, "its reads part reads lib/testdata/deep/data.txt"},
		{"mid/testdata/data.txt", result.Declared, "its reads part reads mid/testdata/data.txt"},
		{"shared/data.txt", result.Declared, "its reads part reads shared/data.txt"},
		{"go.mod", result.Beyond, "its modules part reads go.mod"},
		{"go.mod", result.Declared, ""},
		{"README.md", result.Declared, ""},
		{"README.md", result.Beyond, ""},
		{"solo/solo.go", result.Declared, ""},
		{"top/top.go", result.Declared, ""},
		{"other/other.go", result.Beyond, ""},
	} {
		if reads, rule := row.matcher.Reads(row.path); rule != row.want || reads != (row.want != "") {
			test.Errorf("%s is read %t by %q, want %q", row.path, reads, rule, row.want)
		}
	}
	readsExpectList(test, "ReadNames", result.ReadNames, []string{"README.md"})
	if result.Beyond.Anything != "" {
		test.Errorf("mid's key holds the whole tree (%s), and no floor keys it so", result.Beyond.Anything)
	}
}

// A unit's key says which directories it holds as sets, every entry valued, from the calls that value its reads and its
// folders: every directory a reads line's glob matches every name under, and the folder of each package it links,
// itself alone. A folder beneath a package's holds no set, since a package added to it owns its own files. Mutants: a
// folder beneath a package's held as the package's is (mid/testdata reads held), and a glob held whatever follows its
// stars (shared/x* would hold shared).
func TestAUnitKeysSetsHoldTheDirectoriesItsPartsValueWhole(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(test, wholeKeyRepository(test), Policy{
		CandidateExecutors: []byte("reads mid shared/*\nreads mid README* paths\n"),
	})
	result, keyError := keyer.Key(wholeKeyShared(), Unit{Package: wholeKeyModule + "/mid"})
	if keyError != nil {
		test.Fatal(keyError)
	}
	for _, row := range []struct {
		directory string
		held      bool
	}{
		{"shared", true},
		{"shared/deep", true},
		{"mid", true},
		{"lib", true},
		{"mid/testdata", false},
		{"lib/testdata/deep", false},
		{".", false},
		{"solo", false},
	} {
		if held, rule := result.Sets.Holds(row.directory); held != row.held {
			test.Errorf("Sets.Holds(%q) is %t (%s), want %t", row.directory, held, rule, row.held)
		}
	}
	for _, row := range []struct {
		glob      string
		directory string
		held      bool
	}{
		{"shared/*", "shared", true},
		{"shared/*", "shared/deep", true},
		{"*", ".", true},
		{"shared/x*", "shared", false},
		{"shared/*.txt", "shared", false},
		{"shared/data.txt", "shared", false},
	} {
		if held := globHoldsEveryName(row.glob, row.directory); held != row.held {
			test.Errorf("globHoldsEveryName(%q, %q) is %t, want %t", row.glob, row.directory, held, row.held)
		}
	}
}
