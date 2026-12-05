package lint

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// libraryFileGapHeading is `GAPS.md` 7, the rules cohere judges from TypeScript's lib files.
const libraryFileGapHeading = "## 7. Rules cohere judges from TypeScript's lib files (#cz46zfk)"

// libraryFileGapRule is the one rule `GAPS.md` 7 names.
const libraryFileGapRule = "nexus/consistency-require-type-suffix"

// restatedSetLikeMembers is the body of lib's `ReadonlySetLike<T>`, restated member for member, as cohere's
// TestConsistencyRequireTypeSuffixLeavesARestatedLibInterfaceAlone spells it.
const restatedSetLikeMembers = "    readonly size: number;\n    readonly has: (value: T) => boolean;\n" +
	"    readonly keys: () => Iterator<T>;\n"

// libraryFileGapSources are cohere's cases of libraryFileGapRule that Go answers from its embedded lib files, by
// `GAPS.md` 7: a global interface restating lib's `ReadonlySetLike` at a script's top level and inside
// `declare global`. Go leaves both alone and the port, which reads no lib file, reports both. TestRulesAgree passes
// over these rows alone (libraryFileGapRow), and TestRequireTypeSuffixWaitsForLibraryFiles holds them to the gap.
var libraryFileGapSources = []string{
	"interface ReadonlySetLike<T> {\n" + restatedSetLikeMembers + "}\n",
	"export {};\n\ndeclare global {\n    interface ReadonlySetLike<T> {\n" + restatedSetLikeMembers + "    }\n}\n",
}

// libraryFileGapFinding is the start of the line the port prints for each gap row, and Go never does.
const libraryFileGapFinding = "  " + libraryFileGapRule + "  Interface \"ReadonlySetLike\" should end in"

// libraryFileGapRow reports whether a manifest row is one of `GAPS.md` 7's cases: libraryFileGapRule over a file
// whose whole text is one of libraryFileGapSources.
func libraryFileGapRow(test *testing.T, row string) bool {
	test.Helper()
	fields := strings.Split(row, "\t")
	if len(fields) < 2 || fields[1] != libraryFileGapRule {
		return false
	}
	source, readError := os.ReadFile(fields[0])
	if readError != nil {
		test.Fatal(readError)
	}
	for _, gapSource := range libraryFileGapSources {
		if string(source) == gapSource {
			return true
		}
	}
	return false
}

// TestRequireTypeSuffixWaitsForLibraryFiles holds `GAPS.md` 7 in place. Cohere's consistency-require-type-suffix
// leaves alone a global interface restating one of TypeScript's own lib interfaces, a decision it reads from the
// compiler's embedded lib files with no checker, so the untyped Go oracle makes it too. Stage 1 reads no lib file, so
// the port reports those cases, and TestRulesAgree passes over them. That is a skip, so this test ends in one named
// for the gap, which the census counts. Before it does, it fails if the capture holds the gap's cases other than once
// each, if Go reports any of them, if the port leaves any alone (the gap has closed), or if the entry goes missing.
func TestRequireTypeSuffixWaitsForLibraryFiles(test *testing.T) {
	test.Parallel()
	gaps, readError := os.ReadFile("GAPS.md")
	if readError != nil {
		test.Fatal(readError)
	}
	for _, required := range []string{
		libraryFileGapHeading,
		"`" + libraryFileGapRule + "`: a restated lib interface",
		"TestRequireTypeSuffixWaitsForLibraryFiles",
	} {
		if !bytes.Contains(gaps, []byte(required)) {
			test.Fatalf("GAPS.md is missing %q while TestRulesAgree passes over its cases", required)
		}
	}

	// Each gap source is one case of cohere's, so a case cohere renames or drops fails here rather than leaving a
	// source nothing matches, and the gap can't widen to a case it doesn't name.
	products := rulesAgreeSetup(test)
	var rows []string
	for _, row := range products.rows {
		if libraryFileGapRow(test, row) {
			rows = append(rows, row)
		}
	}
	if len(rows) != len(libraryFileGapSources) {
		test.Fatalf(
			"the capture holds %d of GAPS.md 7's %d cases: if cohere changed its restated-lib cases, "+
				"name the new ones in libraryFileGapSources",
			len(rows),
			len(libraryFileGapSources),
		)
	}
	path := manifest(test, rows)

	// Go leaves each case alone: every row ends in its fixed text, and none reports.
	want := execute(test, "", products.oracle, "--manifest", path)
	answered := 0
	for _, line := range strings.Split(string(want.output), "\n") {
		if strings.HasPrefix(line, "fixed\t") {
			answered++
		}
	}
	if answered != len(rows) || bytes.Contains(want.output, []byte("  "+libraryFileGapRule+"  ")) {
		test.Fatalf("Go answered %d of %d cases, or reports one:\n%s", answered, len(rows), want.output)
	}

	// The port reports each, on both of its sides. Once one leaves a case alone, the port reads lib files.
	for _, side := range []struct {
		name string
		run  execution
	}{
		{"emitted JavaScript", runJavaScript(test, products.module, path, false)},
		{"native", execute(test, "", products.binary, "--manifest", path)},
	} {
		reported := 0
		for _, line := range strings.Split(string(side.run.output), "\n") {
			if strings.HasPrefix(line, libraryFileGapFinding) {
				reported++
			}
		}
		if reported != len(rows) {
			test.Fatalf(
				"%s reports %d of %d restated lib interfaces: if the port reads TypeScript's lib files now, "+
					"close GAPS.md 7, remove libraryFileGapSources and this test, and TestRulesAgree compares "+
					"these cases again:\n%s",
				side.name,
				reported,
				len(rows),
				side.run.output,
			)
		}
	}
	test.Skip(
		"GAPS.md 7: cohere's consistency-require-type-suffix judges a restated lib interface by TypeScript's lib " +
			"files, which stage 1 cannot read until #cz46zfk, so TestRulesAgree passes over its two cases",
	)
}
