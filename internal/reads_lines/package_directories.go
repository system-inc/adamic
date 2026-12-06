package reads_lines

import (
	"errors"
	"go/build"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// packageDirectories answers which directories of the tree at root go list ./... lists as packages of the root module,
// each asked once.
type packageDirectories struct {
	root  string
	known map[string]bool
}

// nearest is the package directory nearest directory, repository-relative: directory itself or the nearest above it
// short of the root, or the root for a directory that is the root, and false when none is a package.
func (packages packageDirectories) nearest(directory string) (string, bool, error) {
	for candidate := directory; ; candidate = path.Dir(candidate) {
		isPackage, packageError := packages.isPackage(candidate)
		if packageError != nil {
			return "", false, packageError
		}
		if isPackage {
			return candidate, true, nil
		}
		if candidate == "." || path.Dir(candidate) == "." {
			return "", false, nil
		}
	}
}

// isPackage says whether go list ./... at the root lists directory, as cmd/go's pattern walk decides: no element of
// its path below the root starts with a dot or an underscore or is testdata, no directory from it up to the root's
// child holds a go.mod (a nested module, which is no package of this one), and it holds a Go file the gate's
// platform builds, a test file included.
func (packages packageDirectories) isPackage(directory string) (bool, error) {
	if known, asked := packages.known[directory]; asked {
		return known, nil
	}
	isPackage, packageError := packages.ask(directory)
	if packageError != nil {
		return false, packageError
	}
	packages.known[directory] = isPackage
	return isPackage, nil
}

func (packages packageDirectories) ask(directory string) (bool, error) {
	if directory != "." {
		for above := directory; above != "."; above = path.Dir(above) {
			element := path.Base(above)
			if strings.HasPrefix(element, ".") || strings.HasPrefix(element, "_") || element == "testdata" {
				return false, nil
			}
			module, statError := os.Stat(filepath.Join(packages.root, filepath.FromSlash(above), "go.mod"))
			if statError == nil && !module.IsDir() {
				return false, nil
			}
			if statError != nil && !errors.Is(statError, os.ErrNotExist) {
				return false, statError
			}
		}
	}
	_, importError := gateContext.ImportDir(filepath.Join(packages.root, filepath.FromSlash(directory)), 0)
	var noGo *build.NoGoError
	if errors.As(importError, &noGo) {
		return false, nil
	}
	// Any other error, files naming two packages say, is still a directory go list lists, with its error beside it.
	return true, nil
}
