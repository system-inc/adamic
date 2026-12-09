package plan

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/command/steward/gate"
	"github.com/system-inc/adamic/command/steward/gate/executors"
	"github.com/system-inc/adamic/command/steward/renames"
	"github.com/system-inc/adamic/internal/compiler_census"
	"github.com/system-inc/adamic/internal/reads_lines"
)

// coverageMessage is what coverage's Failure says.
const coverageMessage = "no package and no rule covers these changed paths: give each a package, or a rule in " +
	reads_lines.ExecutorsPath + ", landed first, since the rules are read at the base"

// checkCoverage covers every path the change touches, or names it, so no change lands a file no unit judges:
//
//   - a path the candidate holds is covered by its package there: the package of its directory, else one that
//     embeds it (embeddedIn), else the nearest above it (the root's own files only by the root, and the root's
//     embedded files by the root too, as run.py's packageOwner has it);
//   - a path the change deleted, a rename's old path among them, by its package at the base, since a package that
//     moved left its old paths owned by nobody at the candidate (442 of zero's paths went red for that);
//   - either, failing a package, by a rule of the base's executors.txt, a script step's inputs or an inert ruling,
//     read at the base since a rule is policy the change can't write for itself.
//
// Each path none of those covers is a red, or a note when the base's executors.txt says `mode report`, which records
// uncovered paths without failing; `mode enforce`, or no mode line, makes them red. The mode is read at the base too,
// so a change that turns reporting on is still judged by the base's enforcing.
//
// The compiler map is covered by every package it names, which the planner reruns when it changes, as run.py's
// unownedPaths has it. A package the base held that the candidate doesn't, whose deleted paths it owned, is a note:
// moved, naming where most of its renamed files went, or deleted. Build and the packages that imported it judge what
// is left, so it fails nothing.
func checkCoverage(judged judged) (outcome, error) {
	candidateTree, candidateTreeError := treeAt(judged.git, judged.candidate)
	if candidateTreeError != nil {
		return outcome{}, candidateTreeError
	}
	baseTree, baseTreeError := treeAt(judged.git, judged.base)
	if baseTreeError != nil {
		return outcome{}, baseTreeError
	}
	candidatePackages, candidateError := packagesIn(judged.git, candidateTree)
	if candidateError != nil {
		return outcome{}, fmt.Errorf("listing the candidate's packages: %w", candidateError)
	}
	basePackages, baseError := packagesIn(judged.git, baseTree)
	if baseError != nil {
		return outcome{}, fmt.Errorf("listing the base's packages: %w", baseError)
	}
	candidateEmbedded, candidateEmbeddedError := embeddedIn(
		judged.git,
		judged.candidate,
		candidateTree,
		candidatePackages,
	)
	if candidateEmbeddedError != nil {
		return outcome{}, fmt.Errorf("listing the files the candidate's packages embed: %w", candidateEmbeddedError)
	}
	baseEmbedded, baseEmbeddedError := embeddedIn(judged.git, judged.base, baseTree, basePackages)
	if baseEmbeddedError != nil {
		return outcome{}, fmt.Errorf("listing the files the base's packages embed: %w", baseEmbeddedError)
	}
	policy, policyError := executorPolicyIn(judged.git, baseTree)
	if policyError != nil {
		return outcome{}, policyError
	}
	found := outcome{message: coverageMessage}
	uncovered := map[string]bool{}
	// gone is each base package the candidate doesn't hold, with a count of where its renamed files went.
	gone := map[string]map[string]int{}
	for _, changed := range judged.changes {
		if changed.CandidatePath != "" {
			if _, owned := packageOwner(candidatePackages, candidateEmbedded, changed.CandidatePath); !owned &&
				!covered(policy, changed.CandidatePath) {
				uncovered[changed.CandidatePath] = true
			}
		}
		if !changed.Deleted() {
			continue
		}
		owner, owned := packageOwner(basePackages, baseEmbedded, changed.BasePath)
		if !owned {
			if !covered(policy, changed.BasePath) {
				uncovered[changed.BasePath] = true
			}
			continue
		}
		if candidatePackages[owner] {
			continue
		}
		if gone[owner] == nil {
			gone[owner] = map[string]int{}
		}
		if changed.Status == gate.StatusRenamed {
			successor, successorOwned := packageOwner(candidatePackages, candidateEmbedded, changed.CandidatePath)
			if successorOwned {
				gone[owner][successor]++
			}
		}
	}
	for _, uncoveredPath := range slices.Sorted(maps.Keys(uncovered)) {
		finding := report.Finding{
			File: new(uncoveredPath),
			Rule: "Uncovered",
			Message: "no package owns it at the candidate, or at the base for a path the change deleted, and no " +
				"rule of the base's " + reads_lines.ExecutorsPath + " covers it",
		}
		if !policy.Enforced() {
			finding.Message += "; the base's `mode report` records it without failing"
			found.notes = append(found.notes, finding)
			continue
		}
		found.reds = append(found.reds, finding)
	}
	for _, directory := range slices.Sorted(maps.Keys(gone)) {
		note := report.Finding{File: packageFile(directory)}
		successors := gone[directory]
		if len(successors) == 0 {
			note.Rule = "DeletedPackage"
			note.Message = "deleted package " + directory + ": its deleted paths are covered by it at the base, and " +
				"Build and its importers judge what is left"
			found.notes = append(found.notes, note)
			continue
		}
		// The successor is where most of its renamed files went, the first by name of any tied.
		successor := slices.MaxFunc(slices.Sorted(maps.Keys(successors)), func(first string, second string) int {
			if successors[first] != successors[second] {
				return successors[first] - successors[second]
			}
			return strings.Compare(second, first)
		})
		note.Rule = "MovedPackage"
		note.Message = fmt.Sprintf(
			"package %s moved to %s, where %d of its renamed files went; its deleted paths are covered by it at the "+
				"base",
			directory,
			successor,
			successors[successor],
		)
		found.notes = append(found.notes, note)
	}
	return found, nil
}

// packageFile is a package's directory as a Finding's file, none for the root's own, since a report's path names
// something below the root.
func packageFile(directory string) *string {
	if directory == "." {
		return nil
	}
	return new(directory)
}

// covered says a path is the compiler map, or a rule's glob matches it.
func covered(policy executors.Policy, changedPath string) bool {
	return changedPath == compiler_census.MapPath || policy.FirstExecutor(changedPath) != ""
}

// packageOwner is the package a path belongs to among packages, package directories relative to the root, in
// run.py's packageOwner's order: its own directory's package, else the package embedded names as embedding it, else
// the nearest package above it as reads_lines.NearestPackage finds it from the path's directory.
func packageOwner(packages map[string]bool, embedded map[string]string, owned string) (string, bool) {
	if packages[path.Dir(owned)] {
		return path.Dir(owned), true
	}
	if embedder, isEmbedded := embedded[owned]; isEmbedded {
		return embedder, true
	}
	// Ignored: the map answers every directory with no error, so NearestPackage has none to pass on.
	owner, isOwned, _ := reads_lines.NearestPackage(path.Dir(owned), func(directory string) (bool, error) {
		return packages[directory], nil
	})
	return owner, isOwned
}

// executorPolicyIn is the executor policy of the executors.txt a tree's entries hold, as executors.Parse reads it: its
// executor rules in file order, none when it holds none, and its modes, so coverage is enforced unless a `mode report`
// line says otherwise. A file that says nothing sure is an error, which Plan ends refused, since the gate then has no
// policy to judge by and a change can't fix its base's.
func executorPolicyIn(git renames.Git, entries []treeEntry) (executors.Policy, error) {
	content, readError := executorsIn(git, entries)
	if readError != nil {
		return executors.Policy{}, readError
	}
	return executors.Parse(content)
}

// executorsIn is the executors.txt a tree's entries hold, nil when they hold none, and an error when the tree records
// it as anything but a file, a symbolic link or a submodule say, which holds no policy to read.
func executorsIn(git renames.Git, entries []treeEntry) ([]byte, error) {
	index := slices.IndexFunc(entries, func(entry treeEntry) bool { return entry.path == reads_lines.ExecutorsPath })
	if index < 0 {
		return nil, nil
	}
	if entries[index].mode != "100644" && entries[index].mode != "100755" {
		return nil, fmt.Errorf(
			"the tree records %s with mode %s, not as a file, so it holds no policy to judge by",
			reads_lines.ExecutorsPath,
			entries[index].mode,
		)
	}
	contents, readError := gate.ReadBlobs(git, []string{entries[index].object})
	if readError != nil {
		return nil, readError
	}
	return contents[entries[index].object], nil
}
