package receipts

import (
	"fmt"
	"path"
	"strings"
)

// A Run is one test binary's run, with every process it started: the folder it ran in, its program's file, what it saw
// at each path and what it made.
type Run struct {
	Folder  string
	Program string
	sights  map[lookAt]*sight
	// made are the paths the run made, or put something at: what it finds at one, or below one, is its own.
	made map[string]bool
	// wrote are the paths the run wrote, removed or moved, by the program that did, each where its links lead. A tracked
	// one among them was no longer what the tree holds, whatever the run then found there.
	wrote map[string]string
	// ownLinks are the links it made, each by its text, and secondNames the second names it gave files by a hard link.
	ownLinks    map[string]string
	secondNames map[string]string
	// Moved is a call that changed what the run's paths name, such as a mount, after which no path can be trusted.
	Moved string
}

func newRun(folder string, program string) *Run {
	return &Run{
		Folder:      folder,
		Program:     program,
		sights:      map[lookAt]*sight{},
		made:        map[string]bool{},
		wrote:       map[string]string{},
		ownLinks:    map[string]string{},
		secondNames: map[string]string{},
	}
}

// isOwn says the run made name or a folder above it.
func (run *Run) isOwn(name string) bool {
	for at := name; ; at = path.Dir(at) {
		if run.made[at] {
			return true
		}
		if at == "/" || at == "." {
			return false
		}
	}
}

// followed is spelled with every link the run made itself replaced by where it leads, since the trace names a look
// through one by the link and never says where it landed.
func (run *Run) followed(spelled string, last bool) string {
	return throughLinks(run.ownLinks, spelled, last)
}

// throughLinks is spelled with every one of links, each by its text, replaced by where it leads, its last part too when
// last is so.
func throughLinks(links map[string]string, spelled string, last bool) string {
	name := spelled
	for range mostLinks {
		link := ""
		for at := name; at != "/" && at != "."; at = path.Dir(at) {
			if _, isLink := links[at]; isLink && (at != name || last) {
				link = at
			}
		}
		if link == "" {
			return name
		}
		text := links[link]
		if !path.IsAbs(text) {
			text = path.Join(path.Dir(link), text)
		}
		name = path.Join(text, strings.TrimPrefix(name, link))
	}
	return name
}

// saw notes what program was shown at spelled, unless the run made it. itself says the look didn't follow a link there.
func (run *Run) saw(spelled string, itself bool, program string, note func(seen *sight)) {
	name := run.followed(spelled, !itself)
	if name == "" || run.isOwn(name) {
		return
	}
	at := lookAt{name, itself}
	seen := run.sights[at]
	if seen == nil {
		seen = &sight{By: program}
		run.sights[at] = seen
	}
	note(seen)
}

// String is a run as a line names it.
func (run *Run) String() string {
	return fmt.Sprintf("%s in %s", path.Base(run.Program), run.Folder)
}
