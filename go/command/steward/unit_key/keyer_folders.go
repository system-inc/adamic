package unit_key

import (
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// folderValue is what a subfolder is in the folders part: a name and no more, whatever lies beneath it.
const folderValue = "folder"

// foldersPart is the folders part of a unit's key: its hash, and the folder of each package its builds reach, sorted
// (coveredFolders), which it holds as sets, every name directly in one valued (folderNames). The go command lists a
// package's folder when it loads the package, and a pattern with no slash in it, such as all, walks what it finds
// there, so a folder added beside a package's files can change what a test sees though no file the key reads has.
func (keyer *Keyer) foldersPart(reached []*listedPackage) (string, []string, error) {
	folders, foldersError := keyer.coveredFolders(reached)
	if foldersError != nil {
		return "", nil, foldersError
	}
	var pairs [][2]string
	for _, folder := range folders {
		names, namesError := keyer.folderNames(folder)
		if namesError != nil {
			return "", nil, namesError
		}
		pairs = append(pairs, names...)
	}
	hash, hashError := pairsHash(pairs)
	if hashError != nil {
		return "", nil, hashError
	}
	return hash, folders, nil
}

// coveredFolders are the folders of the packages of reached that the tree holds, by their paths from its root, sorted
// and each once. The standard library's and go's module cache's are no folders of the tree. A folder inside a submodule
// is left out, since the tree tracks no name there: its commit alone can hold it.
func (keyer *Keyer) coveredFolders(reached []*listedPackage) ([]string, error) {
	folders := map[string]bool{}
	for _, listed := range reached {
		if !listed.contributes() {
			continue
		}
		relative, inside, relativeError := keyer.tree.Relative(listed.Directory + string(filepath.Separator) + "x")
		if relativeError != nil {
			return nil, fmt.Errorf("package %s's directory: %w", listed.ImportPath, relativeError)
		}
		folder := path.Dir(relative)
		if inside && !keyer.tree.inSubmodule(folder) {
			folders[folder] = true
		}
	}
	return slices.Sorted(maps.Keys(folders)), nil
}

// folderNames are the names directly in folder as the tree tracks them, each by its path from the root, in path order,
// made once a folder: a file with git's mode for it (nameValue), and a subfolder, its path ending in a slash, by its
// name alone, so a file added or taken away further down moves nothing here.
func (keyer *Keyer) folderNames(folder string) ([][2]string, error) {
	keyer.mutex.Lock()
	held, asked := keyer.folders[folder]
	keyer.mutex.Unlock()
	if asked {
		return held, nil
	}
	prefix := folder + "/"
	if folder == "." {
		prefix = ""
	}
	names := [][2]string{}
	subfolder := ""
	for _, file := range within(keyer.tree.Paths(), prefix) {
		name, _, isBelow := strings.Cut(strings.TrimPrefix(file, prefix), "/")
		if isBelow {
			// The paths are sorted, so everything beneath one subfolder comes together.
			if name != subfolder {
				subfolder = name
				names = append(names, [2]string{prefix + name + "/", folderValue})
			}
			continue
		}
		value, valueError := keyer.nameValue(file)
		if valueError != nil {
			return nil, valueError
		}
		names = append(names, [2]string{file, value})
	}
	keyer.mutex.Lock()
	if keyer.folders == nil {
		keyer.folders = map[string][][2]string{}
	}
	keyer.folders[folder] = names
	keyer.mutex.Unlock()
	return names, nil
}
