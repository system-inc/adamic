package adaptation

import (
	"path"
	"strings"

	"github.com/system-inc/steward-go/source/report"
)

// mutantsSuffix ends the name of a file that declares mutants in machine form, which verify's Mutants step runs.
const mutantsSuffix = ".mutants.md"

// outputTestName is the test beside an adapter that runs its edited output, red on a reviewer's mutation of it.
const outputTestName = "test.cjs"

// typeOnlyWords open the ledger of an adapter that changes tsc's types alone, so its JavaScript is stock's, and
// javaScriptChangingWords one whose edit changes tsc's JavaScript.
const (
	typeOnlyWords           = "type-only"
	javaScriptChangingWords = "javascript-changing"
)

// TypeOnly says the adapter's `LEDGER.md` says it is type-only: its first line that holds anything names it so, in any
// case, and no entry of it calls the adapter JavaScript-changing. A ledger is a log, its entries added as the adapter
// grows, so a later entry that changes tsc's JavaScript changes the adapter's class whatever the first one said. Any
// other ledger, one that says JavaScript-changing anywhere, one that says nothing of its class, or none, is read as
// changing tsc's JavaScript, since only a type-only adapter can go without an output test.
func TypeOnly(ledger []byte) bool {
	lowered := strings.ToLower(string(ledger))
	if strings.Contains(lowered, javaScriptChangingWords) {
		return false
	}
	for line := range strings.Lines(lowered) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		return strings.Contains(line, typeOnlyWords)
	}
	return false
}

// checkEvidence is the evidence rule over each adapter the change adds or edits, read from the files the candidate
// holds in its directory: a `*.mutants.md` there, whose rows in machine form plant the adapter's mutants and are run
// by verify's Mutants step, and, for an adapter whose ledger doesn't say it is type-only, a test.cjs there that runs
// its edited output. ledgers are each adapter's `LEDGER.md` at the candidate, absent for one it doesn't hold. Each
// missing piece is a red on the adapter's directory.
func checkEvidence(adapters []string, held map[string][]treeFile, ledgers map[string][]byte) []report.Finding {
	var reds []report.Finding
	for _, adapter := range adapters {
		hasMutants, hasOutputTest := false, false
		for _, file := range held[adapter] {
			if !file.directlyIn(adapter) {
				continue
			}
			name := path.Base(file.path)
			hasMutants = hasMutants || strings.HasSuffix(name, mutantsSuffix)
			hasOutputTest = hasOutputTest || name == outputTestName
		}
		if !hasMutants {
			reds = append(reds, report.Finding{
				File: new(adapter),
				Rule: "AdapterWithoutMutants",
				Message: adapter + " holds no *" + mutantsSuffix + ": declare the adapter's plants there as rows " +
					"in machine form (Patch a .patch under the adapter, Red the test it turns red, Run the command " +
					"that runs it), which verify's Mutants step runs",
			})
		}
		if !hasOutputTest && !TypeOnly(ledgers[adapter]) {
			reds = append(reds, report.Finding{
				File: new(adapter),
				Rule: "AdapterWithoutOutputTest",
				Message: adapter + " changes tsc's JavaScript, as its " + ledgerName + " reads, and holds no " +
					outputTestName + ": add one that runs its edited output against its -after ref, with a mutant " +
					"of the output in its *" + mutantsSuffix + " that turns it red, or say in the ledger that it is " +
					"type-only",
			})
		}
	}
	return reds
}
