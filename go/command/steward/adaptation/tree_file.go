package adaptation

import (
	"fmt"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
)

// treeFile is one file a commit holds: its slash-separated path, its mode as git records it, and its blob.
type treeFile struct {
	path   string
	mode   string
	object string
}

// filesUnder is every file the commit holds under each of directories, a directory's own files and its
// subdirectories' alike, by the directory it is under, from one git ls-tree. A submodule is no file.
func filesUnder(git renames.Git, commit string, directories []string) (map[string][]treeFile, error) {
	held := map[string][]treeFile{}
	if len(directories) == 0 {
		return held, nil
	}
	arguments := []string{"ls-tree", "-r", "-z", "--full-tree", commit, "--"}
	for _, directory := range directories {
		arguments = append(arguments, directory+"/")
	}
	output, listError := git(nil, arguments...)
	if listError != nil {
		return nil, listError
	}
	for entry := range strings.SplitSeq(string(output), "\x00") {
		if entry == "" {
			continue
		}
		// `<mode> <type> <object>\t<path>`
		description, entryPath, found := strings.Cut(entry, "\t")
		words := strings.Fields(description)
		if !found || len(words) != 3 {
			return nil, fmt.Errorf("git ls-tree printed %q, not a tree entry", entry)
		}
		if words[1] != "blob" {
			continue
		}
		adapter, isAdapter := AdapterOf(entryPath)
		if !isAdapter {
			continue
		}
		held[adapter] = append(held[adapter], treeFile{path: entryPath, mode: words[0], object: words[2]})
	}
	return held, nil
}

// directlyIn says the file sits in the adapter's own directory, not a subdirectory of it.
func (file treeFile) directlyIn(adapter string) bool {
	name, isUnder := strings.CutPrefix(file.path, adapter+"/")
	return isUnder && !strings.Contains(name, "/")
}

// AdapterDeclarations are the files declaring mutants (`*.mutants.md`) the commit holds directly in each of adapters,
// as entries of a change, each with its candidate path, mode and blob, so verify's Mutants step runs an adapter's
// plants whenever the adapter changes, and not only when its declaration does. A link or a submodule is left out.
func AdapterDeclarations(git renames.Git, commit string, adapters []string) ([]gate.ChangedPath, error) {
	held, listError := filesUnder(git, commit, adapters)
	if listError != nil {
		return nil, listError
	}
	var declarations []gate.ChangedPath
	for _, adapter := range adapters {
		for _, file := range held[adapter] {
			if !file.directlyIn(adapter) || !strings.HasSuffix(file.path, mutantsSuffix) ||
				(file.mode != "100644" && file.mode != "100755") {
				continue
			}
			declarations = append(declarations, gate.ChangedPath{
				Status:        gate.StatusModified,
				BasePath:      file.path,
				CandidatePath: file.path,
				CandidateMode: file.mode,
				CandidateBlob: file.object,
			})
		}
	}
	return declarations, nil
}
