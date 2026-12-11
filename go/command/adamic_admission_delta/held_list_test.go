package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// checkHeldStopRow holds one row of a held-stop list to the tree at root: its program is there, the row's hatch is
// that program's line as the row quotes it, a language hatch's ruling is an id Adamic.md declares once, whose ruling
// says the row's opening words, and the test the row names is in its file and the file names the
// program, by its file name, by its directory's path from the test's own, or by that directory's last segment as a path
// piece or a string, as a test that walks the directory does. readHeldStops reads a row's form; this reads what the
// form points at, so a row can't name a hatch, a ruling or a test the tree doesn't hold.
func checkHeldStopRow(root string, stop heldStop) error {
	source, readError := os.ReadFile(filepath.Join(root, stop.Path))
	if readError != nil {
		return fmt.Errorf("%s: its program: %w", stop.Path, readError)
	}
	hatch := heldStopHatch.FindStringSubmatch(stop.Hatch)
	if hatch == nil {
		return fmt.Errorf("%s: hatch %q isn't <kind>[ (<detail>)], line <n>: <text>", stop.Path, stop.Hatch)
	}
	if quotesLineError := quotesLine(source, hatch[3], hatch[4]); quotesLineError != nil {
		return fmt.Errorf("%s: its hatch: %w", stop.Path, quotesLineError)
	}
	if hatch[1] == "language" {
		ruling := heldStopRuling.FindStringSubmatch(hatch[2])
		if ruling == nil {
			return fmt.Errorf("%s: its language hatch cites no ruling", stop.Path)
		}
		rulings, readError := os.ReadFile(filepath.Join(root, "Adamic.md"))
		if readError != nil {
			return fmt.Errorf("%s: its ruling: %w", stop.Path, readError)
		}
		if saysInRulingError := saysInRuling(rulings, ruling[1], ruling[2]); saysInRulingError != nil {
			return fmt.Errorf("%s: its ruling, Adamic.md#%s: %w", stop.Path, ruling[1], saysInRulingError)
		}
	}
	test := heldStopTest.FindStringSubmatch(stop.Test)
	if test == nil {
		return fmt.Errorf("%s: test %q isn't <repository path>_test.go: <TestName>", stop.Path, stop.Test)
	}
	data, readError := os.ReadFile(filepath.Join(root, test[1]))
	if readError != nil {
		return fmt.Errorf("%s: its test: %w", stop.Path, readError)
	}
	text := string(data)
	if !strings.Contains(text, "func "+test[2]+"(") {
		if holdsFamilyError := holdsFamily(root, test[1], test[2], text); holdsFamilyError != nil {
			return fmt.Errorf("%s: %s holds no func %s, %w", stop.Path, test[1], test[2], holdsFamilyError)
		}
	}
	directory := path.Dir(stop.Path)
	segment := path.Base(directory)
	relative, relativePathError := filepath.Rel(path.Dir(test[1]), directory)
	if relativePathError != nil {
		return relativePathError
	}
	for _, name := range []string{
		path.Base(stop.Path),
		filepath.ToSlash(relative),
		`"` + segment + `"`,
		segment + "/",
		"/" + segment + `"`,
	} {
		if strings.Contains(text, name) {
			return nil
		}
	}
	return fmt.Errorf("%s: %s names neither the program nor its directory", stop.Path, test[1])
}

// familyRunner is a row of a package's families table (families_test.go): a family's test name and the runner each
// of its generated shards calls. A row is written on one line or, as gofmt lays out a keyed literal over several, one
// field to a line with its values aligned, so the fields' spacing is free; [^{}] keeps the runner within the row's own
// braces, since a row's solo list opens a brace of its own after its runner.
var familyRunner = regexp.MustCompile(`\{\s*name:\s*"(Test[A-Za-z0-9_]*)",[^{}]*?\brunner:\s*"([A-Za-z0-9_]+)"`)

// holdsFamily says a test that isn't a func of its own is a family of the test file's package: the families table
// names it and its runner, the generated wrappers (families_generated_test.go) hold its first shard, and the test
// file, text, defines the runner. So a row names the family whose runner holds its program, as a shard's name can't.
func holdsFamily(root, testFile, name, text string) error {
	directory := filepath.Join(root, path.Dir(testFile))
	table, readError := os.ReadFile(filepath.Join(directory, "families_test.go"))
	if readError != nil {
		return fmt.Errorf("and its package has no families table: %w", readError)
	}
	runner := ""
	for _, family := range familyRunner.FindAllStringSubmatch(string(table), -1) {
		if family[1] == name {
			runner = family[2]
		}
	}
	if runner == "" {
		return fmt.Errorf("and no family of its package is named so")
	}
	generated, readError := os.ReadFile(filepath.Join(directory, "families_generated_test.go"))
	if readError != nil {
		return fmt.Errorf("and its family has no generated wrappers: %w", readError)
	}
	if !strings.Contains(string(generated), "func "+name+"_000(") {
		return fmt.Errorf("and its family's first shard isn't generated")
	}
	if !strings.Contains(text, "func "+runner+"(") {
		return fmt.Errorf("and it doesn't define the family's runner %s", runner)
	}
	return nil
}

// quotesLine says the 1-based line number of source, trimmed, is text.
func quotesLine(source []byte, number, text string) error {
	at, parseError := strconv.Atoi(number)
	if parseError != nil {
		return parseError
	}
	lines := strings.Split(string(source), "\n")
	if at > len(lines) {
		return fmt.Errorf("line %d is past the end, %d lines", at, len(lines))
	}
	if got := strings.TrimSpace(lines[at-1]); got != text {
		return fmt.Errorf("line %d is %q, not %q", at, got, text)
	}
	return nil
}

// saysOnce says text says words exactly once. A language hatch cites its ruling by its id and by its opening words,
// and both are held: the id never moves as rulings land, and the words keep the hatch reading as the ruling it names
// (Language on #d358hc1).
func saysOnce(text []byte, words string) error {
	if count := strings.Count(string(text), words); count != 1 {
		return fmt.Errorf("%q is said %d times, not once", words, count)
	}
	return nil
}

// saysInRuling says Adamic.md declares the id's anchor once and its ruling, the text from the anchor to the next
// ruling's anchor or the next heading, says the words.
func saysInRuling(text []byte, id, words string) error {
	anchor := `<a id="` + id + `"></a>`
	if saysOnceError := saysOnce(text, anchor); saysOnceError != nil {
		return saysOnceError
	}
	ruling := string(text)[strings.Index(string(text), anchor)+len(anchor):]
	if end := strings.Index(ruling, `<a id="`); end >= 0 {
		ruling = ruling[:end]
	}
	if end := strings.Index(ruling, "\n#"); end >= 0 {
		ruling = ruling[:end]
	}
	if !strings.Contains(ruling, words) {
		return fmt.Errorf("its ruling doesn't say %q", words)
	}
	return nil
}

// The repository's own held-stop list is read, and every row's program, hatch line, ruling and test are the tree's.
// This is #d358hc1's guard: a row whose test stops naming its program, or whose program's hatch line moves, reds here
// before the daily run reads the list.
func TestHeldStopListHoldsItsRows(test *testing.T) {
	test.Parallel()
	root := filepath.Join("..", "..", "..")
	list, readHeldStopsError := readHeldStops(filepath.Join(root, "go/tests/admission/held-stops.json"))
	if readHeldStopsError != nil {
		test.Fatal(readHeldStopsError)
	}
	for _, stop := range list.Stops {
		if checkHeldStopRowError := checkHeldStopRow(root, stop); checkHeldStopRowError != nil {
			test.Error(checkHeldStopRowError)
		}
	}
}

// heldStopReads are the places the tools line's executors.txt keys go/command/adamic_admission_delta on for what
// TestHeldStopListHoldsItsRows reads, each a prefix and a suffix as the reads line's glob reads it (its * crossing
// slashes): a row's program, a row's test file and that package's families tables. A row outside them would be read
// by the test and held by no key, so an edit to it alone would reuse the unit's pass (Adamic Loom's must on #z0h4bpd).
var heldStopReads = []struct{ prefix, suffix string }{
	// Reads: go/tests/oracle/testdata/*.a
	{"go/tests/oracle/testdata/", ".a"},
	// Reads: go/tests/oracle/testdata/*.ts
	{"go/tests/oracle/testdata/", ".ts"},
	// Reads: go/compiler/lower/testdata/*.a
	{"go/compiler/lower/testdata/", ".a"},
	// Reads: go/compiler/lower/testdata/*.ts
	{"go/compiler/lower/testdata/", ".ts"},
	// Reads: go/tests/typescript/interface_downcasts/*.ts
	{"go/tests/typescript/interface_downcasts/", ".ts"},
	// Reads: go/tests/typescript/fixtures/*.a
	{"go/tests/typescript/fixtures/", ".a"},
	// Reads: go/tests/oracle/*_test.go
	{"go/tests/oracle/", "_test.go"},
	// Reads: go/compiler/lower/*_test.go
	{"go/compiler/lower/", "_test.go"},
}

// heldStopKeyed says file sits in one of heldStopReads' places.
func heldStopKeyed(file string) bool {
	for _, place := range heldStopReads {
		if strings.HasPrefix(file, place.prefix) && strings.HasSuffix(file, place.suffix) {
			return true
		}
	}
	return false
}

// Every row's program and test file, and so its package's families tables, sit where the unit's key reads, so an edit
// to any of them moves the key. The list and Adamic.md are read whole, keyed by name. A row elsewhere
// reds here until the tools line names its place and heldStopReads mirrors it. Mutant: a row's program outside every
// place, red.
func TestHeldStopRowsSitWhereTheKeyReads(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/admission/held-stops.json
	list, readHeldStopsError := readHeldStops(filepath.Join("..", "..", "tests", "admission", "held-stops.json"))
	if readHeldStopsError != nil {
		test.Fatal(readHeldStopsError)
	}
	// Reads: Adamic.md
	for _, stop := range list.Stops {
		if !heldStopKeyed(stop.Path) {
			test.Errorf(
				"%s: its program sits outside every place go/command/adamic_admission_delta's key reads (heldStopReads): add its place to the tools line's executors.txt and here",
				stop.Path,
			)
		}
		named := heldStopTest.FindStringSubmatch(stop.Test)
		if named == nil {
			test.Errorf("%s: test %q isn't <repository path>_test.go: <TestName>", stop.Path, stop.Test)
			continue
		}
		if !heldStopKeyed(named[1]) {
			test.Errorf(
				"%s: its test %s sits outside every place go/command/adamic_admission_delta's key reads (heldStopReads): add its place to the tools line's executors.txt and here",
				stop.Path,
				named[1],
			)
		}
	}
}

// The guard refuses a row whose hatch line isn't the program's, whose ruling words aren't said once, whose test file
// lacks its func and holds no family of that name whose runner it defines, or names neither the program nor its
// directory, and one whose program is gone. It reads a row whose test names the program, one whose test walks its
// directory, and one whose family's runner, in the named file, walks it. Mutant (agreement.mutants.md): quotesLine's
// comparison dropped, so the moved hatch line reads.
func TestHeldStopRowCheckRefuses(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for name, text := range map[string]string{
		"corpus/walked/viewed.a": "interface View { x: string }\nconst base = {};\nconst viewed = base as View;\n",
		"Adamic.md": "# Adamic\n\n- <a id=\"library.array-writes\"></a>Array writes " +
			"only at an existing index.\n- <a id=\"records.own-keys-only\"></a>Twice said.\n- <a " +
			"id=\"records.own-keys-only\"></a>Twice said.\n",
		"go/tests/oracle/a_test.go":                  "package oracle\n\nfunc TestNames(t *testing.T) { run(\"viewed.a\") }\n",
		"go/tests/oracle/b_test.go":                  "package oracle\n\nfunc TestWalks(t *testing.T) { walk(filepath.Join(\"corpus\", \"walked\")) }\n",
		"go/tests/oracle/families_test.go":           "package oracle\n\nvar families = []family{\n\t{name: \"TestAgrees\", shards: 2, runner: \"runAgreesShard\", keys: paths},\n\t{\n\t\tname:    \"TestLaidOut\",\n\t\tshards:  2,\n\t\trunner:  \"runLaidOutShard\",\n\t\tkeys:    paths,\n\t\tsolo:    []string{\"walked/viewed.a\"},\n\t},\n\t{\n\t\tname:   \"TestUnrun\",\n\t\tshards: 2,\n\t\tsolo:   []string{\"walked/viewed.a\"},\n\t},\n\t{name: \"TestNext\", shards: 2, runner: \"runLaidOutShard\", keys: paths},\n}\n",
		"go/tests/oracle/families_generated_test.go": "package oracle\n\nfunc TestAgrees_000(t *testing.T) { runAgreesShard(t, 0) }\n\nfunc TestLaidOut_000(t *testing.T) { runLaidOutShard(t, 0) }\n\nfunc TestUnrun_000(t *testing.T) { runLaidOutShard(t, 0) }\n",
		"go/tests/oracle/e_test.go":                  "package oracle\n\nfunc runAgreesShard(t *testing.T, shard int) { walk(\"walked/\") }\n\nfunc runLaidOutShard(t *testing.T, shard int) { walk(\"walked/\") }\n",
		"go/tests/oracle/c_test.go":                  "package oracle\n\nfunc TestOther(t *testing.T) { run(\"other.a\") }\n",
	} {
		if createDirectoryError := os.MkdirAll(
			filepath.Dir(filepath.Join(root, name)),
			0o755,
		); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	row := func(hatch, test string) heldStop {
		return heldStop{Path: "corpus/walked/viewed.a", Stderr: "adamic: panic: held\n", Hatch: hatch, Test: test}
	}
	const cast = "cast, line 3: const viewed = base as View;"
	for name, stop := range map[string]heldStop{
		"a test naming the program":                 row(cast, "go/tests/oracle/a_test.go: TestNames"),
		"a family whose runner walks its directory": row(cast, "go/tests/oracle/e_test.go: TestAgrees"),
		"a family laid out a field to a line":       row(cast, "go/tests/oracle/e_test.go: TestLaidOut"),
		"a test walking its directory":              row(cast, "go/tests/oracle/b_test.go: TestWalks"),
		"a language hatch": row(
			`language (Adamic.md#library.array-writes, "Array writes only at"), line 3: const viewed = base as View;`,
			"go/tests/oracle/a_test.go: TestNames",
		),
	} {
		if checkHeldStopRowError := checkHeldStopRow(root, stop); checkHeldStopRowError != nil {
			test.Errorf("%s: %v, want it read", name, checkHeldStopRowError)
		}
	}
	gone := row(cast, "go/tests/oracle/a_test.go: TestNames")
	gone.Path = "corpus/walked/gone.a"
	for name, stop := range map[string]heldStop{
		"a hatch line moved": row(
			"cast, line 2: const viewed = base as View;",
			"go/tests/oracle/a_test.go: TestNames",
		),
		"a hatch line past the end": row(
			"cast, line 9: const viewed = base as View;",
			"go/tests/oracle/a_test.go: TestNames",
		),
		"a ruling whose words aren't said": row(
			`language (Adamic.md#library.array-writes, "Array writes past the end"), line 3: const viewed = base as `+
				`View;`,
			"go/tests/oracle/a_test.go: TestNames",
		),
		"a ruling whose words are another ruling's": row(
			`language (Adamic.md#library.array-writes, "Twice said"), line 3: const viewed = base as View;`,
			"go/tests/oracle/a_test.go: TestNames",
		),
		"a ruling whose id is declared twice": row(
			`language (Adamic.md#records.own-keys-only, "Twice said"), line 3: const viewed = base as View;`,
			"go/tests/oracle/a_test.go: TestNames",
		),
		"a ruling whose id isn't declared": row(
			`language (Adamic.md#casts.union-member-downcast, "Array writes only at"), line 3: const viewed = base `+
				`as View;`,
			"go/tests/oracle/a_test.go: TestNames",
		),
		"a test func the file lacks":         row(cast, "go/tests/oracle/a_test.go: TestWalks"),
		"a family whose runner is elsewhere": row(cast, "go/tests/oracle/a_test.go: TestAgrees"),
		"a family its table lacks":           row(cast, "go/tests/oracle/e_test.go: TestOthers"),
		"a family whose row names no runner": row(cast, "go/tests/oracle/e_test.go: TestUnrun"),
		"a test naming another program":      row(cast, "go/tests/oracle/c_test.go: TestOther"),
		"a test file that isn't there":       row(cast, "go/tests/oracle/d_test.go: TestNames"),
		"a program that's gone":              gone,
	} {
		if checkHeldStopRowError := checkHeldStopRow(root, stop); checkHeldStopRowError == nil {
			test.Errorf("%s: read, want it refused", name)
		}
	}
}
