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
// its index holds them, and what each unit's key holds (unit_key.Result's Holds and HoldsByName), each unit keyed the
// first time it is asked.
type keyedTree struct {
	keyer    *unit_key.Keyer
	units    map[string]string
	gitlinks []string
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
	return keyed, nil
}

// Units are the tree's packages with tests by their directories.
func (keyed *keyedTree) Units() map[string]string {
	return keyed.units
}

// Tracked says the index holds relative, and as a file, not a gitlink.
func (keyed *keyedTree) Tracked(relative string) bool {
	_, tracked := slices.BinarySearch(keyed.keyer.Tree().Paths(), relative)
	_, gitlink := keyed.keyer.Tree().Gitlinks()[relative]
	return tracked && !gitlink
}

// Submodule says relative is a gitlink's path or lies under one.
func (keyed *keyedTree) Submodule(relative string) bool {
	return slices.ContainsFunc(keyed.gitlinks, func(gitlink string) bool {
		return relative == gitlink || strings.HasPrefix(relative, gitlink+"/")
	})
}

// Held keys the unit at importPath, and is what its key holds.
func (keyed *keyedTree) Held(importPath string) (Held, error) {
	result, keyError := keyed.keyer.Key(auditShared, unit_key.Unit{Package: importPath})
	if keyError != nil {
		return Held{}, keyError
	}
	held := Held{Whole: result.Parts.WholeTree != "", Content: map[string]bool{}, Names: map[string]bool{}}
	for _, file := range result.Holds {
		held.Content[file] = true
	}
	for _, name := range result.HoldsByName {
		held.Names[name] = true
	}
	return held, nil
}
