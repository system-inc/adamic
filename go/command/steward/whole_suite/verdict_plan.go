package whole_suite

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// Loom's runner may lay a third cache beside Go's and the products', verdicts: the passes recorded by main's fills and
// by the Lands that landed, a file a package, each named by the package's unit key (go/command/steward/unit_key) under
// the floor none, laid as the products are (layeredCacheOf): a shared view, read-only, and the job's layer. The runner
// promotes a Fill's layer into the shared view, and a Land's only once GitHub records its group merged as exactly the
// commit the Land judged; it never promotes a Proof's.
//
// Who writes: a Fill runs every package, whatever the shared view holds, since a fill that reused a pass would carry a
// wrong one past the next fill, and writes a pass into the layer for each package that passed whole, naming the base
// it judged. A Land writes a pass for each package it ran that passed whole, naming the candidate it judged, which
// becomes main's merge commit if it lands, and only when its whole run passed: one package red, or a skip the census
// fails, and it writes none, since a Land that didn't pass doesn't land. A package a Land reused ran nowhere here, so
// it writes no pass of it; its pass is the one already recorded. A Proof writes nothing. A pass names its commit whole.
//
// Who reads: a Land or a Proof reads the shared view, and a package whose key here has a pass there, from a commit on
// main's first-parent line from the run's base, leaves the run, and the step says each one with the commit it came
// from. Any doubt runs the package: a pass that doesn't read, a key that can't be made, a commit off the line. A Fill
// reads nothing. A run whose `STEWARD_REPLAY` is None reads nothing kept, so it reuses no pass and runs every package,
// and says so; its writes are still its event's, as steward's Inputs say of None, so a Land under None writes the
// passes of what it ran fresh. With no verdicts cache laid the step runs exactly as it did without one, the same
// script with the same arguments.
//
// Who compares: a Land under None is a cold run, one Loom's server chooses so that a key too narrow is caught. It
// reuses nothing, and once its suite has failed it reads the shared view for each package that failed fresh: a pass
// there under the key this run made for the package, of this scheme since the scheme is in the key, says the package
// passed where its key was the same and fails here. Either the key holds too little of what the package's tests read
// or one of its tests is a flake, and the step says it as a KeyTooNarrowRule Finding naming the package, the key and
// the pass's commit, which the server reads to hold promotion. A pass that doesn't read, or that names another key or
// another package, is a doubt, said on the step's output and never a Finding.
//
// The key holds what the package's tests compile and read as unit_key keys them; what runs them is the rest of the
// key: the image, by the digest of its manifest, and the step's own recipe, its script, its variables and the base's
// skip census, since a reused package's skips were held to the rows of its fill. A test that runs a program its key
// doesn't hold reuses a pass when only that program changed: that is the floor none's gap, the walker of #zd7wz1h's to
// close.

// verdictCacheName is the name Loom's runner lays the verdicts cache under, so its two variables are
// `LOOM_CACHE_VERDICTS_SHARED` and `LOOM_CACHE_VERDICTS_LAYER` (cacheVariables).
const verdictCacheName = "verdicts"

// passSuffix ends the name of a pass's file, `<key>.pass`.
const passSuffix = ".pass"

// verdictScheme names how the step records and reuses a pass, held in every key's gate inputs, so a pass recorded by
// another scheme is never read as one of this.
const verdictScheme = "adamic-tests-pass-v1"

// manifestName is the file under the block that names the image by each piece's digest and the tools' versions, as
// go/progress/block_report/environment.sh writes it.
const manifestName = "manifest.json"

// imageTool is the name the image is held under in a key's tools.
const imageTool = "image"

// KeyTooNarrowRule is the rule of a cold Land's Finding for a package that failed fresh under a key the shared view
// holds a pass for (narrowKeysOf).
const KeyTooNarrowRule = "KeyTooNarrow"

// fullCommit is a commit named whole, 40 lowercase hex digits, as the runner names one.
var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// verdictPass is one pass a Fill or a Land recorded, the JSON of `<key>.pass`: the key it was recorded under, the
// package's import path, go test's `ok` line for it, and the commit the run judged.
type verdictPass struct {
	Key      string `json:"key"`
	Package  string `json:"package"`
	PassLine string `json:"passLine"`
	Commit   string `json:"commit"`
}

// keyedPackage is one package with tests the judged tree keys: its unit key and its directory as the suite's script
// names it, `./<path>` from the tree's root.
type keyedPackage struct {
	key       string
	directory string
}

// reusedPackage is a package a Land or a Proof leaves out of its run, with the pass it reuses.
type reusedPackage struct {
	importPath string
	directory  string
	pass       verdictPass
}

// verdictPlan is what the verdicts cache asks of the run: the keys of the judged tree's packages by import path, the
// packages a Land or a Proof reuses, on a Fill or a Land the layer its passes are written to with the commit they
// name, the one the run judged, and on a Land under None the shared view each package that fails is compared with.
// Its zero value is a run with no verdicts cache, which runs every package, writes nothing and compares nothing.
type verdictPlan struct {
	keys     map[string]keyedPackage
	reused   []reusedPackage
	layer    string
	commit   string
	compared string
}

// reusedDirectories are the reused packages' directories as reusingSuiteScript takes them, one argument.
func (plan verdictPlan) reusedDirectories() string {
	directories := make([]string, 0, len(plan.reused))
	for _, reused := range plan.reused {
		directories = append(directories, reused.directory)
	}
	return strings.Join(directories, " ")
}

// planVerdicts reads the runner's verdicts cache through lookup and answers what it asks of the run over tree, the
// copy of commit. With none laid it answers the zero plan and says nothing, so the run is the one it was without it.
// With one laid, a Proof whose replay is None (steward.ReplayNone, `STEWARD_REPLAY`) reuses nothing and says so,
// keying nothing, since it reads nothing kept and writes nothing; otherwise every package with tests is keyed
// (keyTree). A Fill or a Land writes to the layer, naming commit, when commit is named whole; a Fill, and a Land whose
// replay is None, reuses nothing, the Land comparing each package that fails with the shared view instead
// (narrowKeysOf); and any other Land or Proof reuses each pass the shared view holds that it can trust (reusableOf).
// Each doubt is said on the step's output and answers less reuse or no pass written, never a refusal: a run with no
// reuse is the run without a cache.
func planVerdicts(
	stepContext *steward.Context,
	commit string,
	history string,
	tree string,
	block string,
	temporary string,
	caches runnerCaches,
	lookup func(name string) (string, bool),
) verdictPlan {
	shared, layer, notTaken := layeredCacheOf(verdictCacheName, lookup)
	if notTaken != nil {
		verdictsSaid(stepContext, "the runner's verdicts cache isn't taken, so every package runs and no pass is "+
			"written: %v", notTaken)
		return verdictPlan{}
	}
	if shared == "" {
		return verdictPlan{}
	}
	replayNone := stepContext.Inputs.Event != report.RunEventFill && stepContext.Inputs.Replay == steward.ReplayNone
	if replayNone {
		verdictsSaid(stepContext, "%s is None, so this run reads nothing kept: no pass recorded on main is "+
			"reused, and every package runs", steward.VariableReplay)
		if stepContext.Inputs.Event == report.RunEventProof {
			return verdictPlan{}
		}
	}
	keys, unkeyed, keyError := keyTree(stepContext, history, tree, block, temporary, caches)
	if keyError != nil {
		verdictsSaid(stepContext, "every package runs and no pass is written, since the packages' keys can't be "+
			"made: %v", keyError)
		return verdictPlan{}
	}
	for _, refusal := range unkeyed {
		verdictsSaid(stepContext, "%s", refusal)
	}
	plan := verdictPlan{keys: keys}
	switch {
	case stepContext.Inputs.Event == report.RunEventProof:
		// A Proof writes nothing: the commit it judges is a pull request's test merge, which never becomes main's.
	case !fullCommit.MatchString(commit):
		verdictsSaid(stepContext, "no pass is written, since the commit this %s judges, %q, isn't named whole",
			stepContext.Inputs.Event, commit)
	case stepContext.Inputs.Event == report.RunEventFill:
		verdictsSaid(stepContext, "a fill runs every package and reuses no pass; %d packages are keyed, each that "+
			"passes whole to be written to the layer %s", len(keys), layer)
		plan.layer = layer
		plan.commit = commit
	default:
		verdictsSaid(stepContext, "each package this Land runs that passes whole is written to the layer %s, "+
			"naming %s, if the whole run passes, and none if it doesn't", layer, commit)
		plan.layer = layer
		plan.commit = commit
	}
	if replayNone {
		verdictsSaid(stepContext, "this Land is a cold run: each package that fails is compared with the shared "+
			"view, and one with a pass there under its key here is said as a key too narrow or a flake")
		plan.compared = shared
	}
	if stepContext.Inputs.Event == report.RunEventFill || replayNone {
		return plan
	}
	onLine := func(string) (bool, error) {
		return false, errors.New("the run names no base")
	}
	if stepContext.Inputs.Base != nil {
		onLine = firstParentLine(history, *stepContext.Inputs.Base)
	}
	reused, said := reusableOf(keys, shared, onLine)
	for _, line := range said {
		verdictsSaid(stepContext, "%s", line)
	}
	for _, each := range reused {
		verdictsSaid(stepContext, "%s reuses its pass recorded at %s, and leaves the run: %s",
			each.importPath, each.pass.Commit, each.pass.PassLine)
	}
	verdictsSaid(stepContext, "%d of the %d packages keyed reuse a pass recorded on main; every other package runs",
		len(reused), len(keys))
	plan.reused = reused
	return plan
}

// keyTree keys every package with tests of tree under the floor none: its index read by unit_key.OpenTree, which
// takes the step's copy since the copy is a repository of its own whose index is its commit, and go's listing of it
// read in the image the suite runs in (goInImage). The policy is the base's executors.txt and compiler map with the
// tree's own; the tools are the image, by its manifest's digest; the gate inputs are the step's recipe (gateInputsOf).
// A package the key refuses is answered with why, unkeyed, and runs; an error is one no package can be keyed past.
func keyTree(
	stepContext *steward.Context,
	history string,
	tree string,
	block string,
	temporary string,
	caches runnerCaches,
) (map[string]keyedPackage, []string, error) {
	if stepContext.Inputs.Base == nil {
		return nil, nil, fmt.Errorf("%s is unset, so the base's policy can't be read", steward.VariableBase)
	}
	change := gate.Change{Base: *stepContext.Inputs.Base, Repository: history}
	image, imageError := imageOf(block)
	if imageError != nil {
		return nil, nil, imageError
	}
	policy, policyError := policyOf(change, tree)
	if policyError != nil {
		return nil, nil, policyError
	}
	inputs, inputsError := gateInputsOf(change)
	if inputsError != nil {
		return nil, nil, inputsError
	}
	run := goInImage{stepContext: stepContext, tree: tree, block: block, temporary: temporary, caches: caches}
	keyer, openError := unit_key.Open(tree, run.run, policy)
	if openError != nil {
		return nil, nil, openError
	}
	shared := unit_key.Shared{
		Floor:      unit_key.FloorNone,
		Tools:      map[string]string{imageTool: image},
		GateInputs: inputs,
	}
	keys := map[string]keyedPackage{}
	unkeyed := []string{}
	for _, importPath := range keyer.Packages() {
		result, keyError := keyer.Key(shared, unit_key.Unit{Package: importPath})
		if keyError != nil {
			unkeyed = append(unkeyed, fmt.Sprintf("%s runs and gets no pass, since its key can't be made: %v",
				importPath, keyError))
			continue
		}
		directory, directoryError := keyer.PackageDirectory(importPath)
		if directoryError != nil {
			unkeyed = append(unkeyed, fmt.Sprintf("%s runs and gets no pass, since its directory can't be named: %v",
				importPath, directoryError))
			continue
		}
		keys[importPath] = keyedPackage{key: result.Key, directory: "./" + directory}
	}
	return keys, unkeyed, nil
}

// imageOf is the image at block as a key's tools hold it, "sha256 <hex>" of its manifest, which names every piece of
// the image by its digest and the tools by their versions. A block with no manifest names no image, so no key is made.
func imageOf(block string) (string, error) {
	content, readError := os.ReadFile(filepath.Join(block, manifestName))
	if readError != nil {
		return "", fmt.Errorf("the image's %s can't be read, so no pass can be told to have run in this image: %w",
			manifestName, readError)
	}
	sum := sha256.Sum256(content)
	return "sha256 " + hex.EncodeToString(sum[:]), nil
}

// policyOf is the policy a key holds: the base's executors.txt and compiler map, read from the history as the gate
// reads its policy, and the tree's own, read from the copy. A file either doesn't hold declares nothing.
func policyOf(change gate.Change, tree string) (unit_key.Policy, error) {
	policy := unit_key.Policy{}
	for _, file := range []struct {
		path      string
		base      *[]byte
		candidate *[]byte
	}{
		{reads_lines.ExecutorsPath, &policy.BaseExecutors, &policy.CandidateExecutors},
		{compiler_census.MapPath, &policy.BaseCompilerMap, &policy.CandidateCompilerMap},
	} {
		content, _, baseError := gate.ReadPolicy(change, file.path, contentOf)
		if baseError != nil {
			return policy, baseError
		}
		*file.base = content
		own, ownError := os.ReadFile(filepath.Join(tree, filepath.FromSlash(file.path)))
		if ownError != nil && !errors.Is(ownError, fs.ErrNotExist) {
			return policy, fmt.Errorf("the tree's %s can't be read: %w", file.path, ownError)
		}
		*file.candidate = own
	}
	return policy, nil
}

// contentOf is a policy file's content as it is, for gate.ReadPolicy.
func contentOf(content []byte) ([]byte, error) {
	return content, nil
}

// gateInputsOf is the step's recipe as a key's gate inputs hold it, the sha256 of its canonical JSON: verdictScheme,
// the suite's script, the variables it runs with but its temporary directories, which name the run's scratch, and the
// skip census's rows at the base, null where the base holds none.
func gateInputsOf(change gate.Change) (string, error) {
	census, held, censusError := gate.ReadPolicy(change, SkipCensusPath, contentOf)
	if censusError != nil {
		return "", censusError
	}
	variables := suiteVariables("")
	delete(variables, "TMPDIR")
	delete(variables, "GOTMPDIR")
	recipe := struct {
		Scheme    string            `json:"scheme"`
		Script    string            `json:"script"`
		Variables map[string]string `json:"variables"`
		Census    *string           `json:"census"`
	}{Scheme: verdictScheme, Script: suiteScript, Variables: variables}
	if held {
		recipe.Census = new(string(census))
	}
	encoded, encodeError := json.Marshal(recipe)
	if encodeError != nil {
		return "", encodeError
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// firstParentLine answers whether a commit is on main's first-parent line from base, read once from the history with
// git, `git rev-list --first-parent <base>`, the first time it is asked. A history that can't answer is the error of
// every ask.
func firstParentLine(history string, base string) func(commit string) (bool, error) {
	var line map[string]bool
	var lineError error
	return func(commit string) (bool, error) {
		if line == nil && lineError == nil {
			git := renames.CommandGit(history, toolchain.GitEnvironment())
			listed, listError := git(nil, "rev-list", "--first-parent", base)
			if listError != nil {
				lineError = fmt.Errorf("main's first-parent line from %s can't be read from the history: %w", base,
					listError)
			} else {
				line = map[string]bool{}
				for _, each := range strings.Fields(string(listed)) {
					line[each] = true
				}
			}
		}
		if lineError != nil {
			return false, lineError
		}
		return line[commit], nil
	}
}

// reusableOf are the packages of keys whose pass shared holds and can be trusted, sorted by import path, with a line
// said for each pass that is there and can't be: one that doesn't read (readPass), one recorded under another key or
// for another package, and one whose commit onLine doesn't place on main's first-parent line from the base. A package
// with no pass under its key says nothing, and runs.
func reusableOf(
	keys map[string]keyedPackage,
	shared string,
	onLine func(commit string) (bool, error),
) ([]reusedPackage, []string) {
	reused := []reusedPackage{}
	said := []string{}
	for _, importPath := range slices.Sorted(maps.Keys(keys)) {
		keyed := keys[importPath]
		pass, found, readError := readPass(shared, keyed.key)
		switch {
		case !found:
			continue
		case readError != nil:
			said = append(said, fmt.Sprintf("%s runs: its pass in the shared view can't be read: %v", importPath,
				readError))
			continue
		case pass.Key != keyed.key || pass.Package != importPath:
			said = append(said, fmt.Sprintf("%s runs: the pass under its key %s says the key %s and the package %s",
				importPath, keyed.key, pass.Key, pass.Package))
			continue
		}
		on, lineError := onLine(pass.Commit)
		if lineError != nil {
			said = append(said, fmt.Sprintf("%s runs: %v", importPath, lineError))
			continue
		}
		if !on {
			said = append(said, fmt.Sprintf("%s runs: its pass is from %s, which isn't on main's first-parent line "+
				"from the base", importPath, pass.Commit))
			continue
		}
		reused = append(reused, reusedPackage{importPath: importPath, directory: keyed.directory, pass: pass})
	}
	return reused, said
}

// readPass reads the pass shared holds under key, `<key>.pass`, strictly: one JSON object with no field verdictPass
// doesn't know and nothing after it, every field said, its commit named whole and its pass line go test's `ok`.
// found is false when there is no such file; any other file there that doesn't read so is an error.
func readPass(shared string, key string) (verdictPass, bool, error) {
	content, readError := os.ReadFile(filepath.Join(shared, key+passSuffix))
	if errors.Is(readError, fs.ErrNotExist) {
		return verdictPass{}, false, nil
	}
	if readError != nil {
		return verdictPass{}, true, readError
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	var pass verdictPass
	if decodeError := decoder.Decode(&pass); decodeError != nil {
		return verdictPass{}, true, decodeError
	}
	if _, trailingError := decoder.Token(); !errors.Is(trailingError, io.EOF) {
		return verdictPass{}, true, errors.New("it holds more than one JSON value")
	}
	switch {
	case pass.Key == "" || pass.Package == "":
		return verdictPass{}, true, errors.New("it names no key or no package")
	case !fullCommit.MatchString(pass.Commit):
		return verdictPass{}, true, fmt.Errorf("its commit %q isn't named whole", pass.Commit)
	case !strings.HasPrefix(pass.PassLine, "ok "):
		return verdictPass{}, true, fmt.Errorf("its pass line %q isn't go test's ok", pass.PassLine)
	}
	return pass, true, nil
}

// sayNarrowKeys says what a cold Land's comparison found (narrowKeysOf): a Finding for each package that failed fresh
// under a key the shared view holds a pass for, a line on the step's output for each doubt, and how many it found.
func sayNarrowKeys(stepContext *steward.Context, plan verdictPlan, events *suiteEvents) error {
	findings, said, failed := narrowKeysOf(plan, events)
	for _, line := range said {
		verdictsSaid(stepContext, "%s", line)
	}
	for _, finding := range findings {
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
	}
	verdictsSaid(stepContext, "%d of the %d keyed packages that failed hold a pass under their key in the shared "+
		"view", len(findings), failed)
	return nil
}

// narrowKeysOf compares each keyed package that failed fresh in a cold Land's run with the shared view plan compares
// with, sorted by import path: a pass there under the package's key, read whole (readPass) and naming that key and
// that package, is a KeyTooNarrowRule Finding, and a pass there that can't be read or names another key or package is
// a line said, since a doubt is never a Finding. A package failed fresh when one of its tests failed or it failed
// outside any test, in its build or its process; one the skip census alone failed ran every test green. It answers
// the findings, the lines said and how many keyed packages failed.
func narrowKeysOf(plan verdictPlan, events *suiteEvents) ([]report.Finding, []string, int) {
	failedPackages := map[string]bool{}
	for _, failure := range events.failures {
		failedPackages[failure.packagePath] = true
	}
	findings := []report.Finding{}
	said := []string{}
	failed := 0
	for _, importPath := range slices.Sorted(maps.Keys(plan.keys)) {
		if !failedPackages[importPath] {
			continue
		}
		failed++
		keyed := plan.keys[importPath]
		pass, found, readError := readPass(plan.compared, keyed.key)
		switch {
		case !found:
			continue
		case readError != nil:
			said = append(said, fmt.Sprintf("%s failed, and the pass under its key %s in the shared view can't be "+
				"read, so it tells nothing of the key: %v", importPath, keyed.key, readError))
			continue
		case pass.Key != keyed.key || pass.Package != importPath:
			said = append(said, fmt.Sprintf("%s failed, and the pass under its key %s in the shared view says the key "+
				"%s and the package %s, so it tells nothing of the key", importPath, keyed.key, pass.Key, pass.Package))
			continue
		}
		findings = append(findings, report.Finding{
			Rule: KeyTooNarrowRule,
			Message: fmt.Sprintf("%s failed fresh under the key %s, which holds its pass recorded at %s: the key "+
				"holds too little of what its tests read, or one of its tests is a flake", importPath, keyed.key,
				pass.Commit),
			Lines: []string{pass.PassLine},
		})
	}
	return findings, said, failed
}

// writePasses writes each pass of a Fill's or a Land's run (passesOf) into plan's layer. A Land writes all or nothing:
// one that didn't pass whole (passedWhole) writes no pass at all, since it doesn't land, and the runner promotes a
// Land's layer only for the merge it judged. A Fill writes the pass of each package that passed whole though others
// didn't, since main's tip is what it is whatever its fill found. Each pass that can't be written is said on the
// step's output and changes no verdict, since a package with no pass runs on the next merge.
func writePasses(stepContext *steward.Context, plan verdictPlan, events *suiteEvents) {
	if stepContext.Inputs.Event == report.RunEventLand && !passedWhole(events) {
		verdictsSaid(stepContext, "this Land didn't pass whole, so no pass is written to the layer %s", plan.layer)
		return
	}
	written := 0
	for _, pass := range passesOf(plan, events) {
		if writeError := writePass(plan.layer, pass); writeError != nil {
			verdictsSaid(stepContext, "%s's pass can't be written to the layer: %v", pass.Package, writeError)
			continue
		}
		written++
	}
	verdictsSaid(stepContext, "%d passes written to the layer %s for the %s at %s, of %d packages keyed",
		written, plan.layer, stepContext.Inputs.Event, plan.commit, len(plan.keys))
}

// passedWhole is whether the suite's run passed whole: no test failed, no package ended `FAIL`, and the census failed
// no skip, the last of which ends the step Failed with go test's exit 0.
func passedWhole(events *suiteEvents) bool {
	return events.failed == 0 && events.packagesFailed == 0 && len(events.failingPackages) == 0 &&
		len(events.censusFailing) == 0
}

// passesOf are the passes of a Fill's or a Land's run, sorted by package: one for each keyed package that passed
// whole, its own pass with go test's `ok` line, no test of it failed and no skip of it the census failed, naming
// plan's commit. A package a Land reused never ran, so it ended with no pass here and gets none.
func passesOf(plan verdictPlan, events *suiteEvents) []verdictPass {
	passes := []verdictPass{}
	for _, importPath := range slices.Sorted(maps.Keys(plan.keys)) {
		passLine, passed := events.passedPackages[importPath]
		if !passed || passLine == "" || events.failingPackages[importPath] || events.censusFailing[importPath] {
			continue
		}
		passes = append(passes, verdictPass{Key: plan.keys[importPath].key, Package: importPath, PassLine: passLine,
			Commit: plan.commit})
	}
	return passes
}

// writePass writes pass into layer as `<key>.pass`, written whole beside it under a name starting with a dot and
// renamed into place, so a reader of the layer never meets half a pass.
func writePass(layer string, pass verdictPass) error {
	encoded, encodeError := json.Marshal(pass)
	if encodeError != nil {
		return encodeError
	}
	file, createError := os.CreateTemp(layer, "."+pass.Key+passSuffix+"-")
	if createError != nil {
		return createError
	}
	_, writeError := file.Write(append(encoded, '\n'))
	if joined := errors.Join(writeError, file.Close()); joined != nil {
		// Ignored: the file half written is the one the error names, and a dot name no reader takes for a pass.
		_ = os.Remove(file.Name())
		return joined
	}
	if renameError := os.Rename(file.Name(), filepath.Join(layer, pass.Key+passSuffix)); renameError != nil {
		// Ignored: as above.
		_ = os.Remove(file.Name())
		return renameError
	}
	return nil
}

// verdictsSaid writes one line of the step's about the verdicts cache on its output, opened with its name.
func verdictsSaid(stepContext *steward.Context, format string, arguments ...any) {
	// Ignored: a log that can't be written loses only what a person reads.
	fmt.Fprintf(stepContext.StandardOutput, TestsName+": verdicts: "+format+"\n", arguments...)
}
