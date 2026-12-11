package oracle

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// smokeList is the gate's smoke set, one fixture per feature family and each fixture a whole gate once caught:
// "fixture" for TestNativeAgreesWithNode, "Lane fixture" for another lane.
// Reads: go/command/steward/policy/smoke.txt
const smokeList = "go/command/steward/policy/smoke.txt"

// Every smoke entry is a fixture its lane runs, so oracle's own units run the whole smoke set whenever their key moves:
// a TestNativeAgreesWithNode entry is one of the family's keys, and the member that owns it is named; a
// TestInputAgreesWithNode entry is one of its input fixtures. This is the coverage that retired the gate's smoke phase,
// which compiled oracle's test binary in every unit to run these 46 (148.3 s for 179 passes, Planner's measurement on
// #zw6hb47), now held where the fixtures live: a fixture dropped from its lane, or an entry naming a lane oracle
// doesn't run, is red. Mutants that each fail it: a native fixture dropped from fixtures; an input fixture dropped; the
// input fixtures unread; an unknown lane taken; a fixture its family doesn't hold taken.
func TestEverySmokeEntryRunsInAnOracleUnit(test *testing.T) {
	test.Parallel()
	content, readError := os.ReadFile(filepath.Join(repository, smokeList))
	if readError != nil {
		test.Fatal(readError)
	}
	runs := smokeRunner(test)
	entries := 0
	for _, line := range strings.Split(string(content), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		entries++
		lane, fixture := "TestNativeAgreesWithNode", fields[0]
		if len(fields) == 2 {
			lane, fixture = fields[0], fields[1]
		}
		if unit, runsError := runs(lane, fixture); runsError != nil {
			test.Error(runsError)
		} else {
			test.Logf("%s runs in %s", fixture, unit)
		}
	}
	if entries == 0 {
		test.Fatalf("%s holds no entry", smokeList)
	}
	// What no entry names today is still refused: a lane oracle doesn't run, and a fixture its family doesn't hold.
	for _, planted := range [][2]string{
		{"TestWASIInputAgreesWithNode", "go/tests/oracle/testdata/walk.a"},
		{"TestNativeAgreesWithNode", "go/tests/oracle/testdata/no-such-fixture.a"},
		{"TestInputAgreesWithNode", "go/tests/oracle/testdata/bitwise.a"},
	} {
		if unit, runsError := runs(planted[0], planted[1]); runsError == nil {
			test.Errorf("%s %s runs in %s, want it refused", planted[0], planted[1], unit)
		}
	}
}

// smokeRunner says which of oracle's tests runs a smoke entry, the lane's family member that owns the fixture, or why
// none does.
func smokeRunner(test *testing.T) func(lane, fixture string) (string, error) {
	test.Helper()
	native, paths := familyNamed(test, "TestNativeAgreesWithNode"), fixturePaths()
	owner := map[string]string{}
	for _, testCase := range familyTests(native, paths) {
		for _, index := range testCase.cases {
			owner[paths[index]] = testCase.name
		}
	}
	inputs := []string{}
	for _, fixture := range inputFixtures {
		inputs = append(inputs, fixture.path)
	}
	return func(lane, fixture string) (string, error) {
		switch lane {
		case "TestNativeAgreesWithNode":
			if member, found := owner[fixture]; found {
				return member, nil
			}
			return "", fmt.Errorf(
				"%s isn't a key of TestNativeAgreesWithNode's family, so no oracle unit runs it",
				fixture,
			)
		case "TestInputAgreesWithNode":
			if slices.Contains(inputs, fixture) {
				return lane, nil
			}
			return "", fmt.Errorf(
				"%s isn't one of TestInputAgreesWithNode's fixtures, so no oracle unit runs it",
				fixture,
			)
		}
		return "", fmt.Errorf("%s names the lane %s, which oracle doesn't run", fixture, lane)
	}
}
