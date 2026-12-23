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
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/command/steward/whole_run_paths"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// Loom's runner may lay a third cache beside Go's and the products', verdicts: the passes recorded by main's fills and
// by the Integrates that landed, a file a package, each named by the package's unit key (go/command/steward/unit_key)
// under the floor none, laid as the products are (layeredCacheOf): a shared view, read-only, and the job's layer. The
// runner promotes the layer of main's fill, a Warm or a ReleaseCandidate, into the shared view, and an Integrate's only
// once GitHub records its group merged as exactly the commit the Integrate judged; it never promotes a Preview's.
//
// Who writes: a Warm or a ReleaseCandidate runs every package, whatever the shared view holds, since a fill that reused
// a pass would carry a wrong one past the next fill, and writes a pass into the layer for each package that passed
// whole, naming the base it judged. An Integrate writes a pass for each package it ran that passed whole, naming the
// change it judged, which becomes main's merge commit if it lands, and only when its whole run passed: one package
// red, or a skip the census fails, and it writes none, since an Integrate that didn't pass doesn't land. A package an
// Integrate reused ran nowhere here, so it writes no pass of it; its pass is the one already recorded. A Preview writes
// nothing. A pass names its commit whole.
//
// Who reads: an Integrate or a Preview reads the shared view, and a package whose key here has a pass there, from a
// commit on the runner's list of main's landings (main_landings.go), leaves the run, and the step says each one with
// the commit it came from. Any doubt runs the package: a pass that doesn't read, a key that can't be made, a commit
// that isn't on the list, no list. A Warm or a ReleaseCandidate reuses nothing. Nor does a run whose `STEWARD_REPLAY`
// is None, which reads nothing kept to reuse it, runs every package, and says so; its writes are still its run
// reason's, as steward's ReplayNone says, so an Integrate under None writes the passes of what it ran fresh. With no
// verdicts cache laid every package runs.
//
// Who compares: each run that runs every package whatever the shared view holds, a Warm, a ReleaseCandidate or an
// Integrate under None, so a pass that is wrong is caught by a run that didn't take it. Once merges reuse, main's fills
// are the runs left that run everything. Such a run says how many passes are laid under its keys, and one with none, or
// with no verdicts cache at all, says it compares nothing: that is a compare not made, never a clean one, and fails
// nothing. Once its suite has failed it reads the shared view for each package that failed fresh: a pass there under
// the key this run made for the package, of this scheme since the scheme is in the key, says the package passed where
// its key was the same and fails here. Either the key holds too little of what the package's tests read or one of its
// tests is a flake, so the package runs once more, alone (second_run.go), and the step says which, on its output and as
// a KeyTooNarrowRule, a FlakyPackageRule or an UnansweredPackageRule Finding naming the package, the key and the pass's
// commit, which Loom's server reads to drop the pass and hold its key. A pass that doesn't read, or that names another
// key or another package, is a doubt, said on the step's output and never a Finding. A laid pass is compared and
// nothing else: what a run writes is the passes of its own packages alone. An Integrate that may reuse compares
// nothing, nor does a Preview.
//
// The key holds what the package's tests compile and read as unit_key keys them; what runs them is the rest of the
// key: the image, by the digest of its manifest, and the step's own recipe, its script, its variables and the base's
// skip census, since a reused package's skips were held to the census rows of the run that recorded its pass. A test
// that runs a program its key doesn't hold reuses a pass when only that program changed: that is the floor none's gap,
// the walker of #zd7wz1h's to close.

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

// KeyTooNarrowRule is the rule of the Finding a run that reuses nothing makes for a package that failed fresh under a
// key the shared view holds a pass for, and failed again when it was run once more, alone (contradictedFinding).
const KeyTooNarrowRule = "KeyTooNarrow"

// PassesUnreadRule is the rule of the Finding a merge makes in place of its reuse's counts when it could take no pass,
// since it has no list of main's landings (countReuse). Loom's comment on a pull request reads it by this name.
const PassesUnreadRule = "PassesUnread"

// fullCommit is a commit named whole, 40 lowercase hex digits, as the runner names one.
var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// verdictPass is one pass a fill or an Integrate recorded, the JSON of `<key>.pass`: the key it was recorded under, the
// package's import path, go test's `ok` line for it, and the commit the run judged.
type verdictPass struct {
	Key      string `json:"key"`
	Package  string `json:"package"`
	PassLine string `json:"passLine"`
	Commit   string `json:"commit"`
}

// keyedPackage is one package with tests the judged tree keys: its unit key, its directory as the suite's script
// names it, `./<path>` from the tree's root, and what holds it from reuse (unit_key's Result.Held), none when nothing
// does.
type keyedPackage struct {
	key       string
	directory string
	held      []string
}

// reusedPackage is a package an Integrate or a Preview leaves out of its run, with the pass it reuses.
type reusedPackage struct {
	importPath string
	directory  string
	pass       verdictPass
}

// verdictPlan is what the verdicts cache asks of the run: the keys of the judged tree's packages by import path, with
// the keyer that made them, nil when none did; every package with tests, keyed or not, by import path; the packages an
// Integrate or a Preview reuses, on a Warm, a ReleaseCandidate or an Integrate the layer its passes are written to with
// the commit they name, the one the run judged, and on a run that reuses nothing and has a pass laid under one of its
// keys, the shared view each package that fails is compared with and main's landings a merge would hold its passes to,
// or why there is no list of them. mayReuse says the run looked for a pass to reuse for each package keyed, whether or
// not it found one. Its zero value is a run with no verdicts cache, which runs every package, writes nothing and
// compares nothing.
type verdictPlan struct {
	keys      map[string]keyedPackage
	keyer     *unit_key.Keyer
	withTests []string
	reused    []reusedPackage
	mayReuse  bool
	layer     string
	commit    string
	compared  string
	landings  mainLandings
	unlisted  error
}

// reusedDirectories are the reused packages' directories as productsScript takes them, one argument.
func (plan verdictPlan) reusedDirectories() string {
	directories := make([]string, 0, len(plan.reused))
	for _, reused := range plan.reused {
		directories = append(directories, reused.directory)
	}
	return strings.Join(directories, " ")
}

// planVerdicts reads the runner's verdicts cache through lookup and answers what it asks of the run over tree, the
// copy of commit. With none laid it answers the zero plan, so the run is the one it was without it, and says nothing
// but that a run that would compare has nothing to compare with.
// With one laid, a Preview whose replay is None (steward.ReplayNone, `STEWARD_REPLAY`) reuses nothing and says so,
// keying nothing, since it reads nothing kept and writes nothing; otherwise every package with tests is keyed
// (keyTree). A Warm, a ReleaseCandidate or an Integrate writes to the layer, naming commit, when commit is named whole;
// a Warm or a ReleaseCandidate, and an Integrate whose replay is None, reuses nothing and compares each package that
// fails with the shared view instead (sayContradicted), when a pass is laid there under one of its keys; and any other
// Integrate or Preview reuses each pass the shared view holds that it can trust (reusableOf). Each doubt is said on the
// step's output and answers less reuse or no pass written, never a refusal: a run with no reuse is the run without a
// cache.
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
	runReason := stepContext.RunReason()
	warms := runReason == report.RunReasonWarm || runReason == report.RunReasonReleaseCandidate
	replayNone := !warms && stepContext.Replay() == steward.ReplayNone
	compares := warms || replayNone && runReason == report.RunReasonIntegrate
	shared, layer, notTaken := layeredCacheOf(verdictCacheName, lookup)
	if notTaken != nil {
		planSaid(stepContext, "the runner's verdicts cache isn't taken, so every package runs and no pass is "+
			"written or compared: %v", notTaken)
		return verdictPlan{}
	}
	if shared == "" {
		if compares {
			planSaid(stepContext, "this %s compares nothing, since no verdicts cache is laid for it: it says "+
				"nothing of the passes main holds", runReason)
		}
		return verdictPlan{}
	}
	if replayNone {
		planSaid(stepContext, "%s is None, so this run reads nothing kept: no pass recorded on main is "+
			"reused, and every package runs", steward.VariableReplay)
		if runReason == report.RunReasonPreview {
			return verdictPlan{}
		}
	}
	keyer, keys, unkeyed, keyError := keyTree(stepContext, commit, history, tree, block, temporary, caches)
	if keyError != nil {
		planSaid(stepContext, "every package runs and no pass is written or compared, since the packages' keys "+
			"can't be made: %v", keyError)
		return verdictPlan{}
	}
	for _, refusal := range unkeyed {
		planSaid(stepContext, "%s", refusal)
	}
	plan := verdictPlan{keys: keys, keyer: keyer, withTests: keyer.Packages()}
	switch {
	case runReason == report.RunReasonPreview:
		// A Preview writes nothing: the commit it judges is a pull request's test merge, which never becomes main's.
	case !fullCommit.MatchString(commit):
		planSaid(stepContext, "no pass is written, since the commit this %s judges, %q, isn't named whole",
			runReason, commit)
	case warms:
		planSaid(stepContext, "a fill runs every package and reuses no pass; %d packages are keyed, each that "+
			"passes whole to be written to the layer %s", len(keys), layer)
		plan.layer = layer
		plan.commit = commit
	default:
		planSaid(stepContext, "each package this Integrate runs that passes whole is written to the layer %s, "+
			"naming %s, if the whole run passes, and none if it doesn't", layer, commit)
		plan.layer = layer
		plan.commit = commit
	}
	if compares {
		if laid := laidPasses(keys, shared); laid > 0 {
			planSaid(stepContext, "%d of the %d packages keyed have a pass laid under their key; this %s runs "+
				"each all the same, and runs each that fails once more to tell a key too narrow from a flake", laid,
				len(keys), runReason)
			plan.compared = shared
			plan.landings, plan.unlisted = readMainLandings(history)
		} else {
			planSaid(stepContext, "this %s compares nothing, since no pass is laid under any of the %d packages' "+
				"keys: it says nothing of the passes main holds", runReason, len(keys))
		}
		return plan
	}
	return planReuse(stepContext, plan, shared, history)
}

// planReuse is plan, whose packages are keyed, with each it reuses by a pass shared holds and that can be trusted
// (reusableOf), its commit one of main's landings by the list beside history (readMainLandings). Without that list it
// reuses none and says why once, and it hasn't looked for a pass, so the run counts no reuse and reports why
// (countReuse).
func planReuse(stepContext *steward.Context, plan verdictPlan, shared string, history string) verdictPlan {
	landings, landingsError := readMainLandings(history)
	if landingsError != nil {
		planSaid(stepContext, "every package runs, since no pass can be told to have landed on main: %v", landingsError)
		plan.unlisted = landingsError
		return plan
	}
	reused, said := reusableOf(plan.keys, shared, landings)
	for _, line := range said {
		planSaid(stepContext, "%s", line)
	}
	for _, each := range reused {
		planSaid(stepContext, "%s reuses its pass recorded at %s, and leaves the run: %s",
			each.importPath, each.pass.Commit, each.pass.PassLine)
	}
	planSaid(stepContext, "%d of the %d packages keyed reuse a pass recorded on main; every other package runs",
		len(reused), len(plan.keys))
	plan.reused = reused
	plan.mayReuse = true
	return plan
}

// The names Tests counts a run's reuse under (countReuse), which Loom's comment on a pull request reads.
const (
	packagesReusedCount = "PackagesReused"
	packagesKeyedCount  = "PackagesKeyed"
)

// countReuse counts, once each, the packages plan leaves out of the run since main already passed them, and the
// packages keyed, which they're out of. A run that found none to reuse counts zero, so it reads apart from one that
// didn't look: a run that reuses nothing by its reason or its replay, or that has no cache or no keys, counts neither.
// A merge that couldn't look, for want of a list of main's landings, counts neither and says why in a Finding, which
// fails nothing.
func countReuse(stepContext *steward.Context, plan verdictPlan) error {
	if plan.unlisted != nil && plan.compared == "" {
		return stepContext.Finding(report.Finding{
			Rule: PassesUnreadRule,
			Message: fmt.Sprintf("every package ran, since no pass can be told to have landed on main: %v",
				plan.unlisted),
		})
	}
	if !plan.mayReuse {
		return nil
	}
	if countError := stepContext.Count(packagesReusedCount, uint64(len(plan.reused))); countError != nil {
		return countError
	}
	return stepContext.Count(packagesKeyedCount, uint64(len(plan.keys)))
}

// openKeyer opens the keyer of tree: its index read by unit_key.OpenTree, which takes the step's copy since the copy is
// a repository of its own whose index is its commit, and go's listing of it read in the image the suite runs in
// (goInImage). The policy is the base's executors.txt and compiler map with the tree's own, the union of both sides'
// reads (policyOf).
func openKeyer(
	stepContext *steward.Context,
	commit string,
	history string,
	tree string,
	block string,
	temporary string,
	caches runnerCaches,
) (*unit_key.Keyer, error) {
	if stepContext.BaseCommit() == nil {
		return nil, fmt.Errorf("%s is unset, so the base's policy can't be read", steward.VariableBaseCommit)
	}
	change := gate.Change{Base: *stepContext.BaseCommit(), Candidate: commit, Repository: history}
	policy, policyError := policyOf(change, tree)
	if policyError != nil {
		return nil, policyError
	}
	run := goInImage{stepContext: stepContext, tree: tree, block: block, temporary: temporary, caches: caches}
	return unit_key.Open(tree, run.run, policy)
}

// keyTree keys every package with tests of tree under the floor none, through its keyer (openKeyer), which it answers
// too: the tools are the image, by its manifest's digest; the gate inputs are the step's recipe, commit's own
// (gateInputsOf). A package the key refuses is answered with why, unkeyed, and runs; an error is one no package can be
// keyed past.
func keyTree(
	stepContext *steward.Context,
	commit string,
	history string,
	tree string,
	block string,
	temporary string,
	caches runnerCaches,
) (*unit_key.Keyer, map[string]keyedPackage, []string, error) {
	if stepContext.BaseCommit() == nil {
		return nil, nil, nil, fmt.Errorf("%s is unset, so the base's policy can't be read", steward.VariableBaseCommit)
	}
	change := gate.Change{Base: *stepContext.BaseCommit(), Candidate: commit, Repository: history}
	image, imageError := imageOf(block)
	if imageError != nil {
		return nil, nil, nil, imageError
	}
	inputs, inputsError := gateInputsOf(change, keyedScripts)
	if inputsError != nil {
		return nil, nil, nil, inputsError
	}
	keyer, openError := openKeyer(stepContext, commit, history, tree, block, temporary, caches)
	if openError != nil {
		return nil, nil, nil, openError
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
		keys[importPath] = keyedPackage{key: result.Key, directory: "./" + directory, held: result.Held}
	}
	return keyer, keys, unkeyed, nil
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

// policyOf is the policy a key holds: the base's executors.txt, compiler map and product order, read from the history
// only to widen the key (gate.ReadPolicyAt), and the tree's own, read from the copy, so a change adds reads to its key
// and never hides one the base declared. A file the base doesn't hold declares nothing, so a change that adds it
// is keyed by its own. A tree with a product test that doesn't hold its own compiler map or product order is one
// unit_key.Open refuses.
func policyOf(change gate.Change, tree string) (unit_key.Policy, error) {
	policy := unit_key.Policy{}
	for _, file := range []struct {
		path      string
		base      *[]byte
		candidate *[]byte
	}{
		{reads_lines.ExecutorsPath, &policy.BaseExecutors, &policy.CandidateExecutors},
		{compiler_census.MapPath, &policy.BaseCompilerMap, &policy.CandidateCompilerMap},
		{unit_key.ProductOrderPath, &policy.BaseProductOrder, &policy.CandidateProductOrder},
	} {
		content, _, baseError := gate.ReadPolicyAt(change, change.Base, file.path, contentOf)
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

// contentOf is a policy file's content as it is, for gate.ReadPolicyAt.
func contentOf(content []byte) ([]byte, error) {
	return content, nil
}

// gateInputsOf is the step's recipe as a key's gate inputs hold it, the sha256 of its canonical JSON: verdictScheme,
// the scripts its packages' passes are made by (keyedScripts), the variables they run with but its temporary
// directories, which name the run's scratch, and the skip census's rows the judged commit holds, by which its skips are
// held (censusSkips), null where it holds none, and what judges a run besides, steward's own code and the script its
// tests run under among it, by its git objects (wholeRunObjects).
func gateInputsOf(change gate.Change, scripts suiteScripts) (string, error) {
	census, held, censusError := gate.ReadPolicy(change, SkipCensusPath, contentOf)
	if censusError != nil {
		return "", censusError
	}
	wholeRun, wholeRunError := wholeRunObjects(change)
	if wholeRunError != nil {
		return "", wholeRunError
	}
	variables := suiteVariables("")
	delete(variables, "TMPDIR")
	delete(variables, "GOTMPDIR")
	recipe := struct {
		Scheme    string            `json:"scheme"`
		Scripts   suiteScripts      `json:"scripts"`
		Variables map[string]string `json:"variables"`
		Census    *string           `json:"census"`
		WholeRun  map[string]string `json:"wholeRun"`
	}{Scheme: verdictScheme, Scripts: scripts, Variables: variables, WholeRun: wholeRun}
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

// wholeRunObjects are the files whose change runs every test (whole_run_paths), each by its git object at the commit
// the run judges, without those under a listed folder that judge nothing. It is the judged commit's and never the
// base's, so a merge that changes steward writes its passes under keys that hold the steward that made them, and the
// merge behind it finds them. That lets no change pass itself: Loom reads the list from landed main and gives a merge
// that changes any of it nothing to reuse.
func wholeRunObjects(change gate.Change) (map[string]string, error) {
	content, held, readError := gate.ReadPolicy(change, whole_run_paths.ListPath, contentOf)
	if readError != nil {
		return nil, readError
	}
	if !held {
		return nil, fmt.Errorf("%s holds no %s, so nothing says what a pass is judged by", change.Candidate,
			whole_run_paths.ListPath)
	}
	list, listError := whole_run_paths.Listed(content)
	if listError != nil {
		return nil, listError
	}
	return whole_run_paths.Objects(change.Git(), change.Candidate, list)
}

// reusableOf are the packages of keys whose pass shared holds and can be trusted, sorted by import path, with a line
// said for each pass that is there and can't be: one that doesn't read (readPass), one recorded under another key or
// for another package, one of a package a product input the floor can't read holds from reuse (keyedPackage's held),
// and one whose commit isn't one of landings. A package with no pass under its key says nothing, and runs.
func reusableOf(
	keys map[string]keyedPackage,
	shared string,
	landings mainLandings,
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
		case len(keyed.held) > 0:
			said = append(said, fmt.Sprintf("%s runs: at %d sites its tests give a product inputs the floor can't "+
				"read, so its key may not hold what the product is built from, and it reuses no pass until a whole "+
				"traced run of it reads nothing outside its key; the first is %s", importPath, len(keyed.held),
				keyed.held[0]))
			continue
		}
		if !landings.landed[pass.Commit] {
			said = append(said, fmt.Sprintf("%s runs: its pass is from %s, which isn't on the list of main's "+
				"landings, which goes back from %s to %s", importPath, pass.Commit, landings.tip, landings.oldest))
			continue
		}
		reused = append(reused, reusedPackage{importPath: importPath, directory: keyed.directory, pass: pass})
	}
	return reused, said
}

// laidPasses counts the packages of keys with a pass laid under their key in shared, whether or not it reads.
func laidPasses(keys map[string]keyedPackage, shared string) int {
	laid := 0
	for _, keyed := range keys {
		if _, statError := os.Lstat(filepath.Join(shared, keyed.key+passSuffix)); statError == nil {
			laid++
		}
	}
	return laid
}

// sayLaid says, for a run that compares, each package a merge would have reused the pass of, with the commit the pass
// was recorded at and the seconds the package took here, and for each other package with a pass laid, why a merge would
// have run it all the same. Which is which is reusableOf's to say, asked as a merge asks it, so what is said here can't
// come apart from what a merge does; without a list of main's landings it says once that it can't tell. The seconds are
// work a merge would save, never time off the merge, since packages run side by side: added up they say how much less a
// machine would do, and not how much sooner it would end.
func sayLaid(stepContext *steward.Context, plan verdictPlan, events *suiteEvents) {
	if plan.compared == "" {
		return
	}
	if plan.unlisted != nil {
		verdictsSaid(stepContext, "which of the passes laid a merge would reuse can't be said, since none can be told "+
			"to have landed on main: %v", plan.unlisted)
		return
	}
	reusable, said := reusableOf(plan.keys, plan.compared, plan.landings)
	for _, each := range reusable {
		saves := "it didn't end here"
		if took, ended := events.tookPackages[each.importPath]; ended {
			saves = fmt.Sprintf("%.1f s of work, not of the merge's time", took.Seconds())
		}
		verdictsSaid(stepContext, "%s has a pass laid, recorded at %s, that a merge would reuse: %s", each.importPath,
			each.pass.Commit, saves)
	}
	for _, line := range said {
		verdictsSaid(stepContext, "in a merge, %s", line)
	}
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

// sayContradicted says what the comparison of a run that reused nothing found (contradictedPasses): for each package
// that failed fresh under a key the shared view holds a pass for, a Finding as soon as again has run it once more
// (findContradicted), said on the step's output too, since a finding is in the report alone; a line there for each
// doubt, first, since no second run settles one; and how many it found, a run cut off among them.
func sayContradicted(
	stepContext *steward.Context,
	plan verdictPlan,
	events *suiteEvents,
	again func(pass verdictPass) (secondRun, error),
) error {
	contradicted, said, failed := contradictedPasses(plan, events)
	for _, line := range said {
		verdictsSaid(stepContext, "%s", line)
	}
	counts := map[string]int{}
	findError := findContradicted(contradicted, len(plan.keys), again, func(finding report.Finding) error {
		counts[finding.Rule]++
		verdictsSaid(stepContext, "contradicted, %s: %s", finding.Rule, finding.Message)
		return stepContext.Finding(finding)
	})
	verdictsSaid(stepContext, "%d of the %d keyed packages that failed hold a pass under their key in the shared "+
		"view: %d %s, %d %s, %d %s", len(contradicted), failed, counts[KeyTooNarrowRule], KeyTooNarrowRule,
		counts[FlakyPackageRule], FlakyPackageRule, counts[UnansweredPackageRule], UnansweredPackageRule)
	return findError
}

// contradictedPasses are the passes a run that reused nothing contradicts, sorted by package: for each keyed package
// that failed fresh, the pass under its key in the shared view plan compares with, read whole (readPass) and naming
// that key and that package. A pass there that can't be read or names another key or package is a line said, since a
// doubt is never a Finding. A package failed fresh when one of its tests failed or it failed outside any test, in its
// build or its process; one the skip census alone failed ran every test green. It answers the passes, the lines said
// and how many keyed packages failed.
func contradictedPasses(plan verdictPlan, events *suiteEvents) ([]verdictPass, []string, int) {
	contradicted := []verdictPass{}
	said := []string{}
	failed := failedKeyed(plan, events)
	for _, importPath := range failed {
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
		contradicted = append(contradicted, pass)
	}
	return contradicted, said, len(failed)
}

// failedKeyed are the keyed packages that failed fresh, sorted by import path: one of a package's tests failed, or it
// failed outside any test.
func failedKeyed(plan verdictPlan, events *suiteEvents) []string {
	failed := map[string]bool{}
	for _, failure := range events.failures {
		if _, isKeyed := plan.keys[failure.packagePath]; isKeyed {
			failed[failure.packagePath] = true
		}
	}
	return slices.Sorted(maps.Keys(failed))
}

// sayFailedKeys says the key each keyed package that failed fresh failed under, whether or not a pass is kept there. A
// pass is recorded by its key alone, and this step makes a key no other command does, since it holds the image and the
// step's recipe, so without it no one can find the pass a failure bears on, or plant one to see the comparison catch
// it.
func sayFailedKeys(stepContext *steward.Context, plan verdictPlan, events *suiteEvents) {
	for _, importPath := range failedKeyed(plan, events) {
		verdictsSaid(stepContext, "%s failed under the key %s", importPath, plan.keys[importPath].key)
	}
}

// writePasses writes each pass of a fill's or an Integrate's run (passesOf) into plan's layer. An Integrate writes all
// or nothing: one that didn't pass whole (passedWhole) writes no pass at all, since it doesn't land, and the runner
// promotes an Integrate's layer only for the merge it judged. A Warm or a ReleaseCandidate writes the pass of each
// package that passed whole though others didn't, since main's tip is what it is whatever its fill found. Each pass
// that can't be written is said on the step's output and changes no verdict, since a package with no pass runs on the
// next merge.
func writePasses(stepContext *steward.Context, plan verdictPlan, events *suiteEvents) {
	if stepContext.RunReason() == report.RunReasonIntegrate && !passedWhole(events) {
		verdictsSaid(stepContext, "this Integrate didn't pass whole, so no pass is written to the layer %s", plan.layer)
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
		written, plan.layer, stepContext.RunReason(), plan.commit, len(plan.keys))
}

// passedWhole is whether the suite's run passed whole: no test failed, no package ended `FAIL`, and the census failed
// no skip, the last of which ends the step Failed with go test's exit 0.
func passedWhole(events *suiteEvents) bool {
	return events.failed == 0 && events.packagesFailed == 0 && len(events.failingPackages) == 0 &&
		len(events.censusFailing) == 0
}

// passesOf are the passes of a fill's or an Integrate's run, sorted by package: one for each keyed package that passed
// whole, its own pass with go test's `ok` line, no test of it failed and no skip of it the census failed, naming
// plan's commit. A package an Integrate reused never ran, so it ended with no pass here and gets none.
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
// renamed into place, so a reader of the layer never meets half a pass. It makes layer first where it isn't there,
// the job's own at 0700, since a Linux runner makes only go's layer and leaves every other cache to make its own.
func writePass(layer string, pass verdictPass) error {
	encoded, encodeError := json.Marshal(pass)
	if encodeError != nil {
		return encodeError
	}
	if makeError := os.MkdirAll(layer, 0o700); makeError != nil {
		return makeError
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

// planSaid writes one line of Products' about the verdicts cache, what it asks of the run, on its output, opened with
// its name.
func planSaid(stepContext *steward.Context, format string, arguments ...any) {
	// Ignored: a log that can't be written loses only what a person reads.
	fmt.Fprintf(stepContext.StandardOutput, ProductsName+": verdicts: "+format+"\n", arguments...)
}

// verdictsSaid writes one line of Tests' about the verdicts cache, what the run said of it, on its output, opened with
// its name.
func verdictsSaid(stepContext *steward.Context, format string, arguments ...any) {
	// Ignored: a log that can't be written loses only what a person reads.
	fmt.Fprintf(stepContext.StandardOutput, TestsName+": verdicts: "+format+"\n", arguments...)
}
