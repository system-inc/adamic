package darwin

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// The census door's darwin pieces, run outside a verify by the fast-check commands (go/command/steward), as run.py's
// `--list-units --fast-check` asked whether the darwin vet's inputs are met and its `--fast-check-darwin-vet` ran the
// vet. Each runs go through a GoList the caller hands it, the machine's go there and a stand-in in a test, always in
// the door's flavor: no module proxy (offlineVariables), so a change's go.mod never has the census fetch anything.

// doorVariables are the build the door lists and vets the darwin closure in: the darwin vet's, with no module fetched.
var doorVariables = append(slices.Clone(vetVariables), offlineVariables...)

// FastCheckVet is the door's darwin vet, the DarwinVet step's offline flavor run on the checkout at root, which must
// be checked out at commit, since go vet reads its files: go vet -json of the darwin build over vetPatterns, read as
// the step reads it (readVet). problems are the diagnostics it reported in a package, each a line as the step's
// Failure says it (report.FailureLines' bounds), none when the vet passed. Anything that judged nothing is an error,
// never a problem: a checkout at another commit, packages that can't be listed, a go that can't be run, and a vet that
// failed with no diagnostic, such as on a module this machine's cache doesn't hold.
func FastCheckVet(root string, commit string, list GoList) (problems []string, vetError error) {
	git := gate.Change{Repository: root}.Git()
	if _, checkoutError := checkedOutAt(git, root, commit); checkoutError != nil {
		return nil, checkoutError
	}
	patterns, patternsError := vetPatterns(root, git)
	if patternsError != nil {
		return nil, fmt.Errorf("the darwin vet's packages can't be listed, so nothing was vetted: %w", patternsError)
	}
	words := strings.Join(doorVariables, " ")
	standardOutput, exitCode, said, runError := list(
		append([]string{"vet", "-json"}, patterns...),
		toolVariables(doorVariables),
	)
	if runError != nil {
		return nil, fmt.Errorf("go vet of the darwin build (%s) didn't run: %w", words, runError)
	}
	diagnostics, unjudged := readVet(standardOutput+said, exitCode, words)
	if unjudged != "" {
		return nil, errors.New(unjudged)
	}
	roots := gate.Roots(root)
	for _, diagnostic := range diagnostics {
		problems = append(problems, diagnosticLine(diagnostic, roots))
	}
	return report.FailureLines(problems), nil
}

// VetInputsMet says whether the change meets the door's darwin vet's inputs, as run.py's darwinVetMeets read
// darwinVetInputs, so the census runs the vet (FastCheckVet) only for a change that can move its answer: a path the
// change touches, at the base or at the candidate, at or below a directory the darwin build's closure of vetPatterns
// names (go list -deps -test in doorVariables, a directory at or inside a submodule named by the submodule), a
// darwin-only file (darwinOnlyFiles), or a root module file (moduleFiles). The checkout at root is the candidate's,
// since go list reads its files. A closure that can't be listed meets every change, as run.py keyed the vet on the
// whole tree then, so a listing's failure never waives the vet.
func VetInputsMet(root string, change gate.Change, changes []gate.ChangedPath, list GoList) bool {
	directories, files, inputsError := doorVetInputs(root, change, list)
	if inputsError != nil {
		return true
	}
	for _, changed := range changes {
		for _, touched := range []string{changed.BasePath, changed.CandidatePath} {
			if touched == "" {
				continue
			}
			if slices.Contains(files, touched) || slices.Contains(moduleFiles, touched) {
				return true
			}
			for _, directory := range directories {
				if directory == "." || touched == directory || strings.HasPrefix(touched, directory+"/") {
					return true
				}
			}
		}
	}
	return false
}

// doorVetInputs are the directories the darwin build's closure of vetPatterns names inside root, each at or inside a
// submodule named by the submodule's path, since the change names a submodule by its gitlink and never by a file
// below it; and the darwin-only files. An error is a closure that can't be listed, or one that names nothing inside
// root, since the leg's own packages are in the tree.
func doorVetInputs(
	root string,
	change gate.Change,
	list GoList,
) (directories []string, files []string, inputsError error) {
	git := gate.Change{Repository: root}.Git()
	patterns, patternsError := vetPatterns(root, git)
	if patternsError != nil {
		return nil, nil, patternsError
	}
	arguments := append([]string{"list", "-deps", "-test", "-f", "{{.Dir}}"}, patterns...)
	words := strings.Join(doorVariables, " ") + " go " + strings.Join(arguments, " ")
	listed, exitCode, goSaid, runError := list(arguments, toolVariables(doorVariables))
	if runError != nil {
		return nil, nil, fmt.Errorf("%s didn't run in %s: %w", words, root, runError)
	}
	if exitCode != 0 {
		return nil, nil, fmt.Errorf("%s failed in %s, exit %d: %s", words, root, exitCode, firstLines(goSaid))
	}
	inside, insideError := directoriesInside(root, listed)
	if insideError != nil {
		return nil, nil, insideError
	}
	if len(inside) == 0 {
		return nil, nil, fmt.Errorf("%s named no directory inside %s: %s", words, root, firstLines(goSaid))
	}
	entries, entriesError := commitEntries(change.Git(), change.Candidate)
	if entriesError != nil {
		return nil, nil, entriesError
	}
	var links []string
	for _, entry := range entries {
		if entry.kind == "commit" {
			links = append(links, entry.path)
		}
	}
	slices.Sort(links)
	for _, directory := range inside {
		if link, held := gitlinkHolding(links, directory); held {
			directory = link
		}
		if !slices.Contains(directories, directory) {
			directories = append(directories, directory)
		}
	}
	files, filesError := darwinOnlyFiles(git)
	if filesError != nil {
		return nil, nil, fmt.Errorf("the darwin-only files can't be listed: %w", filesError)
	}
	return directories, files, nil
}
