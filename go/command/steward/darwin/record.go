package darwin

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/executors"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// darwinExecutor is the executor executors.txt gives the darwin leg's paths: what a pool Mac's leg tests.
const darwinExecutor = "darwin"

// DarwinName is the Darwin step's name, as the report, explain and --step say it.
const DarwinName = "Darwin"

// recordsFlagName is RecordsFlag's name, spelled without its dashes.
const recordsFlagName = "darwin-records"

// DarwinDescription says what verify's Darwin step checks.
const DarwinDescription = "a change touching a path the base's " + reads_lines.ExecutorsPath + " gives to darwin " +
	"passes on a pool Mac's darwin leg recorded at the change's darwinPaths (the digest of every input of the leg's " +
	"go test " + legPattern + "), read from the records directory --" + recordsFlagName + " names and never from " +
	"the change's tree; a record there that says its tests failed fails the change, one run with other tools than " +
	"the base's " + ToolsPath + " is NotNow, and none is the record missing, NotNow on a Land, a Proof or a Fill " +
	"and refused on any other run; runs only when " +
	steward.VariableBase + " is set and the change touches a darwin path or the rules"

// DarwinInputs are what Darwin reads, for a listing to key it on: the darwin build's closure of the leg and its
// compilers, with the root's module files and every darwin path, digested; the base's executor rules and its
// ToolsPath; and the records directory, which lies outside the tree. A listing under the linux build never sees the
// darwin build's closure, so the step is keyed on the whole tree, and the records Loom lays must be in its key beside
// it, or a change parked for its record would replay its miss once the record lands.
var DarwinInputs = gate.Inputs{
	Packages:  []string{},
	Paths:     []string{"."},
	ReadsBase: true,
	Note: "reads the darwin build's closure of " + legPattern + " and the compilers its tests build, the " +
		"module files and every darwin path at the candidate, digested; the base's " + reads_lines.ExecutorsPath +
		" and " + ToolsPath + "; and the darwin records in the directory --" + recordsFlagName + " names, which " +
		"lie outside the tree and belong in the key beside it; keyed on the whole tree, since a linux listing " +
		"never sees the darwin build",
}

// RecordsFlag is verify's flag naming the directory of darwin leg records the Darwin step matches the change by,
// `<tip>.json` each, as run.py read them from its tools checkout's darwin-legs: the runner lays them from the records
// Loom pins, never from the change's tree, so a change can't vouch for itself.
var RecordsFlag = steward.Flag{
	Name:       recordsFlagName,
	TakesValue: true,
	Help: "the directory of darwin leg records, <tip>.json each, that Darwin matches the change's darwinPaths " +
		"against; laid by the runner outside the checkout, never the change's own",
}

// legFindingRule is the rule the Darwin step's finding carries: the leg's record at the change's darwinPaths says its
// tests failed on the pool Mac.
const legFindingRule = "DarwinLeg"

// MissingRecordReason opens the reason of a Darwin step that ends for want of a record at the change's darwinPaths,
// then ": ", so a reader of the report tells the record missing from every other refusal: Loom's judge matches it as
// text and reads the run as void darwinRecordMissing, decided and uncharged, never retried as a plain refusal.
const MissingRecordReason = "darwinRecordMissing"

// Darwin is verify's Darwin step, run.py's darwin phase. Each path the change touches, at its base path and its
// candidate path, goes to the first executor rule of the base's executors.txt whose glob fits it, as run.py's cover
// sends it; when one goes to darwin, or the change touches executors.txt while the base's rules name darwin, the step
// computes the candidate's darwinPaths in the checkout (pathsDigest) and reads the records in the directory
// RecordsFlag names for one at that digest (readVerdict), each held to the tools the base's ToolsPath declares.
//
// A green record passes. Without one, a record at the digest that says its tests failed is the change's red, a Finding
// naming the record; one whose tools differ from the base's is NotNow, since a leg run on that Mac vouches for it and
// not the one declared; and anything else, no record at the digest or one out of shape, is the record missing
// (recordMissing), NotNow on the integrate road and refused on every other run. A change with no darwin path ends
// Skipped. No records directory, one inside the checkout, a base
// with no ToolsPath or one that doesn't parse, a base executors.txt that doesn't parse, and darwinPaths that can't be
// computed are refusals, since nothing was judged.
func Darwin(stepContext *steward.Context) error {
	change, changeError := gate.ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	policy, found, policyError := gate.ReadPolicy(change, reads_lines.ExecutorsPath, executors.Parse)
	if policyError != nil {
		return policyError
	}
	if !found {
		return steward.Skip("the base holds no " + reads_lines.ExecutorsPath + ", so no rule gives a path to darwin")
	}
	changes, changesError := gate.ReadChangedPaths(change.Git(), change.Base, change.Candidate)
	if changesError != nil {
		return steward.Refuse(
			fmt.Sprintf("the paths %s changes from %s can't be read: %v", change.Candidate, change.Base, changesError),
		)
	}
	named := askedPaths(policy, changes)
	if len(named) == 0 {
		return steward.Skip("no darwin path in this change")
	}
	directory, directoryError := recordsDirectory(stepContext)
	if directoryError != nil {
		return directoryError
	}
	declared, declaredFound, toolsError := gate.ReadPolicy(change, ToolsPath, parseTools)
	if toolsError != nil {
		return toolsError
	}
	if !declaredFound {
		return steward.Refuse(fmt.Sprintf("the base %s holds no %s, so no record can be held to the pool Mac's "+
			"tools and none can be judged; declare them at the base", change.Base, ToolsPath))
	}
	// The darwinPaths are the judged tree's (gate.JudgedRoot), read while it holds the candidate's commit alone: before
	// the step reads it, and again once go list, which reads its files, has said its directories.
	root, rootError := gate.JudgedRoot(stepContext)
	if rootError != nil {
		return rootError
	}
	if movedError := gate.TreeUnmoved(stepContext); movedError != nil {
		return movedError
	}
	list, movedOf := stepGoList(stepContext)
	digest, digestError := pathsDigest(root, change.Candidate, policy, list)
	if moved := movedOf(); moved != nil {
		return moved
	}
	if digestError != nil {
		if stepContext.Err() != nil {
			return digestError
		}
		return steward.Refuse(fmt.Sprintf("no darwin leg can match %s, since its darwinPaths can't be computed, for "+
			"%s: %v", change.Candidate, strings.Join(named, ", "), digestError))
	}
	verdict, verdictError := readVerdict(directory, digest, declared)
	if verdictError != nil {
		return steward.Refuse(fmt.Sprintf("the darwin records in %s can't be read: %v", directory, verdictError))
	}
	// Ignored: a log that can't be written loses only what a person reads, since the end of the step says the rest.
	fmt.Fprintf(stepContext.StandardOutput, "%s: darwinPaths %s at %s, for %s\n", DarwinName, digest,
		change.Candidate, strings.Join(named, ", "))
	needs := fmt.Sprintf("needs a darwin leg on a pool Mac (Shackler), recorded in %s at darwinPaths %s, for %s",
		directory, digest, strings.Join(named, ", "))
	switch {
	case verdict.green != "":
		// Ignored: as above.
		fmt.Fprintf(stepContext.StandardOutput, "%s: passes on %s\n", DarwinName, recordSummary(verdict))
		return nil
	case verdict.failed != "":
		rerun := fmt.Sprintf("%s=%s go run ./go/command/steward verify --step %s --%s %s", steward.VariableBase,
			change.Base, DarwinName, recordsFlagName, directory)
		message := "the pool Mac's darwin leg at this change's darwinPaths " + digest + " says its tests failed: " +
			verdict.failed + "; fix them where the leg's log names them, since go test " + legPattern +
			" fails on the Mac"
		finding := report.Finding{Rule: legFindingRule, Message: message}
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
		return stepContext.Fail(report.Failure{Message: message, Rerun: new(rerun)})
	case verdict.toolsDiffer != "":
		return steward.NotNow(needs + " with the tools the base declares: " + verdict.toolsDiffer)
	}
	why := verdict.why
	if why == "" {
		why = "no darwin leg recorded for darwinPaths " + digest
	}
	return recordMissing(stepContext.Inputs.Event, needs+": "+why)
}

// recordMissing is how the step ends when no record vouches for the change and none says it failed: the evidence is
// missing, never the change's red (#ycqnr4b, Adamic Loom's ruling), its reason opened by MissingRecordReason and naming
// the digest and the darwin paths it was looked for (the ruling on #1whs9ac: carried in the report as its own reason).
// On the integrate road, a Land, a Proof or a Fill, it is NotNow, exit 75: the road asks a NotNow again, so the merge
// waits for a pool Mac to record the leg rather than ending void with nothing to re-ask it (#cbdpcte). On every other
// run, Loom's line among them, it is a refusal, exit 2, void, which passes nothing: the line's judge matches the reason
// as text and reads the run as darwinRecordMissing, decided and uncharged, never retried as a plain refusal.
func recordMissing(event report.RunEvent, why string) error {
	reason := MissingRecordReason + ": " + why
	switch event {
	case report.RunEventLand, report.RunEventProof, report.RunEventFill:
		return steward.NotNow(reason)
	}
	return steward.Refuse(reason)
}

// DarwinAsked says the change gives the Darwin step work, read as the step reads it: the base's executor rules (none
// when the base holds no executors.txt) and askedPaths over the change's paths. The step ends Skipped when it doesn't,
// and the units listing leaves the step out. A base executors.txt that doesn't parse, or a history that can't be read,
// is the refusal gate.ReadPolicy answers, as it is for the step.
func DarwinAsked(change gate.Change, changes []gate.ChangedPath) (bool, error) {
	policy, found, policyError := gate.ReadPolicy(change, reads_lines.ExecutorsPath, executors.Parse)
	if policyError != nil {
		return false, policyError
	}
	return found && len(askedPaths(policy, changes)) > 0, nil
}

// askedPaths are the paths the change touches, at the base and at the candidate, whose first rule is darwin, sorted;
// and executors.txt itself when the change touches it and the base's rules name darwin, since a change to the rules
// runs every executor they name, as run.py's cover runs them, so the rules can't quietly lose a darwin path.
func askedPaths(policy executors.Policy, changes []gate.ChangedPath) []string {
	touched := map[string]bool{}
	for _, changed := range changes {
		for _, touchedPath := range []string{changed.BasePath, changed.CandidatePath} {
			if touchedPath == "" {
				continue
			}
			if policy.FirstExecutor(touchedPath) == darwinExecutor ||
				(touchedPath == reads_lines.ExecutorsPath && policy.Names(darwinExecutor)) {
				touched[touchedPath] = true
			}
		}
	}
	paths := make([]string, 0, len(touched))
	for touchedPath := range touched {
		paths = append(paths, touchedPath)
	}
	slices.Sort(paths)
	return paths
}

// recordsDirectory is the directory RecordsFlag names, relative to the root when it isn't absolute. None given, one
// that isn't a directory, and one inside the checkout are refusals: the records are the runner's to lay, and a record
// in the change's own tree would let the change vouch for itself.
func recordsDirectory(stepContext *steward.Context) (string, error) {
	directory, given := stepContext.Flag(recordsFlagName)
	if !given || directory == "" {
		return "", steward.Refuse("no --" + recordsFlagName + " names the darwin records, so no record can be " +
			"matched; the runner lays the records Loom pins and names their directory")
	}
	if !filepath.IsAbs(directory) {
		directory = filepath.Join(stepContext.WorkingDirectory, directory)
	}
	information, statError := os.Stat(directory)
	if statError != nil || !information.IsDir() {
		return "", steward.Refuse(fmt.Sprintf("--%s names %s, which is no directory of records: %v", recordsFlagName,
			directory, statError))
	}
	realRecords, recordsError := filepath.EvalSymlinks(directory)
	realRoot, rootError := filepath.EvalSymlinks(stepContext.WorkingDirectory)
	if recordsError != nil || rootError != nil {
		return "", steward.Refuse(fmt.Sprintf("--%s's %s or the checkout can't be resolved: %v", recordsFlagName,
			directory, firstError(recordsError, rootError)))
	}
	if relative, relativeError := filepath.Rel(realRoot, realRecords); relativeError == nil && relative != ".." &&
		!strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", steward.Refuse(fmt.Sprintf("--%s names %s, inside the checkout, and a record in the change's own "+
			"tree would let the change vouch for itself; the runner lays the records outside it", recordsFlagName,
			directory))
	}
	return directory, nil
}

// firstError is the first of failures that isn't nil.
func firstError(failures ...error) error {
	for _, failure := range failures {
		if failure != nil {
			return failure
		}
	}
	return nil
}

// recordSummary is what a pass keeps of the record it passed on, as run.py's darwinLegSummary: enough to find the
// leg's log and check its digest.
func recordSummary(verdict legVerdict) string {
	words := []string{verdict.green}
	for _, key := range []string{"tip", "host", "claim", "job"} {
		if value, isText := textOf(verdict.record[key]); isText {
			words = append(words, key+" "+value)
		}
	}
	if logged, isObject := objectOf(verdict.record["log"]); isObject {
		if sum, isText := textOf(logged["sha256"]); isText {
			words = append(words, "log "+sum)
		}
	}
	return strings.Join(words, ", ")
}

// stepGoList is GoList through the step's RunTool, so a recorded run replays it and the report times it. go reads the
// candidate's files as the thing under test, and what it said is answered only of a tree it left as the candidate's
// commit: a moved tree fails the step, treeMoved, and is answered as an error, which movedOf then answers too, for
// the step to end with in place of the error pathsDigest wraps it in.
func stepGoList(stepContext *steward.Context) (list GoList, movedOf func() error) {
	var moved error
	return func(arguments []string, variables map[string]string) (string, int, string, error) {
		var standardOutput bytes.Buffer
		ran, runError := stepContext.RunTool(steward.Tool{
			Name:           "go",
			Arguments:      arguments,
			Variables:      variables,
			StandardOutput: &standardOutput,
			UnderTest:      true,
		})
		if runError != nil {
			return "", -1, "", runError
		}
		if movedError := gate.TreeUnmoved(stepContext); movedError != nil {
			moved = movedError
			return "", -1, "", movedError
		}
		return standardOutput.String(), ran.ExitCode, string(ran.Output), nil
	}, func() error { return moved }
}
