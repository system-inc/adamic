package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A class constructing itself in its own static initializer lowers when the construction, its
// parameter defaults, instance field initializers, constructor body and everything they reach,
// reads no static of that class initialized later in source order (#1451npc, Adamic's ruling, the
// future-read entry of documentation/rulings.md). Each agrees with Node natively, sanitized and on JavaScript,
// tsc's real Version.zero (tsc_version_zero.ts) among them: 0.0.0-0, 1.2.3-beta.1+build.5, 2.0.0,
// then the Debug Failure its constructor throws for a negative major. The stops are pinned in
// go/compiler/lower's TestStaticSelfConstructionStops, TestStaticWalkReachAdmissions and
// TestPrepareStackTraceStaysStopped. Mutants: go/compiler/lower/static-self-construction.mutants.md.
func TestStaticSelfConstructionAgreesWithNode(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/static_self_construction"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".a") && !strings.HasSuffix(entry.Name(), ".ts") {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			loomViewsDAgrees(test, directory+"/"+entry.Name())
		})
	}
	if programs != 2 {
		test.Fatalf(
			"%d programs in %s, want 2:a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}
