package receipts

import (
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

	// strangers are the names in each folder git doesn't hold, written are the tracked paths something wrote, and
	// writtenBelow the folders above them.
	strangers    map[string][]string
	written      map[string]bool
	writtenBelow map[string]bool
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
		relative, isInside := within(name, job.Root)
		if !isInside || job.isRepositorys(relative) {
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

// isRepositorys says relative is a repository's own, its .git or below it.
func (job *Job) isRepositorys(relative string) bool {
	return slices.Contains(strings.Split(relative, "/"), ".git")
}

// within is name's path from root, and whether it is root or below it.
func within(name string, root string) (string, bool) {
	if name == root {
		return ".", true
	}
	relative, isInside := strings.CutPrefix(name, root+"/")
	return relative, isInside && relative != ""
}

func underAny(name string, places []string) bool {
	return slices.ContainsFunc(places, func(place string) bool {
		_, isInside := within(name, place)
		return isInside
	})
}
