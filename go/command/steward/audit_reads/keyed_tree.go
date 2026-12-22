package audit_reads

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// auditShared is what every unit of an audited tree shares. The floor is none, as the fill keys main's units
// (whole_suite's keyTree), since the floor decides which units key on the whole tree; the tools and the gate's inputs
// move a key and never what it holds, so the audit names them as its own.
var auditShared = unit_key.Shared{
	Floor:      unit_key.FloorNone,
	Tools:      map[string]string{"audit": "audit-reads"},
	GateInputs: "audit-reads",
}

// A keyedTree is Keys from unit_key's keyer of the checkout a trace is audited against: its units and tracked files as
// its index holds them, the files each submodule tracks at its commit, and what each unit's key holds
// (unit_key.Result's Declared, Beyond and ReadNames), each unit keyed the first time it is asked.
type keyedTree struct {
	keyer          *unit_key.Keyer
	units          map[string]string
	gitlinks       []string
	submoduleFiles map[string]bool
	directories    map[string]bool
}

// OpenKeys keys the checkout at root with its own policy, its executors.txt and compiler map as both base and
// candidate, as main's own declarations. commit, when given, is the commit the fill ran: the checkout must be at it,
// since a key read from any other tree holds other files, and a checkout at another is refused, never keyed in its
// place. A checkout that lost its compiler map or product order is refused as unit_key.Open refuses it.
func OpenKeys(root, commit string) (Keys, error) {
	if commit != "" {
		head, headError := closure.RunCommand(root, "git", "rev-parse", "HEAD")
		if headError != nil {
			return nil, headError
		}
		named, namedError := closure.RunCommand(root, "git", "rev-parse", "--verify", commit+"^{commit}")
		if namedError != nil {
			return nil, fmt.Errorf("--commit %s names no commit here: %w", commit, namedError)
		}
		if strings.TrimSpace(string(head)) != strings.TrimSpace(string(named)) {
			return nil, fmt.Errorf(
				"the checkout at %s is at %s, not %s, the commit the fill ran: check it out to audit its trace",
				root,
				strings.TrimSpace(string(head)),
				strings.TrimSpace(string(named)),
			)
		}
	}
	policy := unit_key.Policy{}
	for _, file := range []struct {
		path      string
		base      *[]byte
		candidate *[]byte
	}{
		{reads_lines.ExecutorsPath, &policy.BaseExecutors, &policy.CandidateExecutors},
		{compiler_census.MapPath, &policy.BaseCompilerMap, &policy.CandidateCompilerMap},
		{unit_key.ProductOrderPath, &policy.BaseProductOrder, &policy.CandidateProductOrder},
	} {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.path)))
		if readError != nil && !os.IsNotExist(readError) {
			return nil, fmt.Errorf("the tree's %s can't be read: %w", file.path, readError)
		}
		*file.base, *file.candidate = content, content
	}
	keyer, openError := unit_key.Open(root, closure.RunCommand, policy)
	if openError != nil {
		return nil, openError
	}
	return KeysOf(keyer)
}

// KeysOf are the keys of the tree keyer keys, for a caller that has opened it already, under its own policy.
func KeysOf(keyer *unit_key.Keyer) (Keys, error) {
	keyed := &keyedTree{keyer: keyer, units: map[string]string{}}
	for _, importPath := range keyer.Packages() {
		directory, directoryError := keyer.PackageDirectory(importPath)
		if directoryError != nil {
			return nil, directoryError
		}
		keyed.units[directory] = importPath
	}
	for gitlink := range keyer.Tree().Gitlinks() {
		keyed.gitlinks = append(keyed.gitlinks, gitlink)
	}
	slices.Sort(keyed.gitlinks)
	submoduleFiles, submoduleError := submoduleFilesOf(keyer.Tree().Root(), keyed.gitlinks)
	if submoduleError != nil {
		return nil, submoduleError
	}
	keyed.submoduleFiles = submoduleFiles
	keyed.directories = map[string]bool{".": true}
	for _, files := range [][]string{keyer.Tree().Paths(), slices.Collect(maps.Keys(submoduleFiles))} {
		for _, file := range files {
			directory := path.Dir(file)
			for directory != "." && !keyed.directories[directory] {
				keyed.directories[directory] = true
				directory = path.Dir(directory)
			}
		}
	}
	return keyed, nil
}

// gitlinkMode is the mode git gives a submodule's gitlink, a commit in place of a file.
const gitlinkMode = "160000"

// submoduleFilesOf are the files the submodules at gitlinks track at their commits, each by its path from the tree's
// root at root, a nested submodule's among them: a key holds a submodule's files by path (its closure holds cohere's
// sources), so a read of one is held to a unit's key as a file of the tree's is. Each submodule's own index is read,
// never the tree's git with --recurse-submodules, which passes over a submodule its config doesn't name active, as a
// sealed job's laid tree is. A submodule that isn't a repository of its own here, or whose index doesn't read, refuses
// the audit, never reads its files as untracked, where no read of one could be a finding.
func submoduleFilesOf(root string, gitlinks []string) (map[string]bool, error) {
	files := map[string]bool{}
	for _, gitlink := range gitlinks {
		if listError := listSubmodule(root, gitlink, files); listError != nil {
			return nil, listError
		}
	}
	return files, nil
}

// listSubmodule adds to files each file the submodule at gitlink, a path from the tree's root at root, tracks, and
// those of every submodule it nests.
//
// Mutates: files gains the submodule's tracked files.
func listSubmodule(root, gitlink string, files map[string]bool) error {
	directory := filepath.Join(root, filepath.FromSlash(gitlink))
	top, topError := closure.RunCommand(directory, "git", "rev-parse", "--show-toplevel")
	if topError != nil {
		return fmt.Errorf("the submodule %s isn't a repository here, so the files it tracks can't be told: %w",
			gitlink, topError)
	}
	resolved, resolveError := filepath.EvalSymlinks(directory)
	if resolveError != nil {
		return resolveError
	}
	topResolved, topResolveError := filepath.EvalSymlinks(strings.TrimSpace(string(top)))
	if topResolveError != nil || topResolved != resolved {
		return fmt.Errorf("the submodule %s isn't checked out as a repository of its own (git's top is %s), so the "+
			"files it tracks can't be told", gitlink, strings.TrimSpace(string(top)))
	}
	listing, listingError := closure.RunCommand(directory, "git", "ls-files", "-s", "-z")
	if listingError != nil {
		return fmt.Errorf("the files the submodule %s tracks: %w", gitlink, listingError)
	}
	for _, entry := range strings.Split(string(listing), "\x00") {
		if entry == "" {
			continue
		}
		mode, file, isEntry := strings.Cut(entry, "\t")
		if !isEntry {
			return fmt.Errorf("git ls-files -s in the submodule %s printed %q, no index entry", gitlink, entry)
		}
		if strings.HasPrefix(mode, gitlinkMode+" ") {
			if nestedError := listSubmodule(root, gitlink+"/"+file, files); nestedError != nil {
				return nestedError
			}
			continue
		}
		files[gitlink+"/"+file] = true
	}
	return nil
}

// Units are the tree's packages with tests by their directories.
func (keyed *keyedTree) Units() map[string]string {
	return keyed.units
}

// Tracked says the index holds relative as a file, not a gitlink, or a submodule tracks it at its commit.
func (keyed *keyedTree) Tracked(relative string) bool {
	_, tracked := slices.BinarySearch(keyed.keyer.Tree().Paths(), relative)
	_, gitlink := keyed.keyer.Tree().Gitlinks()[relative]
	return tracked && !gitlink || keyed.submoduleFiles[relative]
}

// Directory says relative holds a tracked file beneath it, the tree's or a submodule's.
func (keyed *keyedTree) Directory(relative string) bool {
	return keyed.directories[relative]
}

// Gitlink is the submodule relative lies in, by the tree's gitlinks.
func (keyed *keyedTree) Gitlink(relative string) (string, bool) {
	return gitlinkOf(keyed.gitlinks, relative)
}

// Held keys the unit at importPath, and is what its key holds.
func (keyed *keyedTree) Held(importPath string) (Held, error) {
	result, keyError := keyed.keyer.Key(auditShared, unit_key.Unit{Package: importPath})
	if keyError != nil {
		return Held{}, keyError
	}
	held := Held{
		Declared:     result.Declared,
		Beyond:       result.Beyond,
		Names:        map[string]bool{},
		Sets:         result.Sets,
		ModulesWhole: result.ModulesWhole != "",
	}
	for _, name := range result.ReadNames {
		held.Names[name] = true
	}
	return held, nil
}
