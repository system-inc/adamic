package receipts

import (
	"cmp"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
)

// A Job is what a run is judged beside: its tree and everything in the job that could have shown a run something the
// tree doesn't hold.
type Job struct {
	// Root is where the tree lay, and Table what git says it held.
	Root  string
	Table *Table
	// Untracked are the paths of the tree git didn't hold, as the job started and as it ended, a folder by its files.
	Untracked []string
	// Wrote are every path the job's recordings say was written, by the program that did.
	Wrote map[string]string
	// Machine are the folders outside the tree the key and the machine's match answer for: the Go toolchain, the module
	// cache, the kernel's own, and the system's where an image is named.
	Machine []string
	// Temporary are the temporary folders, which a run may find there and may not list.
	Temporary []string
	// Cache is the build cache, and Products the declared inputs of each product in it, by key.
	Cache    string
	Products Products
	// GoCache is go's build cache, which a test that builds reads.
	GoCache string

	// strangers are the names in each folder git doesn't hold, written are the tracked paths something wrote, and
	// writtenBelow the folders above them.
	strangers    map[string][]string
	written      map[string]bool
	writtenBelow map[string]bool
}

// Judge is what run asked of job's tree, and every rule that gives it no receipt, none when it gets one. Each look is
// held to what the table answers at the run's own tree, so a receipt never answers for something the run didn't see.
// Every receipt asks what each .gitattributes holds, since they decide which bytes git writes for a file it holds.
func (job *Job) Judge(run *Run) (Questions, []Refusal) {
	job.ready()
	judged := &judging{job, run, Questions{}, map[Rule]*Refusal{}, map[string]bool{}}
	for name := range job.Table.entries {
		if path.Base(name) == ".gitattributes" {
			judged.asks(QuestionContent, name, "")
		}
	}
	if run.Moved != "" {
		judged.refuse(RuleMoved, run.Moved, "")
	}
	for _, name := range slices.Sorted(maps.Keys(run.wrote)) {
		if job.isUntold(name) {
			judged.refuse(RuleThroughProcess, name, run.wrote[name])
			continue
		}
		// What a run finds at a path it wrote is its own, so nothing asks what was there before.
		if relative, isTree := job.landing(name); isTree && job.Table.Kind(relative) != EntryNothing {
			judged.refuse(RuleWroteTracked, relative, run.wrote[name])
		}
	}
	looks := slices.SortedFunc(maps.Keys(run.sights), func(one lookAt, other lookAt) int {
		return cmp.Or(strings.Compare(one.Path, other.Path), cmp.Compare(btoi(one.Itself), btoi(other.Itself)))
	})
	for _, look := range looks {
		judged.look(look, run.sights[look])
	}
	refusals := []Refusal{}
	for _, rule := range slices.Sorted(maps.Keys(judged.refusals)) {
		refusals = append(refusals, *judged.refusals[rule])
	}
	return judged.questions, refusals
}

// ready makes what every run of the job is judged by, once: the untracked names of each folder, and the tracked paths
// something wrote, each with the folders above it.
func (job *Job) ready() {
	if job.strangers != nil {
		return
	}
	job.strangers, job.written, job.writtenBelow = map[string][]string{}, map[string]bool{}, map[string]bool{}
	strange := func(relative string) {
		for at := relative; at != "."; at = path.Dir(at) {
			if job.Table.Kind(at) == EntryNothing {
				job.strangers[path.Dir(at)] = append(job.strangers[path.Dir(at)], at)
			}
		}
	}
	for _, relative := range job.Untracked {
		strange(path.Clean(relative))
	}
	for name := range job.Wrote {
		if job.isUntold(name) {
			// Which file it was isn't told, so it may have been any of them.
			job.written["."] = true
			continue
		}
		relative, isTree := job.landing(name)
		if !isTree {
			continue
		}
		if job.Table.Kind(relative) == EntryNothing {
			strange(relative)
			continue
		}
		job.written[relative] = true
		for at := relative; at != "."; {
			at = path.Dir(at)
			job.writtenBelow[at] = true
		}
	}
}

// landing is the path of the tree a write to name lands at, through the links the tree holds on the way, and whether it
// is one: a path outside the tree isn't, nor a repository's own.
func (job *Job) landing(name string) (string, bool) {
	relative, isInside := within(name, job.Root)
	if !isInside || job.isRepositorys(relative) {
		return "", false
	}
	landed := job.Table.Land(relative, false)
	return landed.at, landed.outside == ""
}

// isUntold says nothing tells which file a write to name reached: it went by way of a link in /proc, which a link of
// the tree may have led to.
func (job *Job) isUntold(name string) bool {
	if relative, isInside := within(name, job.Root); isInside {
		return isThroughProcess(job.Table.Land(relative, false).outside, true)
	}
	return isThroughProcess(name, true)
}

// isWritten says something in the job wrote relative, or put something else in place of a folder it lies in, as moving
// one over it does.
func (job *Job) isWritten(relative string) bool {
	for at := relative; at != "."; at = path.Dir(at) {
		if job.written[at] {
			return true
		}
	}
	return job.written["."]
}

// isStrange says the job held something at relative that git doesn't, and that run didn't make.
func (job *Job) isStrange(run *Run, relative string) bool {
	return !run.isOwn(path.Join(job.Root, relative)) && slices.Contains(job.strangers[path.Dir(relative)], relative)
}

// LinkAt is what the link at name holds, and whether one is there: as the table has it for a path of the tree git
// holds, and as the disk does now for any other.
func (job *Job) LinkAt(name string) (string, bool) {
	if relative, isInside := within(name, job.Root); isInside {
		landed := job.Table.Land(relative, false)
		if landed.outside == "" && job.Table.Kind(landed.at) != EntryNothing {
			text, isLink := job.Table.links[landed.at]
			return text, isLink
		}
	}
	text, readError := os.Readlink(name)
	return text, readError == nil
}

// isRepositorys says relative is a repository's own, its .git or below it.
func (job *Job) isRepositorys(relative string) bool {
	return slices.Contains(strings.Split(relative, "/"), ".git")
}

// within is name's path from root, and whether it is root or below it.
func within(name string, root string) (string, bool) {
	if name == root {
		return ".", true
	}
	relative, isInside := strings.CutPrefix(name, strings.TrimSuffix(root, "/")+"/")
	return relative, isInside && relative != ""
}

func underAny(name string, places []string) bool {
	return slices.ContainsFunc(places, func(place string) bool {
		_, isInside := within(name, place)
		return isInside
	})
}
