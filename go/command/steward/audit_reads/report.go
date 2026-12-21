package audit_reads

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// A Report is an audit's answer: every finding, sorted by unit and file; every lookup outside a key, the under-keys
// census, sorted the same; how many test binary runs it read and how many of their reads of the tree their units' keys
// held; how many reads it counted apart, by place; and its doubts, each a way the trace may hide a finding, said rather
// than guessed.
type Report struct {
	Findings  []Finding
	UnderKeys []Finding
	Runs      int
	Held      int
	Apart     map[Place]int
	Doubts    []string
}

// A Finding is a tracked file a unit's test process read, by its content, that the unit's declared parts don't hold,
// with the process that read it and why the key doesn't hold it. A file a submodule tracks is held as the tree's are,
// by its path, or by the submodule's gitlink, which a reads line can name whole. In the census (Report.UnderKeys) it is
// a path the run looked up that no part of the key holds, nor holds by name.
type Finding struct {
	Unit    string
	File    string
	Process Reader
	Why     string
}

// mostUnplacedSaid is how many reads of unplaced threads a report names one by one before it counts the rest.
const mostUnplacedSaid = 20

// Audit holds trace's reads to keys, by adamic-loom's read check (planner/readcheck.go, #v5qe2nm) and its rulings. Each
// run's unit is the package whose directory it ran in, under the tree's root as the trace spells it (rootOf). A content
// read of a tracked file is held to what the unit's declared parts hold (Held.heldContent) and is otherwise a finding,
// even where the key holds it beyond them or by name alone, so the check fails closed. A lookup is the census's, held
// by any part of the key or a name it holds. A file a submodule tracks is held to the key as the tree's are, and only a
// path no key could name, one a submodule doesn't track, is counted apart. A tracked file a run wrote is a doubt
// (build_cache's refusal of a run that wrote into the tree), and what the run read there after it wrote it is its own
// output. A unit the key refuses has no key to hold a read to, so its runs are a doubt and their reads unread. An error
// is a trace no unit of the tree can be read from: one with no test binary's run, or whose runs name no one root.
func Audit(trace Trace, keys Keys) (Report, error) {
	// A loss is said first: whatever else the trace says, it clears no unit (Adamic Loom's term 1).
	report := Report{Apart: map[Place]int{}, Doubts: append(slices.Clone(trace.Losses), trace.Doubts...)}
	units := keys.Units()
	root, rootError := rootOf(trace.Runs, units)
	if rootError != nil {
		return Report{}, rootError
	}
	found := map[[2]string]Finding{}
	looked := map[[2]string]Finding{}
	heldOf := map[string]Held{}
	refused := map[string]bool{}
	for _, run := range trace.Runs {
		relative, inside := within(run.Directory, root)
		unit, isUnit := units[relative]
		if !inside || !isUnit || path.Base(run.Program) != binaryOf(unit) {
			report.Doubts = append(report.Doubts, fmt.Sprintf(
				"process %d ran %s in %s, which is no unit of the tree at %s, so its reads are read as no unit's",
				run.Pid,
				run.Program,
				run.Directory,
				root,
			))
			continue
		}
		held, known := heldOf[unit]
		if !known && !refused[unit] {
			var heldError error
			if held, heldError = keys.Held(unit); heldError != nil {
				refused[unit] = true
				report.Doubts = append(
					report.Doubts,
					fmt.Sprintf("%s has no key to hold its reads to: %v", unit, heldError),
				)
			}
			heldOf[unit] = held
		}
		if refused[unit] {
			continue
		}
		report.Runs++
		for _, name := range slices.Sorted(maps.Keys(run.Accesses)) {
			access := run.Accesses[name]
			at := placeOf(name, root, keys)
			if at.place != PlaceTree {
				report.Apart[at.place]++
				continue
			}
			if access.Write.Pid != 0 {
				report.Doubts = append(report.Doubts, fmt.Sprintf(
					"process %s of %s wrote %s, a tracked file, so what its run read there isn't the tree keyed",
					access.Write,
					unit,
					at.relative,
				))
				if access.WroteFirst {
					continue
				}
			}
			switch {
			case access.Content.Pid != 0 && held.heldContent(at.relative, at.gitlink) != "":
				report.Held++
			case access.Content.Pid != 0:
				if _, named := found[[2]string{unit, at.relative}]; !named {
					found[[2]string{unit, at.relative}] = Finding{
						Unit:    unit,
						File:    at.relative,
						Process: access.Content,
						Why:     held.whyFinding(at.relative),
					}
				}
			case access.Lookup.Pid == 0:
			case held.heldLookup(at.relative, at.gitlink):
				report.Held++
			default:
				looked[[2]string{unit, at.relative}] = Finding{
					Unit:    unit,
					File:    at.relative,
					Process: access.Lookup,
					Why:     "looked up, and no part of the key holds it",
				}
			}
		}
	}
	report.Findings = sortedFindings(found)
	report.UnderKeys = sortedFindings(looked)
	report.Doubts = append(report.Doubts, unplacedDoubts(trace.Unplaced, root, keys)...)
	for _, line := range trace.Unread {
		report.Doubts = append(report.Doubts, fmt.Sprintf(
			"line %d, of thread %d, isn't one the trace's reader knows, and may hide a read: %q",
			line.Number,
			line.Pid,
			line.Text,
		))
	}
	return report, nil
}

// sortedFindings are findings by unit and file, sorted.
func sortedFindings(findings map[[2]string]Finding) []Finding {
	return slices.SortedFunc(maps.Values(findings), func(first, second Finding) int {
		return cmp.Or(strings.Compare(first.Unit, second.Unit), strings.Compare(first.File, second.File))
	})
}

// unplacedDoubts are the doubts the reads of threads the trace never placed leave: each tracked file, or file of a
// submodule, one read, which some unit may have read outside its key. A read of anything else hides no finding.
func unplacedDoubts(unplaced []UnplacedRead, root string, keys Keys) []string {
	doubts := []string{}
	for _, read := range unplaced {
		at := placeOf(read.Path, root, keys)
		if at.place != PlaceTree {
			continue
		}
		if len(doubts) == mostUnplacedSaid {
			doubts = append(doubts, "and more tracked files read by threads the trace never placed")
			break
		}
		doubts = append(doubts, fmt.Sprintf(
			"thread %d, which the trace never placed under a parent, read %s, so no unit can be told to have read it",
			read.Pid,
			at.relative,
		))
	}
	return doubts
}

// binaryOf is the name go test gives the test binary of the package at importPath: its last element and .test.
func binaryOf(importPath string) string {
	return path.Base(importPath) + testBinarySuffix
}

// rootOf is the tree's root as the trace spells it: the one directory every run's working directory is a unit's
// directory under, the unit whose test binary that run's program is. go test runs each package's binary in the
// package's own directory, so each run names the roots it could be under, and the runs together name one. A run that
// names none is no unit's and is left to Audit to say; runs that agree on none, or on more than one, are an error,
// since a root guessed would class every read against the wrong tree.
func rootOf(runs []TestRun, units map[string]string) (string, error) {
	if len(runs) == 0 {
		return "", errors.New(
			"the trace holds no test binary's run, no exec of a <package>.test, so it holds no unit's reads",
		)
	}
	var agreed map[string]bool
	for _, run := range runs {
		roots := map[string]bool{}
		for directory, unit := range units {
			if path.Base(run.Program) != binaryOf(unit) {
				continue
			}
			if directory == "." {
				roots[run.Directory] = true
			} else if root, under := strings.CutSuffix(run.Directory, "/"+directory); under && root != "" {
				roots[root] = true
			}
		}
		if len(roots) == 0 {
			continue
		}
		if agreed == nil {
			agreed = roots
			continue
		}
		maps.DeleteFunc(agreed, func(root string, _ bool) bool { return !roots[root] })
	}
	switch {
	case agreed == nil:
		return "", fmt.Errorf(
			"none of the trace's %d test binary runs ran a unit of the tree in its directory",
			len(runs),
		)
	case len(agreed) == 0:
		return "", errors.New("the trace's test binary runs agree on no one root for the tree")
	case len(agreed) > 1:
		return "", fmt.Errorf(
			"the trace's test binary runs fit the tree under each of %q",
			slices.Sorted(maps.Keys(agreed)),
		)
	}
	return slices.Collect(maps.Keys(agreed))[0], nil
}
