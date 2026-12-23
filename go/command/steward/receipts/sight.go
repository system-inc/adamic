package receipts

import (
	"path"
	"strings"
)

// A lookAt is a path as a run looked at it: Itself is a look that stopped at a link there and didn't follow it.
type lookAt struct {
	Path   string
	Itself bool
}

// A sight is what a run was shown at one path before it made anything there itself: whether it read or measured it,
// listed it, or found nothing, and what the answers showed it to be. Failed is an error that says none of these, and By
// the first program that looked.
type sight struct {
	Content bool
	Listed  bool
	Exists  bool
	Missing bool
	Folder  bool
	// NotFolder is a path that was there and was no folder, or one below such a path.
	NotFolder bool
	Link      bool
	// Unsure is an open to read and write that would make the file where there was none, and doesn't say which it did.
	Unsure bool
	Failed string
	// Made is a path the run made something at, which shows that nothing was there and asks no more.
	Made bool
	By   string
}

// A Run is one test binary's run, with every process it started: the folder it ran in, its program's file, what it saw
// at each path and what it made.
type Run struct {
	Folder  string
	Program string
	sights  map[lookAt]*sight
	// made are the paths the run made, or put something at: what it finds at one, or below one, is its own.
	made map[string]bool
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

// followed is name with every link the run made itself replaced by where it leads, since the trace names a look through
// one by the link and never says where it landed.
func (run *Run) followed(name string, last bool) string {
	for range mostLinks {
		link := ""
		for at := name; at != "/" && at != "."; at = path.Dir(at) {
			if _, isLink := run.ownLinks[at]; isLink && (at != name || last) {
				link = at
			}
		}
		if link == "" {
			return name
		}
		text := run.ownLinks[link]
		if !path.IsAbs(text) {
			text = path.Join(path.Dir(link), text)
		}
		name = path.Join(text, strings.TrimPrefix(name, link))
	}
	return name
}

// saw notes what program was shown at name, unless the run made it. itself says the look didn't follow a link there.
func (run *Run) saw(name string, itself bool, program string, note func(seen *sight)) {
	name = run.followed(name, !itself)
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
