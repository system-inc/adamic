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

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// Loom's runner may lay a third cache beside Go's and the products', verdicts: the passes main's own fill recorded, a
// file a package, each named by the package's unit key (go/command/steward/unit_key) under the floor none, laid as
// the products are (layeredCacheOf): a shared view main's fill alone promotes into, read-only, and the job's layer.
//
// A Fill runs every package, whatever the shared view holds, since a fill that reused a pass would carry a wrong one
// past the next fill, and writes a pass into the layer for each package that passed whole. A Land or a Proof reads the
// shared view alone and writes nothing: a package whose key here has a pass there, from a fill whose commit is on
// main's first-parent line from the run's base, leaves the run, and the step says each one with the fill it came
// from. Any doubt runs the package: a pass that doesn't read, a key that can't be made, a commit off the line. With no
// verdicts cache laid the step runs exactly as it did without one, the same script with the same arguments.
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

// fullCommit is a commit named whole, 40 lowercase hex digits, as the runner names one.
var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// verdictPass is one pass a fill recorded, the JSON of `<key>.pass`: the key it was recorded under, the package's
// import path, go test's `ok` line for it, and the commit main's fill judged.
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
// packages a Land or a Proof reuses, and on a Fill the layer its passes are written to with the commit they name. Its
// zero value is a run with no verdicts cache, which runs every package and writes nothing.
type verdictPlan struct {
	keys   map[string]keyedPackage
	reused []reusedPackage
	layer  string
	commit string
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
// With one laid, every package with tests is keyed (keyTree); then a Fill writes to the layer and reuses nothing, and
// a Land or a Proof reuses each pass the shared view holds that it can trust (reusableOf). Each doubt is said on the
// step's output and answers less reuse, never a refusal: a run with no reuse is the run without a cache.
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
	keys, unkeyed, keyError := keyTree(stepContext, history, tree, block, temporary, caches)
	if keyError != nil {
		verdictsSaid(stepContext, "every package runs and no pass is written, since the packages' keys can't be "+
			"made: %v", keyError)
		return verdictPlan{}
	}
	for _, refusal := range unkeyed {
		verdictsSaid(stepContext, "%s", refusal)
	}
	if stepContext.Inputs.Event == report.RunEventFill {
		verdictsSaid(stepContext, "a fill runs every package and reuses no pass; %d packages are keyed, each that "+
			"passes whole to be written to the layer %s", len(keys), layer)
		return verdictPlan{keys: keys, layer: layer, commit: commit}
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
		verdictsSaid(stepContext, "%s reuses its pass from main's fill at %s, and leaves the run: %s",
			each.importPath, each.pass.Commit, each.pass.PassLine)
	}
	verdictsSaid(stepContext, "%d of the %d packages keyed reuse a pass from main's fill; every other package runs",
		len(reused), len(keys))
	return verdictPlan{keys: keys, reused: reused}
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

// keyScript runs one go command for the key in the image, as the suite's go runs: handed the tree and the block as $1
// and $2 and the runner's Go cache as $3 and $4 (goCacheScript), the go command's arguments after them. Its first
// line on standard output is `tree <path>`, the tree as go reads it, every link followed, then go's own output alone.
var keyScript = fmt.Sprintf(`exec 3>&1 1>&2
cd -P "$1" || exit %[1]d
. "$2/%[2]s" || exit %[1]d
. go/setup/sandboxed-job.sh || exit %[1]d
%[3]sshift 4
printf 'tree %%s\n' "$PWD" >&3
exec go "$@" >&3 3>&-
`, environmentExit, environmentScript, goCacheScript(3, "keys"))

// goInImage is the runner unit_key reads the tree through: git as unit_key's own runner runs it, and go in the image
// the suite runs in (keyScript), with the suite's variables, so go lists the packages the suite's go test builds.
type goInImage struct {
	stepContext *steward.Context
	tree        string
	block       string
	temporary   string
	caches      runnerCaches
}

// run runs name with arguments in directory, unit_key's Runner. The tree go said it read is written as directory
// throughout what go says: the two are one path on a real run, and a replayed run names the tree it was recorded in.
func (image goInImage) run(directory string, name string, arguments ...string) ([]byte, error) {
	if name != "go" {
		return closure.RunCommand(directory, name, arguments...)
	}
	resolved, resolveError := filepath.EvalSymlinks(image.tree)
	if resolveError != nil {
		return nil, resolveError
	}
	if directory != resolved {
		return nil, fmt.Errorf("go was asked to run in %s, and the key runs it in the tree %s alone", directory,
			resolved)
	}
	var output bytes.Buffer
	ran, runError := image.stepContext.RunTool(steward.Tool{
		Name: "bash",
		Arguments: slices.Concat([]string{"-c", keyScript, "adamic-tests-keys", image.tree, image.block},
			image.caches.goCacheArguments(), arguments),
		Variables: suiteVariables(image.temporary),
		// As the suite runs: sandboxed-job.sh's caches go under `TMPDIR`, inside the step's scratch.
		Unset:          []string{jobScratchVariable},
		StandardOutput: &output,
	})
	command := "go " + strings.Join(arguments, " ")
	if runError != nil {
		return nil, fmt.Errorf("bash couldn't run %s in the image: %w", command, runError)
	}
	if ran.ExitCode != 0 {
		return nil, fmt.Errorf("%s exited %d in the image: %s", command, ran.ExitCode, lastLine(ran.Lines()))
	}
	first, said, _ := strings.Cut(output.String(), "\n")
	read, isTree := strings.CutPrefix(first, "tree ")
	if !isTree || read == "" {
		return nil, fmt.Errorf("%s ran in the image and didn't say the tree it read", command)
	}
	return []byte(strings.ReplaceAll(said, read, directory)), nil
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

// writePasses writes each pass of a fill's run (passesOf) into plan's layer. Each pass that can't be written is said
// on the step's output and changes no verdict, since a package with no pass runs on the next merge.
func writePasses(stepContext *steward.Context, plan verdictPlan, events *suiteEvents) {
	written := 0
	for _, pass := range passesOf(plan, events) {
		if writeError := writePass(plan.layer, pass); writeError != nil {
			verdictsSaid(stepContext, "%s's pass can't be written to the layer: %v", pass.Package, writeError)
			continue
		}
		written++
	}
	verdictsSaid(stepContext, "%d passes written to the layer %s for main's fill at %s, of %d packages keyed",
		written, plan.layer, plan.commit, len(plan.keys))
}

// passesOf are the passes of a fill's run, sorted by package: one for each keyed package that passed whole, its own
// pass with go test's `ok` line, no test of it failed and no skip of it the census failed, naming plan's commit.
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
