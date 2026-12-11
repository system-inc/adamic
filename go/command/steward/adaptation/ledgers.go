package adaptation

import (
	"maps"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// AdaptersDirectory holds one directory for each adapter adamic/language/apply.py runs, in name order.
const AdaptersDirectory = "adamic/language/adapt/"

// ledgerName is the file each adapter's directory holds that says, for adamic/language/upstream's ledger, what the
// adapter changes in tsc and why.
const ledgerName = "LEDGER.md"

// AdapterOf is the adapter directory a slash-separated path is in, `adamic/language/adapt/<name>`, and false for a path
// outside every adapter's directory, a file directly in adamic/language/adapt among them.
func AdapterOf(slashPath string) (string, bool) {
	rest, isUnder := strings.CutPrefix(slashPath, AdaptersDirectory)
	if !isUnder {
		return "", false
	}
	name, _, inDirectory := strings.Cut(rest, "/")
	if !inDirectory || name == "" {
		return "", false
	}
	return AdaptersDirectory + name, true
}

// ChangedAdapters are the adapter directories the change adds a file to, edits a file in, or takes a file from, in
// name order, each with whether it edits the directory's `LEDGER.md`. A directory whose `LEDGER.md` the change takes
// away is the adapter removed whole, and isn't one.
func ChangedAdapters(changes []gate.ChangedPath) (adapters []string, ledgerChanged map[string]bool) {
	touched := map[string]bool{}
	ledgerChanged = map[string]bool{}
	ledgerRemoved := map[string]bool{}
	for _, changed := range changes {
		if adapter, isAdapter := AdapterOf(changed.CandidatePath); isAdapter {
			touched[adapter] = true
			if changed.CandidatePath == adapter+"/"+ledgerName {
				ledgerChanged[adapter] = true
			}
		}
		// A path taken away, deleted or moved elsewhere, changes the adapter it left; a copy's source stays.
		if !changed.Deleted() {
			continue
		}
		if adapter, isAdapter := AdapterOf(changed.BasePath); isAdapter {
			touched[adapter] = true
			if changed.BasePath == adapter+"/"+ledgerName && changed.Status == gate.StatusDeleted {
				ledgerRemoved[adapter] = true
			}
		}
	}
	for adapter := range ledgerRemoved {
		delete(touched, adapter)
	}
	return slices.Sorted(maps.Keys(touched)), ledgerChanged
}

// checkLedgers is the ledger rule: each adapter the change adds or edits (ChangedAdapters) has its `LEDGER.md` added
// or edited in the same change, since the ledger is where a reader learns what the adapter now changes in tsc. Each
// adapter that breaks the rule is a red on its ledger's path.
func checkLedgers(adapters []string, ledgerChanged map[string]bool) []report.Finding {
	var reds []report.Finding
	for _, adapter := range adapters {
		if ledgerChanged[adapter] {
			continue
		}
		reds = append(reds, report.Finding{
			File: new(adapter + "/" + ledgerName),
			Rule: "AdapterLedgerUnchanged",
			Message: "the change edits " + adapter + " and not its " + ledgerName + "; say in its ledger entry what " +
				"the adapter now changes in tsc and why, in this change",
		})
	}
	return reds
}
