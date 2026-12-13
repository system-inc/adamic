package plan

import (
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// harnessFolders are the trees whose files are test harness: the stage 3 TypeScript fixtures and the
// TypeScript meter. They are the Queue door's stage3/fixtures and stage3/meter, as the layout move placed them.
var harnessFolders = []string{"go/tests/typescript/fixtures/", "go/progress/meter/"}

// harnessTests are the files under harnessFolders that are no harness: a Go test, and a test's own data.
var harnessTests = regexp.MustCompile(`(_test\.go$|/testdata/)`)

// meterRuns is a record the meter writes in its own run's tree, at any depth, with its extension.
var meterRuns = regexp.MustCompile(`^go/progress/meter/runs/[^/]+/(?:[^/]+/)*[^/]+\.([A-Za-z0-9]+)$`)

// meterValidation is a run's validation/ tree, where the meter keeps scripts, tests and their inputs side by side.
var meterValidation = regexp.MustCompile(`^go/progress/meter/runs/[^/]+/(?:[^/]+/)*validation/`)

// meterRecordExtensions are the extensions of the records the meter writes in a run's own tree. One more the meter
// starts writing is added here, so a new kind is harness until it is named.
var meterRecordExtensions = []string{"log", "json", "jsonl", "md", "txt", "csv", "gz", "sha256"}

// mutantEvidence is a path named for a mutant, the evidence a harness change carries.
var mutantEvidence = regexp.MustCompile(`(?i)mutant`)

// harnessMessage is what the harness check's Failure says.
const harnessMessage = "the change changes test harness with no mutant evidence among its paths: add a file whose " +
	"name says mutant, naming the test that goes red with the change undone"

// checkHarness holds a change to test harness to its mutant evidence, the Queue door's HarnessWithoutMutant: a
// harness change can hide a check that can't fail, so it comes with a path named for a mutant. Every path the change
// touches counts, a rename's old path and new path both. A path under harnessFolders is harness unless it is a Go
// test, a test's data, or one of the meter's own records (isMeterRecord). Evidence is a path whose name says mutant,
// read by its name and never its content, and a path never vouches for itself: the change passes when an evidence
// path vouches for a harness path other than itself, so a harness file named for mutants alone is still red. Each
// harness path of a change with no such evidence is a red.
func checkHarness(judged judged) (outcome, error) {
	found := outcome{message: harnessMessage}
	var harness []string
	var evidence []string
	for _, each := range changedPaths(judged.changes) {
		if isHarness(each) {
			harness = append(harness, each)
		}
		if mutantEvidence.MatchString(each) {
			evidence = append(evidence, each)
		}
	}
	vouched := slices.ContainsFunc(evidence, func(proof string) bool {
		return slices.ContainsFunc(harness, func(each string) bool { return each != proof })
	})
	if vouched {
		return found, nil
	}
	for _, each := range harness {
		found.reds = append(found.reds, report.Finding{
			File:    new(each),
			Rule:    "HarnessWithoutMutant",
			Message: "changes test harness, and no other path of the change is mutant evidence",
		})
	}
	return found, nil
}

// isHarness says a path is test harness: under harnessFolders, and no test, no test's data and no meter record.
func isHarness(each string) bool {
	return slices.ContainsFunc(harnessFolders, func(folder string) bool { return strings.HasPrefix(each, folder) }) &&
		!harnessTests.MatchString(each) &&
		!isMeterRecord(each)
}

// isMeterRecord says a path is one of the meter's records, which no check reads, so changing it needs no mutant: the
// meter's .gitignore, which can't hide a failing check, and a record a run writes in its own tree with an extension
// the meter writes there (meterRecordExtensions), never under the run's validation/. owners.json is no record, since
// report.py reads it and its tests run that; every other path under the meter stays harness.
func isMeterRecord(each string) bool {
	if each == "go/progress/meter/.gitignore" {
		return true
	}
	record := meterRuns.FindStringSubmatch(each)
	return record != nil && !meterValidation.MatchString(each) && slices.Contains(meterRecordExtensions, record[1])
}

// changedPaths is every path the change touches, a rename's old path and its new path both, sorted, each once.
func changedPaths(changes []gate.ChangedPath) []string {
	var paths []string
	for _, changed := range changes {
		for _, each := range []string{changed.BasePath, changed.CandidatePath} {
			if each != "" {
				paths = append(paths, each)
			}
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}
