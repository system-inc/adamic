package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// adamic types refuses what adamic build refuses at lowering, in the build's own words and with its exit code, so the
// cheap check never passes a program the build won't take (Adamic's ruling on #yjetvn9, #2ks2fwr). Genesis's case is
// an abstract class field; a declare field stays refused under Adamic.md#modules.declare-without-define. build is asked
// too, and refuses at lowering before any C or clang, so the two stderrs are compared whole. Mutant: types calls
// lowerChecked never (its lowered argument always false), and both rows exit 0.
func TestTypesRefusesWhatBuildRefusesAtLowering(test *testing.T) {
	test.Parallel()
	for _, source := range []string{"testdata/types/abstract_field.a", "testdata/types/declare_field.a"} {
		test.Run(filepath.Base(source), func(test *testing.T) {
			test.Parallel()
			buildCode, _, buildDiagnostic := runGuardCommand(
				test,
				[]string{"build", source, "-o", filepath.Join(test.TempDir(), "out")},
			)
			if buildCode != 1 ||
				!strings.Contains(buildDiagnostic, "can't lower a declare or abstract class field yet") {
				test.Fatalf(
					"build: got exit %d and stderr %q; want exit 1 refusing the field at lowering",
					buildCode,
					buildDiagnostic,
				)
			}
			code, output, diagnostic := runGuardCommand(test, []string{"types", source})
			if code != buildCode || output != "" || diagnostic != buildDiagnostic {
				test.Fatalf(
					"types: got exit %d, stdout %q, stderr %q; want build's exit %d, no stdout and build's stderr %q",
					code,
					output,
					diagnostic,
					buildCode,
					buildDiagnostic,
				)
			}
		})
	}
}

// --type-check-only is a type check only, not a build check: the same abstract field passes it and its declarations
// print, which is how tsc's own tree, which doesn't lower whole, is still checked. Mutant: the flag's case dropped from
// run's switch, and types reads --type-check-only as a file and exits 1.
func TestTypesTypeCheckOnlyDoesNotLower(test *testing.T) {
	test.Parallel()
	code, output, diagnostic := runGuardCommand(
		test,
		[]string{"types", "--type-check-only", "testdata/types/abstract_field.a"},
	)
	if code != 0 ||
		diagnostic != "" ||
		!strings.Contains(output, "testdata/types/abstract_field.a:1:16: class Shape: Shape\n") {
		test.Fatalf("got exit %d, stdout %q, stderr %q; want exit 0 and Shape's declaration", code, output, diagnostic)
	}
}

// A program that lowers prints its declarations under types as before, since lowering passing is the whole condition.
func TestTypesPrintsDeclarationsOfAProgramThatLowers(test *testing.T) {
	test.Parallel()
	code, output, diagnostic := runGuardCommand(test, []string{"types", "testdata/build_target.a"})
	if code != 0 || diagnostic != "" || output != "testdata/build_target.a:1:7: variable message: string\n" {
		test.Fatalf(
			"got exit %d, stdout %q, stderr %q; want exit 0 and message's declaration",
			code,
			output,
			diagnostic,
		)
	}
}

// Stage 0 lowers a program from one entry file, so types lowers each file it's given as its own build would. Two that
// lower print both files' declarations; one that doesn't is refused in its build's words, beside a file that lowers,
// and nothing prints. Mutant: types lowers only the first file it is given, and the second row exits 0.
func TestTypesLowersEveryFileAsItsOwnEntry(test *testing.T) {
	test.Parallel()
	code, output, diagnostic := runGuardCommand(
		test,
		[]string{"types", "testdata/build_target.a", "testdata/types/second.a"},
	)
	if code != 0 ||
		diagnostic != "" ||
		!strings.Contains(output, "testdata/build_target.a:1:7: variable message: string\n") ||
		!strings.Contains(output, "testdata/types/second.a:1:7: variable count: number\n") {
		test.Fatalf(
			"two that lower: got exit %d, stdout %q, stderr %q; want exit 0 and both declarations",
			code,
			output,
			diagnostic,
		)
	}
	_, _, buildDiagnostic := runGuardCommand(
		test,
		[]string{"build", "testdata/types/abstract_field.a", "-o", filepath.Join(test.TempDir(), "out")},
	)
	code, output, diagnostic = runGuardCommand(
		test,
		[]string{"types", "testdata/build_target.a", "testdata/types/abstract_field.a"},
	)
	if code != 1 || output != "" || diagnostic != buildDiagnostic {
		test.Fatalf(
			"one refused: got exit %d, stdout %q, stderr %q; want exit 1, no stdout and the build's stderr %q",
			code,
			output,
			diagnostic,
			buildDiagnostic,
		)
	}
}
