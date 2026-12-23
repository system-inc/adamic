// Package adaptation is verify's Adaptation step: what a change to one of stage 3's adapters
// (adamic/language/adapt/<name>, each an edit adamic/language/apply.py makes to tsc) owes beside the lane's own run of
// the adapted tree: its ledger entry in the same change, its plants declared as mutants beside it and, for an adapter
// that changes tsc's JavaScript, its output test, and its pins made on the nodes it edits, never on a whole file, each
// read from git; and, for an adapter whose ledger says type-only, tsc's emitted JavaScript meaning what stock's does,
// read from the adapted tree.
package adaptation

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// AdaptationName is the Adaptation step's name, as the report, explain and --step say it.
const AdaptationName = "Adaptation"

// AdaptationDescription says what verify's Adaptation step checks.
const AdaptationDescription = "each adamic/language/adapt adapter the change adds or edits changes its LEDGER.md in " +
	"the same change, holds a *.mutants.md of its plants (which the Mutants step runs) and, unless its ledger says " +
	"it is type-only, a test.cjs of its output, and pins its input by the nodes it edits, never by a digest of a " +
	"whole file; a type-only one leaves tsc's emitted JavaScript meaning what stock's does (the change's " +
	"go/command/adamic_stock_js over the adapted tree); runs only when " + steward.VariableBaseCommit +
	" is set and the change touches an adapter's directory"

// AdaptationInputs are what Adaptation reads, for a listing to key it on: stage 3's tree at the candidate, whose
// adapters it reads from git and applies whole for a type-only one, whose go/command/adamic_stock_js
// judges the adapted tree.
var AdaptationInputs = gate.Inputs{
	Packages: []string{},
	Paths:    []string{"adamic/language/*", "go/setup/*"},
	Note: "reads, from git, the files of each adapter directory the change touches, and for a type-only adapter " +
		"lays adamic/language/api's install by go/setup/sandboxed-job.sh where the checkout holds none, applies " +
		"every adapter of adamic/language/adapt to the pinned TypeScript and runs the change's stock JavaScript " +
		"tool over it",
}

// Adaptation is verify's Adaptation step. The adapters it judges are the directories under adamic/language/adapt the
// change adds a file to, edits a file in, or takes a file from, but for one it removes whole (ChangedAdapters). For
// each it reads the candidate's files there from git and holds three rules: the ledger rule (checkLedgers), the
// evidence rule (checkEvidence) and, over the adapter code the change adds or edits, the structural rule
// (checkStructure), and for those whose ledger says type-only, the stock JavaScript rule (checkStockJs). Each break is
// a red. A change that touches no adapter ends Skipped. A change or a tree that can't be read is a refusal, and an
// adapted tree this box can't make is NotNow.
func Adaptation(stepContext *steward.Context) error {
	change, changeError := gate.ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	git := change.Git()
	changes, changesError := gate.ReadChangedPaths(git, change.Base, change.Candidate)
	if changesError != nil {
		return steward.Refuse(
			fmt.Sprintf("the paths %s changes from %s can't be read: %v", change.Candidate, change.Base, changesError),
		)
	}
	adapters, ledgerChanged := ChangedAdapters(changes)
	if len(adapters) == 0 {
		return steward.Skip("no adapter under " + AdaptersDirectory + " in this change")
	}
	held, listError := filesUnder(git, change.Candidate, adapters)
	if listError != nil {
		return steward.Refuse(fmt.Sprintf("the adapters' files at %s can't be read: %v", change.Candidate, listError))
	}
	// The blobs read: each adapter's ledger, and each adapter code file the change adds or edits.
	changedPaths := map[string]bool{}
	for _, changed := range changes {
		changedPaths[changed.CandidatePath] = true
	}
	ledgerObjects := map[string]string{}
	var codePaths []string
	codeObjects := map[string]string{}
	var objects []string
	for _, adapter := range adapters {
		for _, file := range held[adapter] {
			if file.mode != "100644" && file.mode != "100755" {
				continue
			}
			switch {
			case file.path == adapter+"/"+ledgerName:
				ledgerObjects[adapter] = file.object
				objects = append(objects, file.object)
			case changedPaths[file.path] && isAdapterCode(file, adapter):
				codePaths = append(codePaths, file.path)
				codeObjects[file.path] = file.object
				objects = append(objects, file.object)
			}
		}
	}
	contents, readError := gate.ReadBlobs(git, objects)
	if readError != nil {
		return steward.Refuse(fmt.Sprintf("the adapters' files at %s can't be read: %v", change.Candidate, readError))
	}
	ledgers := map[string][]byte{}
	for adapter, object := range ledgerObjects {
		ledgers[adapter] = contents[object]
	}
	codes := map[string]string{}
	for codePath, object := range codeObjects {
		codes[codePath] = string(contents[object])
	}
	slices.Sort(codePaths)
	var reds []report.Finding
	reds = append(reds, checkLedgers(adapters, ledgerChanged)...)
	reds = append(reds, checkEvidence(adapters, held, ledgers)...)
	reds = append(reds, checkStructure(codes, codePaths)...)
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every red.
	fmt.Fprintf(stepContext.StandardOutput, "%s: %d adapters (%s), %d changed code files, %d reds\n", AdaptationName,
		len(adapters), strings.Join(names(adapters), ", "), len(codePaths), len(reds))
	// The reds read from git stay in the report even when the stock JavaScript rule can't judge on this box.
	lines := make([]string, 0, len(reds))
	record := func(found []report.Finding) error {
		for _, finding := range found {
			if findingError := stepContext.Finding(finding); findingError != nil {
				return findingError
			}
			lines = append(lines, *finding.File+": "+finding.Message)
		}
		return nil
	}
	if recordError := record(reds); recordError != nil {
		return recordError
	}
	if typeOnly := typeOnlyAdapters(adapters, ledgers); len(typeOnly) > 0 {
		stockReds, unjudged, stockError := checkStockJs(stepContext, change, typeOnly)
		if stockError != nil {
			return stockError
		}
		// A box that can't judge the JavaScript ends the step NotNow, unless git's reds already end it red.
		if unjudged != "" && len(reds) == 0 {
			return steward.NotNow(unjudged)
		}
		if unjudged != "" {
			// Ignored: a log that can't be written loses only what a person reads.
			fmt.Fprintf(stepContext.StandardOutput, "%s: not judged here: %s\n", AdaptationName, unjudged)
		}
		if recordError := record(stockReds); recordError != nil {
			return recordError
		}
		reds = append(reds, stockReds...)
	}
	if len(reds) == 0 {
		return nil
	}
	return stepContext.Fail(report.Failure{
		Message: fmt.Sprintf("%d reds in the adapters this change touches: each owes what its finding names, in "+
			"this change", len(reds)),
		Lines: lines,
		Rerun: new(fmt.Sprintf("%s=%s go tool steward verify --step %s", steward.VariableBaseCommit, change.Base,
			AdaptationName)),
	})
}

// AdaptationAsked says the change gives the Adaptation step work: it adds, edits or takes a file from an adapter's
// directory it doesn't remove whole. The step ends Skipped when it doesn't, and the units listing leaves it out.
func AdaptationAsked(_ gate.Change, changes []gate.ChangedPath) (bool, error) {
	adapters, _ := ChangedAdapters(changes)
	return len(adapters) > 0, nil
}

// names are the adapters' names, each its directory's last part.
func names(adapters []string) []string {
	named := make([]string, 0, len(adapters))
	for _, adapter := range adapters {
		named = append(named, path.Base(adapter))
	}
	return named
}
