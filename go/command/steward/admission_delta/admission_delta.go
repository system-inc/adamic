// Package admission_delta is verify's AdmissionDelta step: for a change to what the compiler admits or stops, every
// corpus program compiled by the base's compiler and the candidate's, and each program newly admitted run on Node, the
// JavaScript backend and a native build, which must agree. Adamic reads what a lowering change newly admits and
// newly stops before she accepts it, so the step says both counts and names every program it counted.
package admission_delta

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/safe_directory"
)

// AdmissionDeltaName is the AdmissionDelta step's name, as the report, explain and --step say it.
const AdmissionDeltaName = "AdmissionDelta"

// AdmissionDeltaDescription says what verify's AdmissionDelta step checks.
const AdmissionDeltaDescription = "the admission delta between the base's compiler and the candidate's over every " +
	"corpus program (go/command/adamic_admission_delta, its corpus from go/tests/admission/manifest.py): its " +
	"verdict is pass, so every newly admitted program agrees with Node on both backends and no compiler crashes, " +
	"with what it admits and newly stops counted and named; runs only when " + steward.VariableBaseCommit + " is set " +
	"and the change touches a production Go file of the compiler or adds a refusal"

// AdmissionDeltaInputs are what AdmissionDelta reads, for a listing to key it on: the whole tree and the base's, since
// it builds both compilers with their pinned submodules and classifies every corpus program the manifest names.
var AdmissionDeltaInputs = gate.Inputs{
	Packages:  []string{},
	Paths:     []string{"."},
	ReadsBase: true,
	Note: "builds the base's compiler and the candidate's from ./go/command/adamic's closure with their pinned " +
		"submodules, and classifies every program go/tests/admission/manifest.py names at the candidate",
}

// The events the step records, which Adamic's steward declares (AdmissionDeltaEvents).
const (
	// summaryEvent is the delta's verdict and counts, with the bytes and sha256 of the JSON they were read from.
	summaryEvent = "AdmissionDelta"
	// programEvent is one program the delta newly admits or newly stops.
	programEvent = "AdmissionDeltaProgram"
)

// AdmissionDeltaEvents are the events AdmissionDelta records, for the project to declare: one summary event a run,
// and one program event for each program newly admitted or newly stopped, since a report's text field holds at most
// 400 characters and the delta's JSON holds every corpus program.
var AdmissionDeltaEvents = []report.DeclaredEvent{
	{Name: summaryEvent, Fields: []report.DeclaredField{
		{Name: "verdict", Type: report.FieldString},
		{Name: "admitted", Type: report.FieldNumber},
		{Name: "newlyStopped", Type: report.FieldNumber},
		{Name: "crashesFixed", Type: report.FieldNumber},
		{Name: "changedPrograms", Type: report.FieldNumber},
		{Name: "deltaBytes", Type: report.FieldNumber},
		{Name: "deltaSha256", Type: report.FieldString},
	}},
	{Name: programEvent, Fields: []report.DeclaredField{
		{Name: "path", Type: report.FieldString},
		{Name: "corpus", Type: report.FieldString},
		{Name: "class", Type: report.FieldString},
		{Name: "judgment", Type: report.FieldString},
	}},
}

// The delta's classes the step counts.
const (
	admittedClass     = "newly-accepted"
	newlyStoppedClass = "newly-refused"
	compilerTimeout   = "compiler-timeout"
)

// The tools the step runs, the base's copies, from the checkout's root.
const (
	manifestScript = "go/tests/admission/manifest.py"
	deltaPackage   = "./go/command/adamic_admission_delta"
)

// manifestName is the one file the step's scratch directory holds: the corpus manifest it hands the delta.
const manifestName = "manifest.json"

// voidExitCode is the delta's exit for a run that proved nothing about the change: a timeout, or no native
// toolchain.
const voidExitCode = 3

// lastLinesKept is how many of a tool's last lines a refusal or a red says.
const lastLinesKept = 12

// AdmissionDelta is verify's AdmissionDelta step. For a change AdmissionDeltaAsked says gives it work, it writes the
// corpus manifest at the candidate (`python3 go/tests/admission/manifest.py --sha <candidate> --repository <its
// repository>`) into a scratch directory, then runs `go run ./go/command/adamic_admission_delta --base <base> --head
// <candidate> --manifest <it> --manifest-generator go/tests/admission/manifest.py --manifest-generator-revision
// <base> --json`, each with the gate's variables, the manifest with its repository named safe to git too
// (writeManifest). The delta needs no such name: it reads git in the tree it runs in, never the change's
// repository, and its git runs with an environment of its own (toolchain.GitEnvironment). When the runner lays a
// history (STEWARD_GIT_REPOSITORY), the delta is handed `--objects <its objects directory>` and `--modules <its modules
// directory>` too, since the candidate is there and not in the checkout's repository, and so is each submodule at a pin
// the candidate moves (historyDirectory). Both run in a checkout of the candidate made for the step
// (inCandidateCheckout), so the judge is the change's own code, as every step's is under a steward built from the
// change it judges. The delta's stderr is the
// step's log.
//
// It reads the delta's JSON from its standard output: a line `AdmissionDelta: admitted N, newly stopped M, verdict V`,
// a summary event, and an event for each program newly admitted or newly stopped. A verdict of pass with exit 0
// passes. A verdict of fail is a red, a Finding on each program that disagrees with Node, each a compiler crashed or
// errored on, and each run-time stop listed for a program that changed, with the JSON written to the log. A void run
// (exit 3, or the JSON's own void) is NotNow, since another box or a later run can judge it; a run a signal stopped
// is NotNow too. A manifest or a delta that fails with no verdict, and any verdict that judges less than the whole
// corpus, is a refusal.
func AdmissionDelta(stepContext *steward.Context) error {
	change, changeError := gate.ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	changes, changesError := gate.ReadChangedPaths(change.Git(), change.Base, change.Candidate)
	if changesError != nil {
		return steward.Refuse(
			fmt.Sprintf("the paths %s changes from %s can't be read: %v", change.Candidate, change.Base, changesError),
		)
	}
	asked, askedError := AdmissionDeltaAsked(change, changes)
	if askedError != nil {
		return steward.Refuse(askedError.Error())
	}
	if !asked {
		return steward.Skip("no production Go file of the compiler and no added refusal in this change")
	}
	// The manifest and the delta are the change's code, and the delta reads git where it runs, which the library's copy
	// of the change doesn't hold, so both run in a checkout of the candidate made for the step (inCandidateCheckout).
	return inCandidateCheckout(stepContext, change, func() error { return runDelta(stepContext, change) })
}

// apiInstall is the install of adamic/language/api the box lays in the checkout, which the delta's oracle runs with.
const apiInstall = "adamic/language/api/node_modules"

// inCandidateCheckout runs work with every tool the step runs meanwhile running in a git checkout of the candidate made
// for it in the machine's temporary directory (gate.AddWorktree), whose objects are the change's repository's, so the
// base is there too: its submodules linked from the change's tree (gate.JudgedRoot), and adamic/language/api's install
// linked from the runner's checkout where it holds one. The checkout is removed as work ends, whatever it answered.
func inCandidateCheckout(stepContext *steward.Context, change gate.Change, work func() error) error {
	root, rootError := gate.JudgedRoot(stepContext)
	if rootError != nil {
		return rootError
	}
	gitlinks, gitlinksError := gate.GitlinksAt(change.Git(), change.Candidate)
	if gitlinksError != nil {
		return steward.Refuse(fmt.Sprintf("the submodules the candidate %s pins can't be read: %v", change.Candidate,
			gitlinksError))
	}
	links := gate.SubmoduleLinks(root, gitlinks)
	install := filepath.Join(stepContext.WorkingDirectory, filepath.FromSlash(apiInstall))
	if information, statError := os.Stat(install); statError == nil && information.IsDir() {
		links[apiInstall] = install
	}
	parent, parentError := os.MkdirTemp("", "steward-admission-delta-checkout-")
	if parentError != nil {
		return steward.Refuse(fmt.Sprintf("no scratch directory for a checkout of the candidate: %v", parentError))
	}
	worktree, addError := gate.AddWorktree(change, change.Candidate, filepath.Join(parent, "candidate"), links)
	defer func() {
		if removeError := errors.Join(worktree.Remove(), os.Remove(parent)); removeError != nil {
			// Ignored: a log that can't be written loses only what a person reads.
			fmt.Fprintf(stepContext.StandardOutput, "%s: the checkout of the candidate stays: %v\n",
				AdmissionDeltaName, removeError)
		}
	}()
	if addError != nil {
		return steward.Refuse(fmt.Sprintf("no checkout of %s to run the admission delta in: %v", change.Candidate,
			addError))
	}
	return stepContext.InTree("a checkout of the change", worktree.Directory, work)
}

// runDelta is AdmissionDelta's work, every tool it runs running in a checkout of the candidate: the manifest written
// into a scratch directory, then the delta, its verdict read back.
func runDelta(stepContext *steward.Context, change gate.Change) error {
	scratch, scratchError := os.MkdirTemp("", "steward-admission-delta-")
	if scratchError != nil {
		return steward.Refuse(fmt.Sprintf("no scratch directory for the corpus manifest: %v", scratchError))
	}
	defer removeScratch(stepContext, scratch)
	manifestPath := filepath.Join(scratch, manifestName)
	if manifestError := writeManifest(stepContext, change, manifestPath); manifestError != nil {
		return manifestError
	}
	arguments := []string{"run", deltaPackage, "--base", change.Base, "--head", change.Candidate, "--manifest",
		manifestPath, "--manifest-generator", manifestScript, "--manifest-generator-revision", change.Base, "--json"}
	if stepContext.GitRepository() != nil {
		common, commonError := historyDirectory(change)
		if commonError != nil {
			return commonError
		}
		arguments = append(arguments, "--objects", filepath.Join(common, "objects"), "--modules",
			filepath.Join(common, "modules"))
	}
	var standardOutput bytes.Buffer
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:           "go",
		Arguments:      arguments,
		Variables:      gate.Variables(""),
		StandardOutput: &standardOutput,
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return runError
		}
		return steward.NotNow(fmt.Sprintf("go run %s couldn't be run on this box, so nothing was judged: %v",
			deltaPackage, runError))
	}
	if ran.ExitCode == -1 {
		return steward.NotNow(fmt.Sprintf("a signal stopped the admission delta before it judged, as a box out of "+
			"memory does: %s; a box with more room can judge it", lastLines(ran.Lines())))
	}
	var delta deltaReport
	if decodeError := json.Unmarshal(standardOutput.Bytes(), &delta); decodeError != nil || delta.Verdict == "" {
		if ran.ExitCode == voidExitCode {
			return steward.NotNow(fmt.Sprintf("the admission delta was void with no verdict to read: %s",
				lastLines(ran.Lines())))
		}
		return steward.Refuse(fmt.Sprintf("the admission delta exited %d with no verdict to read, so it judged "+
			"nothing: %s", ran.ExitCode, lastLines(ran.Lines())))
	}
	if eventsError := recordEvents(stepContext, delta, standardOutput.Bytes()); eventsError != nil {
		return eventsError
	}
	switch {
	case delta.Verdict == "void" || delta.Void || ran.ExitCode == voidExitCode:
		return steward.NotNow(fmt.Sprintf("the admission delta was void, so it proved nothing about the change: %s; "+
			"a box with the time and the native toolchain it lacked can judge it", delta.VoidReason))
	case delta.Verdict == "fail":
		return fail(stepContext, change, delta, standardOutput.Bytes(), ran)
	case delta.Verdict == "pass" && ran.ExitCode == 0:
		return nil
	}
	return steward.Refuse(fmt.Sprintf("the admission delta answered the verdict %s with exit %d, which judges less "+
		"than every corpus program whole", delta.Verdict, ran.ExitCode))
}

// writeManifest writes the corpus manifest at the candidate to manifestPath, the change's manifest.py reading the
// candidate's programs from git in the change's repository. On Loom's integrate road that repository is the history
// the runner lays, root's, and the job runs as an account of its own, so manifest.py's git is told the repository is
// safe through its environment (safe_directory.Variables), or it refuses the history as of dubious ownership
// (J-872kc17). A manifest.py that fails is a refusal, since nothing could be judged.
func writeManifest(stepContext *steward.Context, change gate.Change, manifestPath string) error {
	variables := gate.Variables("")
	maps.Copy(variables, safe_directory.Variables(change.Repository))
	var manifest bytes.Buffer
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:           "python3",
		Arguments:      []string{manifestScript, "--sha", change.Candidate, "--repository", change.Repository},
		Variables:      variables,
		StandardOutput: &manifest,
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return runError
		}
		return steward.NotNow(fmt.Sprintf("python3 couldn't run %s on this box, so nothing was judged: %v",
			manifestScript, runError))
	}
	if ran.Failed() {
		return steward.Refuse(fmt.Sprintf("%s exited %d, so there is no corpus to judge: %s", manifestScript,
			ran.ExitCode, lastLines(ran.Lines())))
	}
	if writeError := os.WriteFile(manifestPath, manifest.Bytes(), 0o600); writeError != nil {
		return steward.Refuse(fmt.Sprintf("the corpus manifest couldn't be written: %v", writeError))
	}
	return nil
}

// historyDirectory is the git directory of the history the runner laid, whose objects and modules the delta is
// handed. On Loom's integrate road the candidate is in that history alone, never in the checkout's repository, where
// the delta reads git, so the delta reads the history's objects beside the checkout's, as git's alternates
// (--objects; J-90be8m0: `rev-parse <candidate>^{commit}`, unknown revision). The checkout's submodules are files laid
// at the base's pins with no repository of their own, and the runner lays each submodule's repository at the
// candidate's pin under the history's modules/, so a pin the change moves is read from there (--modules; J-bqszs07:
// cohere in no repository this box holds). Git reads an alternate whoever owns it, so the history needs no
// safe.directory there. A history whose git directory can't be read is a refusal, since nothing could be judged.
func historyDirectory(change gate.Change) (string, error) {
	common, commonError := change.CommonDirectory()
	if commonError != nil {
		return "", steward.Refuse(fmt.Sprintf("the objects of the history %s can't be found: %v", change.Repository,
			commonError))
	}
	return common, nil
}

// recordEvents says the delta's counts on the step's output and records them: the summary event, with the bytes and
// sha256 of the JSON they were read from, then an event for each program newly admitted or newly stopped, in path
// order.
func recordEvents(stepContext *steward.Context, delta deltaReport, encoded []byte) error {
	var counted []deltaProgram
	newlyStopped := 0
	for _, program := range delta.Programs {
		switch program.Class {
		case admittedClass:
			counted = append(counted, program)
		case newlyStoppedClass:
			counted = append(counted, program)
			newlyStopped++
		}
	}
	sort.SliceStable(counted, func(first int, second int) bool { return counted[first].Path < counted[second].Path })
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every count.
	fmt.Fprintf(stepContext.StandardOutput, "%s: admitted %d, newly stopped %d, verdict %s\n", AdmissionDeltaName,
		delta.Admitted, newlyStopped, delta.Verdict)
	digest := sha256.Sum256(encoded)
	summary := report.Event{Name: summaryEvent, Fields: []report.EventField{
		{Name: "verdict", Value: report.EventString(delta.Verdict)},
		{Name: "admitted", Value: report.EventNumber(delta.Admitted)},
		{Name: "newlyStopped", Value: report.EventNumber(newlyStopped)},
		{Name: "crashesFixed", Value: report.EventNumber(len(delta.CrashFixedPaths))},
		{Name: "changedPrograms", Value: report.EventNumber(delta.DiffCount)},
		{Name: "deltaBytes", Value: report.EventNumber(len(encoded))},
		{Name: "deltaSha256", Value: report.EventString(hex.EncodeToString(digest[:]))},
	}}
	if eventError := stepContext.Event(summary); eventError != nil {
		return eventError
	}
	for _, program := range counted {
		event := report.Event{Name: programEvent, Fields: []report.EventField{
			{Name: "path", Value: report.EventString(program.Path)},
			{Name: "corpus", Value: report.EventString(program.Corpus)},
			{Name: "class", Value: report.EventString(program.Class)},
			{Name: "judgment", Value: report.EventString(program.judgment())},
		}}
		if eventError := stepContext.Event(event); eventError != nil {
			return eventError
		}
	}
	return nil
}

// fail records a red for each program the delta charges the change with and fails the step, the delta's JSON written
// to the log so the red can be read whole. A fail that charges no program the step can name is one red on the run.
func fail(
	stepContext *steward.Context,
	change gate.Change,
	delta deltaReport,
	encoded []byte,
	ran steward.ToolResult,
) error {
	var reds []report.Finding
	for _, program := range delta.Programs {
		switch {
		case program.MemoryUnsafe:
			reds = append(reds, report.Finding{
				File: new(program.Path),
				Rule: "AdmissionMemoryError",
				Message: fmt.Sprintf("%s (%s, %s) has a memory error: a native run of it, or of its repair, wrote a "+
					"sanitizer's report or died on a signal; fix the lowering, or keep it stopped", program.Path,
					program.Corpus, program.Class),
			})
		case program.disagrees() && program.Hung != "":
			reds = append(reds, report.Finding{
				File: new(program.Path),
				Rule: "AdmissionNeverFinishes",
				Message: fmt.Sprintf("%s (%s, %s) doesn't finish where Node does: %s; fix the hang, or keep it stopped",
					program.Path, program.Corpus, program.Class, program.Hung),
			})
		case program.disagrees():
			reds = append(reds, report.Finding{
				File: new(program.Path),
				Rule: "AdmissionDisagreesWithNode",
				Message: fmt.Sprintf("%s (%s, %s) disagrees with Node: its output or exit on the JavaScript backend "+
					"or a native build isn't Node's; fix the lowering, or keep it stopped", program.Path,
					program.Corpus, program.Class),
			})
		case strings.HasPrefix(program.Class, "compiler-") && program.Class != compilerTimeout:
			reds = append(reds, report.Finding{
				File: new(program.Path),
				Rule: "AdmissionCompilerFailure",
				Message: fmt.Sprintf("%s (%s): %s, a crash or an error no refusal explains, at the base or the "+
					"candidate; the compiler must accept or refuse it", program.Path, program.Corpus, program.Class),
			})
		}
	}
	for _, stale := range delta.StaleRuntimeStops {
		reds = append(reds, report.Finding{
			File: new(stale),
			Rule: "AdmissionStaleRuntimeStop",
			Message: stale + " is a listed run-time stop whose program changed or now agrees; update its row in " +
				"go/tests/admission/runtime-notyet-stops.json",
		})
	}
	lines := make([]string, 0, len(reds))
	for _, finding := range reds {
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
		lines = append(lines, *finding.File+": "+finding.Message)
	}
	if len(lines) == 0 {
		lines = ran.Lines()[max(0, len(ran.Lines())-lastLinesKept):]
	}
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every red.
	fmt.Fprintf(stepContext.StandardOutput, "%s: the delta's JSON, %d bytes:\n%s\n", AdmissionDeltaName, len(encoded),
		bytes.TrimSpace(encoded))
	return stepContext.Fail(report.Failure{
		Message: fmt.Sprintf("the admission delta against %s failed, exit %d: %d programs it charges the change "+
			"with; fix each before this lands", change.Base, ran.ExitCode, len(reds)),
		Lines: lines,
		Rerun: new(fmt.Sprintf("%s=%s go tool steward verify --step %s", steward.VariableBaseCommit, change.Base,
			AdmissionDeltaName)),
	})
}

// removeScratch removes the step's scratch directory and the manifest it holds, each by its name. One it can't remove
// is said on the step's output, since a file left in the temporary directory changes no verdict.
func removeScratch(stepContext *steward.Context, scratch string) {
	manifest := filepath.Join(scratch, manifestName)
	if removeError := os.Remove(manifest); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch file %s stays: %v\n", AdmissionDeltaName, manifest,
			removeError)
	}
	if removeError := os.Remove(scratch); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch directory %s stays: %v\n", AdmissionDeltaName,
			scratch, removeError)
	}
}

// lastLines is the last of a tool's lines in one line, "nothing said" when there are none.
func lastLines(lines []string) string {
	if len(lines) == 0 {
		return "nothing said"
	}
	return strings.Join(lines[max(0, len(lines)-lastLinesKept):], "; ")
}
