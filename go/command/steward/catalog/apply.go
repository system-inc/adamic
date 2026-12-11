package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
)

// ApplyName is the CatalogApply step's name, as the report, explain and --step say it.
const ApplyName = "CatalogApply"

// ApplyDescription says what verify's CatalogApply step checks.
const ApplyDescription = "each bug catalog undo patch whose target the change touches still applies at the " +
	"candidate when it applied at the base; runs only when " + steward.VariableBase + " is set and the change " +
	"touches a patch's target"

// ApplyInputs are what CatalogApply reads, for a listing to key it on: the undo patches
// (go/command/steward/catalog/bugs/*.patch) at the candidate, the change's paths, and the files the patches' +++ b/
// lines name, at the candidate and again at the base. The targets are named only inside the patches, so until a listing
// reads them there it keys the step on the whole tree, as run.py's catalog-apply did, and says the base is read beside
// it.
var ApplyInputs = gate.Inputs{
	Packages:  []string{},
	Paths:     []string{"."},
	ReadsBase: true,
	Note: "reads " + patchesGlob + " at the candidate and the files their +++ b/ lines name at the candidate and " +
		"the base; keyed on the whole tree, since the targets are named only inside the patches",
}

// patchTargetLine is a line of a patch that names a file it edits, `+++ b/<path>`, as run.py's catalogPatchTargets
// reads it: the path runs to the first space.
var patchTargetLine = regexp.MustCompile(`^\+\+\+ b/(\S+)`)

// undoPatch is one of the catalog's undo patches at the candidate: its path, its blob, its bytes, and each file it
// edits.
type undoPatch struct {
	path    string
	object  string
	content []byte
	targets []patchTarget
}

// patchTarget is one file an undo patch edits, and the line of the patch that names it, counting from 1.
type patchTarget struct {
	path string
	line uint64
}

// application is whether git applies one patch to one commit, and what git said when it doesn't.
type application struct {
	applies bool
	said    string
}

// Apply is verify's CatalogApply step, run.py's catalog-apply: for each undo patch whose target the change touches,
// at its base path or its candidate path, git apply --check against a scratch index read from the candidate, and
// again against one read from the base. A patch that applies at the base and not at the candidate is staled by the
// change, a red on the patch's line naming the target, since the landing that stales an entry is where refreshing it
// is cheap. One that doesn't apply at the base either was stale already, and is a note that fails nothing. A change
// that touches no target ends Skipped, since it gave the step no work.
//
// Both sides are read from git, never from the checkout, so a file the checkout holds and the candidate doesn't
// can't sway the answer, and the patches are the candidate's for both, as run.py read them. Anything that keeps the
// step from judging (a change it can't read, a git that won't run, a scratch index it can't make) is a refusal, never
// a red.
func Apply(stepContext *steward.Context) error {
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
	patches, patchesError := patchesAt(git, change.Candidate)
	if patchesError != nil {
		return steward.Refuse(
			fmt.Sprintf("the undo patches in %s at %s can't be read: %v", patchesDirectory, change.Candidate,
				patchesError),
		)
	}
	touched := touchedTargets(patches, changes)
	if len(touched) == 0 {
		return steward.Skip("no catalog patch target in this change")
	}
	scratch, scratchError := os.MkdirTemp("", "steward-catalog-apply-")
	if scratchError != nil {
		return steward.Refuse(fmt.Sprintf("no scratch directory for the patches' indexes: %v", scratchError))
	}
	defer removeScratch(stepContext, scratch)
	onCandidate, candidateError := applicationsAt(change, scratch, "candidate", change.Candidate, patches, touched)
	if candidateError != nil {
		return steward.Refuse(fmt.Sprintf("the undo patches can't be checked at the candidate: %v", candidateError))
	}
	onBase, baseError := applicationsAt(change, scratch, "base", change.Base, patches, touched)
	if baseError != nil {
		return steward.Refuse(fmt.Sprintf("the undo patches can't be checked at the base: %v", baseError))
	}
	var lines []string
	staled, alreadyStale := 0, 0
	for _, patch := range patches {
		target, isTouched := touched[patch.path]
		if !isTouched || onCandidate[patch.path].applies {
			continue
		}
		finding := report.Finding{File: new(patch.path), Line: new(target.line)}
		if !onBase[patch.path].applies {
			alreadyStale++
			finding.Rule = "CatalogPatchAlreadyStale"
			finding.Message = fmt.Sprintf(
				"doesn't apply at the base either (git apply: %s), so this change didn't stale it; it fails "+
					"nothing here, and wants a refresh in a landing of its own",
				onBase[patch.path].said,
			)
			if findingError := stepContext.Finding(finding); findingError != nil {
				return findingError
			}
			continue
		}
		staled++
		finding.Rule = "CatalogPatchStaled"
		finding.Message = fmt.Sprintf(
			"applies at the base and not at the candidate, which changes %s (git apply: %s); refresh the patch in "+
				"this landing, and `go/command/steward/catalog/bugs/check.sh <candidate> --entry %s` must say "+
				"applies-and-fails-as-recorded",
			target.path,
			onCandidate[patch.path].said,
			entryNumber(patch.path),
		)
		lines = append(lines, fmt.Sprintf("%s:%d: %s", patch.path, target.line, finding.Message))
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
	}
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(stepContext.StandardOutput, "%s: %d undo patches the change touches, %d staled by it, %d already "+
		"stale at the base\n", ApplyName, len(touched), staled, alreadyStale)
	if staled == 0 {
		return nil
	}
	return stepContext.Fail(report.Failure{
		Message: counted(staled, "undo patch", "undo patches") + " of the bug catalog no longer " +
			verbFor(staled, "applies", "apply") + " with this change, which stops its entry from putting its bug " +
			"back; refresh each in this landing",
		Lines: lines,
		Rerun: new(fmt.Sprintf("%s=%s go run ./go/command/steward verify --step %s", steward.VariableBase, change.Base,
			ApplyName)),
	})
}

// ApplyAsked says the change gives the CatalogApply step work: it touches a target of an undo patch the candidate
// holds, at the target's base path or its candidate path, read as the step reads them (patchesAt, touchedTargets). The
// step ends Skipped when it doesn't, and the units listing leaves the step out. Patches that can't be read are an
// error, never a change with no work.
func ApplyAsked(change gate.Change, changes []gate.ChangedPath) (bool, error) {
	patches, patchesError := patchesAt(change.Git(), change.Candidate)
	if patchesError != nil {
		return false, fmt.Errorf("the undo patches in %s at %s can't be read: %w", patchesDirectory, change.Candidate,
			patchesError)
	}
	return len(touchedTargets(patches, changes)) > 0, nil
}

// patchesAt is every undo patch the commit holds in patchesDirectory, in git's order, which is by name, each with
// the files its +++ b/ lines name.
func patchesAt(git renames.Git, commit string) ([]undoPatch, error) {
	output, listError := git(nil, "ls-tree", "-z", "--full-tree", commit, "--", patchesDirectory+"/")
	if listError != nil {
		return nil, listError
	}
	var patches []undoPatch
	var objects []string
	for entry := range strings.SplitSeq(string(output), "\x00") {
		if entry == "" {
			continue
		}
		// `<mode> <type> <object>\t<path>`
		description, entryPath, found := strings.Cut(entry, "\t")
		words := strings.Fields(description)
		if !found || len(words) != 3 {
			return nil, fmt.Errorf("git ls-tree printed %q, not a tree entry", entry)
		}
		// A symbolic link's blob is its target, which git apply never reads as a patch.
		if words[1] != "blob" || words[0] == "120000" || path.Ext(entryPath) != ".patch" {
			continue
		}
		patches = append(patches, undoPatch{path: entryPath, object: words[2]})
		objects = append(objects, words[2])
	}
	contents, readError := gate.ReadBlobs(git, objects)
	if readError != nil {
		return nil, readError
	}
	for index := range patches {
		content, read := contents[patches[index].object]
		if !read {
			return nil, fmt.Errorf("git cat-file gave no contents for %s", patches[index].path)
		}
		patches[index].content = content
		line := uint64(0)
		for each := range strings.Lines(string(content)) {
			line++
			if fields := patchTargetLine.FindStringSubmatch(each); fields != nil {
				patches[index].targets = append(patches[index].targets, patchTarget{path: fields[1], line: line})
			}
		}
	}
	return patches, nil
}

// touchedTargets is, for each patch one of whose targets the change touches, the first such target, by the patch's
// path. A path is touched when it is a changed path's base path or its candidate path, so a target the change
// deletes or moves away counts as one it edits.
func touchedTargets(patches []undoPatch, changes []gate.ChangedPath) map[string]patchTarget {
	touchedPaths := map[string]bool{}
	for _, changed := range changes {
		touchedPaths[changed.BasePath] = true
		touchedPaths[changed.CandidatePath] = true
	}
	delete(touchedPaths, "")
	touched := map[string]patchTarget{}
	for _, patch := range patches {
		for _, target := range patch.targets {
			if touchedPaths[target.path] {
				touched[patch.path] = target
				break
			}
		}
	}
	return touched
}

// applicationsAt checks each touched patch with git apply --check --cached against a scratch index, named for side,
// that holds commit's tree, so the check reads the commit as git records it and no checkout. A patch git refuses is
// an answer, with what git said; a git that couldn't run, or an index it couldn't read, is an error.
func applicationsAt(
	change gate.Change,
	scratch string,
	side string,
	commit string,
	patches []undoPatch,
	touched map[string]patchTarget,
) (map[string]application, error) {
	indexed := change.Git("GIT_INDEX_FILE=" + filepath.Join(scratch, side+".index"))
	if _, readError := indexed(nil, "read-tree", commit); readError != nil {
		return nil, readError
	}
	applications := map[string]application{}
	for _, patch := range patches {
		if _, isTouched := touched[patch.path]; !isTouched {
			continue
		}
		_, applyError := indexed(patch.content, "apply", "--check", "--cached")
		if applyError == nil {
			applications[patch.path] = application{applies: true}
			continue
		}
		var gitError *renames.GitError
		if !errors.As(applyError, &gitError) || gitError.ExitCode <= 0 {
			return nil, applyError
		}
		said := strings.ReplaceAll(strings.TrimSpace(gitError.StandardError), "\n", "; ")
		if said == "" {
			said = fmt.Sprintf("exit %d with nothing said", gitError.ExitCode)
		}
		applications[patch.path] = application{said: said}
	}
	return applications, nil
}

// removeScratch removes the step's scratch directory and the two indexes it holds, each by its name. One it can't
// remove is said on the step's output, since a scratch index left behind in the temporary directory changes no
// verdict.
func removeScratch(stepContext *steward.Context, scratch string) {
	for _, side := range []string{"candidate", "base"} {
		index := filepath.Join(scratch, side+".index")
		if removeError := os.Remove(index); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			// Ignored: a log that can't be written loses only what a person reads.
			fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch index %s stays: %v\n", ApplyName, index,
				removeError)
		}
	}
	if removeError := os.Remove(scratch); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch directory %s stays: %v\n", ApplyName, scratch,
			removeError)
	}
}

// entryNumber is the catalog entry an undo patch belongs to, the digits its name opens with, which check.sh's
// --entry takes; NN when its name opens with none.
func entryNumber(patchPath string) string {
	name := path.Base(patchPath)
	digits := len(name) - len(strings.TrimLeft(name, "0123456789"))
	if digits == 0 {
		return "NN"
	}
	return name[:digits]
}

// counted is a count with the words that follow it, singular for one.
func counted(count int, one string, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", count, many)
}

// verbFor is the verb that agrees with a count, singular for one.
func verbFor(count int, one string, many string) string {
	if count == 1 {
		return one
	}
	return many
}
