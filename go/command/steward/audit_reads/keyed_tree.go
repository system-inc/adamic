package audit_reads

import (
	"fmt"
	"os"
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
}

// OpenKeys keys the checkout at root with its own policy, its executors.txt and compiler map as both base and
// candidate, as main's own declarations. commit, when given, is the commit the fill ran: the checkout must be at it,
// since a key read from any other tree holds other files, and a checkout at another is refused, never keyed in its
// place.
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
	submoduleFiles, submoduleError := submoduleFilesOf(root, keyed.gitlinks)
	if submoduleError != nil {
		return nil, submoduleError
	}
	keyed.submoduleFiles = submoduleFiles
	return keyed, nil
}

// submoduleFilesOf are the files the submodules at gitlinks track, each by its path from the tree's root at root, every
// submodule nested in one among them: a key holds a submodule's files by path (its closure holds cohere's sources), so
// a read of one is held to a unit's key as a file of the tree's is. A listing git can't give refuses the audit, never
// reads a submodule's files as untracked, where no read of one could be a finding.
func submoduleFilesOf(root string, gitlinks []string) (map[string]bool, error) {
	files := map[string]bool{}
	if len(gitlinks) == 0 {
		return files, nil
	}
	listing, listingError := closure.RunCommand(root, "git", "ls-files", "-z", "--recurse-submodules")
	if listingError != nil {
		return nil, fmt.Errorf("the files the tree's submodules track: %w", listingError)
	}
	for _, file := range strings.Split(string(listing), "\x00") {
		if _, inSubmodule := gitlinkOf(gitlinks, file); inSubmodule && file != "" {
			files[file] = true
		}
	}
	return files, nil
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
	held := Held{Declared: result.Declared, Beyond: result.Beyond, Names: map[string]bool{}}
	for _, name := range result.ReadNames {
		held.Names[name] = true
	}
	return held, nil
}
