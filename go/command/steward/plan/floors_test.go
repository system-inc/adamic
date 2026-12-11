package plan

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The Go files below name test_guard's import path only through testGuardImport, and every call to MemoryLimit sits in
// a string, so neither run.py's memory floor census nor the floors check reads this file as a reader.

// guardImport is the import of test_guard as a Go file spells it, by its own name.
const guardImport = "import \"" + testGuardImport + "\"\n"

// memoryReader is a Go file of package name that reads its unit's memory limit on line 5.
func memoryReader(name string) string {
	return "package " + name + "\n\n" + guardImport + "\nfunc limit() { _, _ = test_guard.MemoryLimit() }\n"
}

// plainReader is a Go file, no test, that names MemoryLimit in a comment and reads it on line 9.
const plainReader = "package plain\n" +
	"\n" +
	"import (\n" +
	"\t\"" + testGuardImport + "\"\n" +
	")\n" +
	"\n" +
	"// Budget sizes itself from test_guard.MemoryLimit(), which this comment only names.\n" +
	"func Budget() int64 {\n" +
	"\tlimit, _ := test_guard.MemoryLimit()\n" +
	"\treturn limit\n" +
	"}\n"

// aliasedReader imports test_guard under another name and takes MemoryLimit as a value on line 5.
const aliasedReader = "package aliased_test\n\nimport guard \"" + testGuardImport + "\"\n\n" +
	"var limit = guard.MemoryLimit\n"

// dottedReader imports test_guard with a dot and calls MemoryLimit by its bare name on line 5.
const dottedReader = "package dotted\n\nimport . \"" + testGuardImport + "\"\n\nfunc Limit() { _, _ = MemoryLimit() }\n"

// wordsOnly imports test_guard and names MemoryLimit only in a comment and a string, which read nothing.
const wordsOnly = "package words\n" +
	"\n" +
	guardImport +
	"\n" +
	"// Words names test_guard.MemoryLimit() here.\n" +
	"func Words() string { _ = test_guard.Share; return \"test_guard.MemoryLimit()\" }\n"

// otherGuard calls the MemoryLimit of another package named test_guard, which reads nothing.
const otherGuard = "package other\n\nimport \"example.com/standin/test_guard\"\n\n" +
	"func Limit() { _, _ = test_guard.MemoryLimit() }\n"

// blankGuard imports test_guard for its effects alone and calls a MemoryLimit of its own, which reads nothing.
const blankGuard = "package blank\n\nimport _ \"" + testGuardImport + "\"\n\n" +
	"func MemoryLimit() (int64, bool) { return 0, false }\n\nfunc Limit() { _, _ = MemoryLimit() }\n"

// unitNeedsOf is a unit-needs.json declaring each unit line given, as the gate's own spells it.
func unitNeedsOf(units ...string) string {
	return "{\n    \"version\": 1,\n    \"units\": [\n        " + strings.Join(units, ",\n        ") + "\n    ]\n}\n"
}

// The floors check names each reader of the unit's memory limit whose package the base's unit-needs.json gives no
// floor, on its first read, when the change added or changed its file, and notes one the change didn't touch: a read
// by test_guard's own name, an alias or a dot import, in a test or not, and in a file that doesn't parse up to its
// fault. Nothing else is a reader: not a package with a floor, not test_guard's own tests, not words in a comment or a
// string, not another package named test_guard, not a blank import, not a file that isn't Go. Mutants: test_guard's own
// tests read; an alias read as test_guard; a dot import read as none; a read the change didn't touch red; any package
// named test_guard read as it.
func TestFloorsNamesAReaderWithNoFloorWhereTheChangeTouchesIt(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod":                      goModule,
		unitNeedsPath:                 unitNeedsOf(`{"package": "floored", "memoryMegabytes": 4096}`),
		"floored/floored_test.go":     memoryReader("floored_test"),
		"untouched/untouched_test.go": memoryReader("untouched_test"),
	})
	candidate := made.commit(map[string]string{
		"floored/floored_test.go":                    memoryReader("floored_test") + "\nfunc more() {}\n",
		"plain/plain.go":                             plainReader,
		"aliased/aliased_test.go":                    aliasedReader,
		"dotted/dotted.go":                           dottedReader,
		"broken/broken.go":                           memoryReader("broken") + "\nfunc Broken( {\n",
		"words/words.go":                             wordsOnly,
		"other/other.go":                             otherGuard,
		"blank/blank.go":                             blankGuard,
		"notes/reads.txt":                            plainReader,
		"go/tests/helpers/test_guard/memory_test.go": memoryReader("test_guard_test"),
	})
	found, checkError := checkFloors(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	want := []string{
		"aliased/aliased_test.go:5 MemoryFloorUndeclared",
		"broken/broken.go:5 MemoryFloorUndeclared",
		"dotted/dotted.go:5 MemoryFloorUndeclared",
		"plain/plain.go:9 MemoryFloorUndeclared",
	}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("floors found %v, want %v", got, want)
	}
	notes := []string{"untouched/untouched_test.go:5 MemoryFloorUndeclaredOnBase"}
	if got := places(found.notes); !slices.Equal(got, notes) {
		test.Errorf("floors noted %v, want %v", got, notes)
	}
	for _, finding := range found.reds {
		if !strings.Contains(finding.Message, "the base's "+unitNeedsPath+" gives no memoryMegabytes") {
			test.Errorf("the red says %q", findingLine(finding))
		}
	}
	if len(found.reds) > 0 && !strings.HasPrefix(found.message, "a test that sizes itself from its unit's memory") {
		test.Errorf("the failure says %q", found.message)
	}
}

// A change is judged by the base's floors and never its own: a reader whose floor the candidate declares for itself
// is still named, since a floor counts once it has landed, and a candidate's table that lowers or drops a reader's
// floor is named on the table, the lowered one on its package's line, while one that raises a floor, or lowers the
// floor of a package nothing reads, is not. Mutants: the floors read at the candidate, and fresh passes; a
// floor at the base's own height read as lowered; a dropped floor read as kept.
func TestFloorsJudgesTheCandidateByTheBasesFloors(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod": goModule,
		unitNeedsPath: unitNeedsOf(
			`{"package": "kept", "memoryMegabytes": 4096}`,
			`{"package": "level", "memoryMegabytes": 3072}`,
			`{"package": "lowered", "memoryMegabytes": 7168}`,
			`{"package": "removed", "memoryMegabytes": 2048}`,
			`{"package": "idle", "memoryMegabytes": 2048}`,
			`{"name": "lowered#1/2", "cpus": 8}`,
		),
		"kept/kept_test.go":       memoryReader("kept_test"),
		"level/level_test.go":     memoryReader("level_test"),
		"lowered/lowered_test.go": memoryReader("lowered_test"),
		"removed/removed_test.go": memoryReader("removed_test"),
	})
	// The kept unit's record names lowered in quotes on line 4, which is no entry of it.
	candidate := made.commit(map[string]string{
		unitNeedsPath: unitNeedsOf(
			`{"package": "kept", "memoryMegabytes": 8192, "record": "raised past \"lowered\""}`,
			`{"package": "fresh", "memoryMegabytes": 4096}`,
			`{"package": "level", "memoryMegabytes": 3072}`,
			`{"package": "lowered", "memoryMegabytes": 1024}`,
			`{"package": "idle", "memoryMegabytes": 1024}`,
		),
		"fresh/fresh_test.go": memoryReader("fresh_test"),
	})
	found, checkError := checkFloors(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	want := []string{
		"fresh/fresh_test.go:5 MemoryFloorUndeclared",
		unitNeedsPath + " MemoryFloorRemoved",
		unitNeedsPath + ":7 MemoryFloorLowered",
	}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Fatalf("floors found %v, want %v", got, want)
	}
	for _, finding := range found.reds {
		switch finding.Rule {
		case "MemoryFloorRemoved":
			if !strings.Contains(finding.Message, "drops the memoryMegabytes of removed, 2048 at the base") {
				test.Errorf("the red says %q", findingLine(finding))
			}
		case "MemoryFloorLowered":
			if !strings.Contains(finding.Message, "lowers the memoryMegabytes of lowered to 1024, 7168 at the base") {
				test.Errorf("the red says %q", findingLine(finding))
			}
		}
	}
}

// A change that doesn't touch unit-needs.json lowers no floor, even where its table, as of the merge base, holds less
// than a base that raised the floor since. Mutant: the candidate's table compared whatever the change touched, and
// lowered is named.
func TestFloorsLeaveATableTheChangeDoesntTouchToTheBase(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	start := made.commit(map[string]string{
		"go.mod":                  goModule,
		unitNeedsPath:             unitNeedsOf(`{"package": "lowered", "memoryMegabytes": 7168}`),
		"lowered/lowered_test.go": memoryReader("lowered_test"),
	})
	base := made.commit(map[string]string{
		unitNeedsPath: unitNeedsOf(`{"package": "lowered", "memoryMegabytes": 9216}`),
	})
	made.git("checkout", "--quiet", "--detach", start)
	candidate := made.commit(map[string]string{"elsewhere/elsewhere.go": "package elsewhere\n"})
	found, checkError := checkFloors(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if len(found.reds) != 0 || len(found.notes) != 0 {
		test.Errorf("floors found %v and noted %v, want nothing", places(found.reds), places(found.notes))
	}
}

// A candidate that deletes unit-needs.json drops every reader's floor, and one whose table doesn't parse or isn't a
// file is the change's own red, naming what is wrong with it, since every floor is read from it. Mutants: a deleted
// table read as unchanged; a broken one read as holding no floors.
func TestFloorsNameACandidateTableThatDropsOrBreaksTheFloors(test *testing.T) {
	test.Parallel()
	for _, each := range []struct {
		name string
		lay  func(made fixture)
		want []string
		says string
	}{
		{
			name: "deleted",
			lay: func(made fixture) {
				made.commit(nil, unitNeedsPath)
			},
			want: []string{unitNeedsPath + " MemoryFloorRemoved"},
			says: "drops the memoryMegabytes of floored, 4096 at the base",
		},
		{
			name: "not JSON",
			lay: func(made fixture) {
				made.commit(map[string]string{unitNeedsPath: "{\"version\": 1,\n"})
			},
			want: []string{unitNeedsPath + " UnitNeedsBroken"},
			says: "the change leaves it so it doesn't parse: it isn't JSON",
		},
		{
			name: "a symbolic link",
			lay: func(made fixture) {
				link := filepath.Join(made.root, filepath.FromSlash(unitNeedsPath))
				if removeError := os.Remove(link); removeError != nil {
					made.test.Fatal(removeError)
				}
				if linkError := os.Symlink("elsewhere.json", link); linkError != nil {
					made.test.Fatal(linkError)
				}
				made.commit(nil)
			},
			want: []string{unitNeedsPath + " UnitNeedsBroken"},
			says: "the change leaves it so it has the mode 120000, not a file's",
		},
	} {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			made := newFixture(test)
			base := made.commit(map[string]string{
				"go.mod":                  goModule,
				unitNeedsPath:             unitNeedsOf(`{"package": "floored", "memoryMegabytes": 4096}`),
				"floored/floored_test.go": memoryReader("floored_test"),
			})
			each.lay(made)
			found, checkError := checkFloors(made.judged(base, made.git("rev-parse", "HEAD")))
			if checkError != nil {
				test.Fatal(checkError)
			}
			if got := places(found.reds); !slices.Equal(got, each.want) {
				test.Fatalf("floors found %v, want %v", got, each.want)
			}
			if !strings.Contains(found.reds[0].Message, each.says) {
				test.Errorf("the red says %q, want %q", found.reds[0].Message, each.says)
			}
		})
	}
}

// A base whose unit-needs.json doesn't parse, or isn't a file, keeps the check from judging, so the check doesn't
// run, which Plan ends refused, and never red, even when the candidate mends the table. Mutants: a table that doesn't
// parse reads as holding no floors, and the change is red; a symbolic link read as the file.
func TestFloorsCantRunOnABaseTableThatDoesntParse(test *testing.T) {
	test.Parallel()
	for _, each := range []struct {
		name  string
		table string
		says  string
	}{
		{name: "not JSON", table: "{\"version\": 1,", says: "doesn't parse: it isn't JSON"},
		{name: "version 2", table: `{"version": 2, "units": []}`, says: "doesn't parse: its version isn't 1"},
		{
			name:  "a floor of zero",
			table: unitNeedsOf(`{"package": "reader", "memoryMegabytes": 0}`),
			says:  "its unit 1, for the package \"reader\", needs a package and a positive whole memoryMegabytes",
		},
		{name: "a symbolic link", says: "has the mode 120000, not a file's"},
	} {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			made := newFixture(test)
			made.commit(
				map[string]string{"go.mod": goModule, "go/command/steward/policy/elsewhere.json": unitNeedsOf()},
			)
			table := filepath.Join(made.root, filepath.FromSlash(unitNeedsPath))
			if each.table == "" {
				if linkError := os.Symlink("elsewhere.json", table); linkError != nil {
					test.Fatal(linkError)
				}
			} else if writeError := os.WriteFile(table, []byte(each.table), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			base := made.commit(nil)
			// The base's table goes first, since a file written over a symbolic link is written to where it points.
			if removeError := os.Remove(table); removeError != nil {
				test.Fatal(removeError)
			}
			candidate := made.commit(map[string]string{
				unitNeedsPath:           unitNeedsOf(`{"package": "reader", "memoryMegabytes": 4096}`),
				"reader/reader_test.go": memoryReader("reader_test"),
			})
			found, checkError := checkFloors(made.judged(base, candidate))
			if checkError == nil {
				test.Fatalf("floors judged a change on a base whose table is broken, and found %v", places(found.reds))
			}
			said := checkError.Error()
			if !strings.Contains(said, each.says) || !strings.Contains(said, "fix it at the base") {
				test.Errorf("floors couldn't run, saying %q, want %q and where to fix it", said, each.says)
			}
		})
	}
}

// A base that holds no unit-needs.json gives no floor, so every reader the change adds is named, saying the base holds
// no table, while a change that adds no reader passes.
func TestFloorsWithNoTableAtTheBaseGiveNoFloor(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{"go.mod": goModule})
	quiet := made.commit(map[string]string{"quiet/quiet.go": "package quiet\n"})
	candidate := made.commit(map[string]string{"reader/reader_test.go": memoryReader("reader_test")})
	passed, passedError := checkFloors(made.judged(base, quiet))
	if passedError != nil {
		test.Fatal(passedError)
	}
	if len(passed.reds) != 0 {
		test.Errorf("a change that adds no reader found %v, want nothing", places(passed.reds))
	}
	found, checkError := checkFloors(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if got, want := places(found.reds), []string{"reader/reader_test.go:5 MemoryFloorUndeclared"}; !slices.Equal(
		got,
		want,
	) {
		test.Fatalf("floors found %v, want %v", got, want)
	}
	if !strings.Contains(found.reds[0].Message, "nothing gives a floor, since the base holds no "+unitNeedsPath) {
		test.Errorf("the red says %q", found.reds[0].Message)
	}
}

// unit-needs.json is read as run.py's unitFloors reads it: a unit that names a test unit, or no floor, is passed
// over, a later floor for a package stands over an earlier one, and the table main holds parses; anything else is an
// error, never a table of no floors.
func TestFloorsTableParsesAsRunPyReadsIt(test *testing.T) {
	test.Parallel()
	floors, parseError := parseFloors([]byte(unitNeedsOf(
		`{"package": "go/compiler/lower", "memoryMegabytes": 7168, "cpus": 8, "record": "a floor for the fit"}`,
		`{"name": "go/compiler/lower#1/2", "memoryMegabytes": 4096}`,
		`{"package": "internal/json", "cpus": 4}`,
		`{"package": "go/tests/oracle", "memoryMegabytes": 2048}`,
		`{"package": "go/tests/oracle", "memoryMegabytes": 3072}`,
	)))
	if parseError != nil {
		test.Fatal(parseError)
	}
	want := map[string]int64{"go/compiler/lower": 7168, "go/tests/oracle": 3072}
	if !maps.Equal(floors, want) {
		test.Errorf("the table gives %v, want %v", floors, want)
	}
	for _, table := range []string{
		"",
		"[]",
		`{"version": 1, "units": []} {}`,
		`{"units": []}`,
		`{"version": "1", "units": []}`,
		`{"version": 1.0, "units": []}`,
		`{"version": 1}`,
		`{"version": 1, "units": {}}`,
		unitNeedsOf(`"go/compiler/lower"`),
		unitNeedsOf(`{"package": "", "memoryMegabytes": 7168}`),
		unitNeedsOf(`{"package": 7, "memoryMegabytes": 7168}`),
		unitNeedsOf(`{"package": "go/compiler/lower", "memoryMegabytes": 0}`),
		unitNeedsOf(`{"package": "go/compiler/lower", "memoryMegabytes": -1}`),
		unitNeedsOf(`{"package": "go/compiler/lower", "memoryMegabytes": 7168.5}`),
		unitNeedsOf(`{"package": "go/compiler/lower", "memoryMegabytes": 7e3}`),
		unitNeedsOf(`{"package": "go/compiler/lower", "memoryMegabytes": "7168"}`),
		unitNeedsOf(`{"package": "go/compiler/lower", "memoryMegabytes": true}`),
		unitNeedsOf(`{"package": "go/compiler/lower", "memoryMegabytes": null}`),
	} {
		if parsed, tableError := parseFloors([]byte(table)); tableError == nil {
			test.Errorf("the table %q parsed, as %v", table, parsed)
		}
	}
}
