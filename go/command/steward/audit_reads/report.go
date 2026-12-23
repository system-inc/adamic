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

// A Report is an audit's answer: every finding, sorted by unit and file; the units whose runs it held to their keys,
// sorted; how many test binary runs it read and how many of their reads of the tree their units' keys held; how many
// reads it counted apart, by place; and its doubts, each a way the trace may hide a finding or a unit it never saw run,
// said rather than guessed.
type Report struct {
	Findings []Finding
	Units    []string
	Runs     int
	Held     int
	Apart    map[Place]int
	Doubts   []string
	// Machine is each read Apart counts as the kernel's or the system's, by its path.
	Machine []MachineRead
}

// A Finding is a path of the tree a unit's test process reached that the unit's key doesn't hold as it was reached,
// with the process that reached it and why: a tracked file read by content that its declared parts don't hold, a
// tracked file looked up that no part of the key holds by content or by name, or a directory listed that its reads part
// holds as no set. A file a submodule tracks is held as the tree's are, by its path, or by the submodule's gitlink,
// which a reads line can name whole. Its Kind says which of these it is.
type Finding struct {
	Unit    string
	File    string
	Kind    FindingKind
	Process Reader
	Why     string
}

// mostUnplacedSaid is how many reads of unplaced threads a report names one by one before it counts the rest.
const mostUnplacedSaid = 20

// Audit holds trace's reads to keys, by adamic-loom's read check (planner/readcheck.go, #v5qe2nm) and its rulings. Each
// run's unit is the package whose directory it ran in, under the tree's root as the trace spells it (rootOf). A content
// read of a tracked file is held to what the unit's declared parts hold (Held.heldContent) and is otherwise a finding,
// even where the key holds it beyond them or by name alone, so the check fails closed. A lookup of a tracked file is a
// finding unless some part of the key holds it by content or by name, and a listing of a tree directory unless its
// reads part holds the directory as a set (Adamic Loom's M4 and M5 on #dx89306). Each unit the trace holds no run of is
// a doubt, so a trace clears only the units it saw run (M1). A file a submodule tracks is held to the key as the tree's
// are, and only a path no key could name, one a submodule doesn't track, is counted apart. A tracked file a run wrote
// is a doubt (build_cache's refusal of a run that wrote into the tree), and what the run read there after it wrote it
// is its own output. A unit the key refuses has no key to hold a read to, so its runs are a doubt and their reads
// unread. An error is a trace no unit of the tree can be read from: one with no test binary's run, or whose runs name
// no one root.
func Audit(trace Trace, keys Keys) (Report, error) {
	// A loss is said first: whatever else the trace says, it clears no unit (Adamic Loom's term 1).
	report := Report{Apart: map[Place]int{}, Doubts: append(slices.Clone(trace.Losses), trace.Doubts...)}
	units := keys.Units()
	root, rootError := rootOf(trace.Runs, units)
	if rootError != nil {
		return Report{}, rootError
	}
	found := map[[2]string]Finding{}
	ran := map[string]bool{}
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
		ran[unit] = true
		for _, name := range slices.Sorted(maps.Keys(run.Accesses)) {
			access := run.Accesses[name]
			at := placeOf(name, root, keys)
			if at.place != PlaceTree {
				report.Apart[at.place]++
				if read, isMachine := machineReadOf(unit, at.place, name, access); isMachine {
					report.Machine = append(report.Machine, read)
				}
				continue
			}
			reads := access.Reads
			if access.Write.Pid != 0 && !at.directory {
				report.Doubts = append(report.Doubts, fmt.Sprintf(
					"process %s of %s wrote %s, a tracked file, so what its run read there after isn't the tree keyed",
					access.Write,
					unit,
					at.relative,
				))
				reads = access.BeforeWrite
			}
			way, reader, isHeld := judged(held, at, reads, trace.ListingsHeard)
			switch {
			case way == "":
			case isHeld:
				report.Held++
			default:
				if _, named := found[[2]string{unit, at.relative}]; !named {
					found[[2]string{unit, at.relative}] = Finding{
						Unit:    unit,
						File:    at.relative,
						Kind:    held.findingKind(at.relative, way),
						Process: reader,
						Why:     held.whyFinding(at.relative, way),
					}
				}
			}
		}
	}
	// A unit the trace holds no run of read nothing the audit saw, so nothing clears it: a cached result, a build that
	// failed or an exec line lost all look like a unit that ran clean (Adamic Loom's M1 on #dx89306).
	for _, unit := range slices.Sorted(maps.Values(units)) {
		if !ran[unit] && !refused[unit] {
			report.Doubts = append(report.Doubts, fmt.Sprintf(
				"%s has no test binary's run in the trace, so the trace clears nothing of it",
				unit,
			))
		}
	}
	report.Units = slices.Sorted(maps.Keys(ran))
	report.Findings = sortedFindings(found)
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

// judged is how a run reached a path of the tree, the first process that did, and whether the unit's key holds it so:
// a content read held by the declared parts, a listing of a directory held as a set, a lookup held by any part or by
// name. A directory opened, as one or as Go's os.Open opens any path, is held as looked up where the trace says each
// listing (listingsHeard), and as listed where it says none. The way is "" for a path the run only wrote.
func judged(held Held, at placed, reads Reads, listingsHeard bool) (string, Reader, bool) {
	if !at.directory && reads.Content.Pid != 0 {
		return wayContent, reads.Content, held.heldContent(at.relative, at.gitlink) != ""
	}
	opened := reads.Content
	if opened.Pid == 0 {
		opened = reads.Directory
	}
	if at.directory && reads.Listing.Pid != 0 {
		return wayListing, reads.Listing, held.heldListing(at.relative)
	}
	if at.directory && opened.Pid != 0 && !listingsHeard {
		return wayListing, opened, held.heldListing(at.relative)
	}
	for _, reader := range []Reader{reads.Lookup, opened, reads.Listing} {
		if reader.Pid != 0 {
			return wayLookup, reader, held.heldLookup(at.relative, at.gitlink, at.directory)
		}
	}
	return "", Reader{}, false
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
