package plan

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/report"

	"github.com/system-inc/adamic/command/steward/gate"
	"github.com/system-inc/adamic/command/steward/renames"
	"github.com/system-inc/adamic/internal/compiler_census"
	"github.com/system-inc/adamic/internal/reads_lines"
)

// coverageMessage is what coverage's Failure says.
const coverageMessage = "no package and no rule covers these changed paths: give each a package, or a rule in " +
	reads_lines.ExecutorsPath + ", landed first, since the rules are read at the base"

// checkCoverage covers every path the change touches, or names it, so no change lands a file no unit judges:
//
//   - a path the candidate holds is covered by its package there, the package of its directory or the nearest above
//     it (the root's own files only by the root);
//   - a path the change deleted, a rename's old path among them, by its package at the base, since a package that
//     moved left its old paths owned by nobody at the candidate (442 of zero's paths went red for that);
//   - either, failing a package, by a rule of the base's executors.txt, a script step's inputs or an inert ruling,
//     read at the base since a rule is policy the change can't write for itself.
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
	rules, rulesError := executorRulesIn(judged.git, baseTree)
	if rulesError != nil {
		return outcome{}, rulesError
	}
	found := outcome{message: coverageMessage}
	uncovered := map[string]bool{}
	// gone is each base package the candidate doesn't hold, with a count of where its renamed files went.
	gone := map[string]map[string]int{}
	for _, changed := range judged.changes {
		if changed.CandidatePath != "" {
			if _, owned := packageOwner(candidatePackages, changed.CandidatePath); !owned &&
				!covered(rules, changed.CandidatePath) {
				uncovered[changed.CandidatePath] = true
			}
		}
		if !changed.Deleted() {
			continue
		}
		owner, owned := packageOwner(basePackages, changed.BasePath)
		if !owned {
			if !covered(rules, changed.BasePath) {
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
			if successor, successorOwned := packageOwner(candidatePackages, changed.CandidatePath); successorOwned {
				gone[owner][successor]++
			}
		}
	}
	for _, uncoveredPath := range slices.Sorted(maps.Keys(uncovered)) {
		found.reds = append(found.reds, report.Finding{
			File: new(uncoveredPath),
			Rule: "Uncovered",
			Message: "no package owns it at the candidate, or at the base for a path the change deleted, and no " +
				"rule of the base's " + reads_lines.ExecutorsPath + " covers it",
		})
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
func covered(rules []executorRule, changedPath string) bool {
	if changedPath == compiler_census.MapPath {
		return true
	}
	return slices.ContainsFunc(rules, func(rule executorRule) bool { return fnmatch(rule.glob, changedPath) })
}

// packageOwner is the package a path belongs to among packages, package directories relative to the root, as
// reads_lines.NearestPackage finds it from the path's directory.
func packageOwner(packages map[string]bool, owned string) (string, bool) {
	// Ignored: the map answers every directory with no error, so NearestPackage has none to pass on.
	owner, isOwned, _ := reads_lines.NearestPackage(path.Dir(owned), func(directory string) (bool, error) {
		return packages[directory], nil
	})
	return owner, isOwned
}

// executorRule is one executor rule of an executors.txt: the step that reads the paths it matches, and its glob.
type executorRule struct {
	executor string
	glob     string
}

// executorRulesIn are the executor rules of the executors.txt a tree's entries hold, none when they hold none: each
// line run.py's executorMap reads as a rule, its first two words, but the reads lines and the a-check exemptions,
// which name .a files that aren't Adamic programs and cover nothing.
func executorRulesIn(git renames.Git, entries []treeEntry) ([]executorRule, error) {
	content, readError := executorsIn(git, entries)
	if readError != nil {
		return nil, readError
	}
	var rules []executorRule
	for line := range strings.Lines(string(content)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") || fields[0] == "mode" ||
			reads_lines.IsReadsLine(line) || fields[0] == "a-check-exempt" {
			continue
		}
		rules = append(rules, executorRule{executor: fields[0], glob: fields[1]})
	}
	return rules, nil
}

// executorsIn is the executors.txt a tree's entries hold, nil when they hold none.
func executorsIn(git renames.Git, entries []treeEntry) ([]byte, error) {
	index := slices.IndexFunc(entries, func(entry treeEntry) bool {
		return entry.path == reads_lines.ExecutorsPath && entry.isBlob()
	})
	if index < 0 {
		return nil, nil
	}
	contents, readError := gate.ReadBlobs(git, []string{entries[index].object})
	if readError != nil {
		return nil, readError
	}
	return contents[entries[index].object], nil
}
