package receipts

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/closure"
)

// A Table is one tree as git lists it, each submodule at the commit the tree pins, which answers every question of
// every receipt. It holds no working file's bytes, so nothing on disk can change an answer.
type Table struct {
	entries map[string]entry
	names   map[string][]string
	links   map[string]string
	// repositories are the tree's root and each submodule's folder.
	repositories map[string]bool
}

// newTable is a table of a tree whose id is id, with nothing in it yet.
func newTable(id string) *Table {
	return &Table{
		entries:      map[string]entry{".": {folderMode, id}},
		names:        map[string][]string{},
		links:        map[string]string{},
		repositories: map[string]bool{".": true},
	}
}

// OpenTable is the table of commit in the repository at root, asking run for what git answers. A submodule whose commit
// isn't held there is an error, since its files' answers would be missing.
func OpenTable(root string, commit string, run closure.Runner) (*Table, error) {
	id, idError := run(root, "git", "rev-parse", "--verify", commit+"^{tree}")
	if idError != nil {
		return nil, idError
	}
	table := newTable(strings.TrimSpace(string(id)))
	if listError := table.list(root, ".", commit, run); listError != nil {
		return nil, listError
	}
	for _, names := range table.names {
		slices.Sort(names)
	}
	return table, nil
}

// list adds what the repository at root holds at commit, its paths under at, and what each submodule there does.
func (table *Table) list(root string, at string, commit string, run closure.Runner) error {
	repository := path.Join(root, at)
	listing, listError := run(repository, "git", "ls-tree", "-r", "-t", "-z", "--full-tree", commit)
	if listError != nil {
		return fmt.Errorf("what %s holds at %s: %w", at, commit, listError)
	}
	for _, line := range strings.Split(string(listing), "\x00") {
		if line == "" {
			continue
		}
		fields, name, isEntry := strings.Cut(line, "\t")
		parts := strings.Fields(fields)
		if !isEntry || len(parts) != 3 {
			return fmt.Errorf("git ls-tree in %s said %q, no entry", at, line)
		}
		name = path.Join(at, name)
		table.add(name, entry{parts[0], parts[2]})
		switch parts[0] {
		case linkMode:
			text, textError := run(repository, "git", "cat-file", "blob", parts[2])
			if textError != nil {
				return fmt.Errorf("the text of the link %s: %w", name, textError)
			}
			table.links[name] = string(text)
		case submoduleMode:
			table.repositories[name] = true
			if submoduleError := table.list(root, name, parts[2], run); submoduleError != nil {
				return submoduleError
			}
		}
	}
	return nil
}

// add holds what git lists at name, and its name in the folder it's in.
func (table *Table) add(name string, held entry) {
	table.entries[name] = held
	table.names[path.Dir(name)] = append(table.names[path.Dir(name)], path.Base(name)+" "+string(held.kind()))
}

// Kind is what the table holds at name itself, a link among the answers.
func (table *Table) Kind(name string) EntryKind {
	return table.entries[name].kind()
}

// Answer is what the table says to question. A path no longer in the tree answers that nothing is there, whatever is
// asked of it, so an answer is never missing.
func (table *Table) Answer(question Question) string {
	held := table.entries[question.Path]
	kind := held.kind()
	switch question.Kind {
	case QuestionThere:
		return string(kind)
	case QuestionRepository:
		if table.repositories[question.Path] {
			return "Repository"
		}
		return string(kind)
	case QuestionNames:
		if kind == EntryFolder {
			return string(kind) + "\n" + strings.Join(table.names[question.Path], "\n")
		}
		return string(kind)
	case QuestionContent:
		if kind == EntryFolder {
			return string(kind)
		}
	}
	return strings.TrimSpace(string(kind) + " " + held.mode + " " + held.id)
}

// Stop is where a look for name, a path with no link left in it, ends when the tree holds nothing there: the first
// part that is no folder, a file or nothing at all, and the folder it's looked for in.
func (table *Table) Stop(name string) (stop string, folder string) {
	at := "."
	for _, part := range strings.Split(name, "/") {
		next := path.Join(at, part)
		if table.Kind(next) != EntryFolder {
			return next, at
		}
		at = next
	}
	return at, path.Dir(at)
}

// mostLinks is how many links one path may go through, the kernel's own bound.
const mostLinks = 40

// A landing is where a path of the tree leads: At, the path with no link left in it, the Links it went through, and
// Outside, where it leaves the tree by one, an absolute path or one that climbs above the root, "" when it doesn't.
type landing struct {
	at      string
	links   []string
	outside string
}

// Land follows name through the tree's links, its last part too when last is so. It takes name as it is spelled, since
// a `..` after a link leads out of where the link goes and not back beside it. One that goes round, or through more
// links than a path may, lands where it stopped, which is a link.
func (table *Table) Land(name string, last bool) landing {
	found := landing{at: "."}
	waiting := strings.Split(name, "/")
	for len(waiting) > 0 {
		part := waiting[0]
		waiting = waiting[1:]
		if part == "." || part == "" {
			continue
		}
		next := path.Join(found.at, part)
		if part == ".." && (found.at == "." || strings.HasPrefix(found.at, "../")) {
			found.outside = path.Join(next, path.Join(waiting...))
			return found
		}
		if table.Kind(next) != EntryLink || len(waiting) == 0 && !last || len(found.links) == mostLinks {
			found.at = next
			continue
		}
		found.links = append(found.links, next)
		text := table.links[next]
		if path.IsAbs(text) {
			found.outside = strings.Join(append([]string{text}, waiting...), "/")
			if !isThroughProcess(found.outside, false) {
				found.outside = path.Clean(found.outside)
			}
			return found
		}
		waiting = append(strings.Split(text, "/"), waiting...)
	}
	return found
}
