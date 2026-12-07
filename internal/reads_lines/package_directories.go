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

// NearestPackage is the package directory nearest directory, repository-relative, as run.py's readsNearestPackage and
// packageOwner find it: directory itself or the nearest above it short of the root, or the root for a directory that
// is the root, and false when none is a package. So the root owns only the files directly in it. isPackage says
// whether a directory is a package.
func NearestPackage(directory string, isPackage func(directory string) (bool, error)) (string, bool, error) {
	for candidate := directory; ; candidate = path.Dir(candidate) {
		candidateIsPackage, packageError := isPackage(candidate)
		if packageError != nil {
			return "", false, packageError
		}
		if candidateIsPackage {
			return candidate, true, nil
		}
		if candidate == "." || path.Dir(candidate) == "." {
			return "", false, nil
		}
	}
}

// isPackage says whether go list ./... at the root lists directory on the gate's platform (PackageListed), reading
// the tree from the file system.
func (packages packageDirectories) isPackage(directory string) (bool, error) {
	if known, asked := packages.known[directory]; asked {
		return known, nil
	}
	isPackage, packageError := PackageListed(gateContext, packages.root, directory, packages.holdsModule)
	if packageError != nil {
		return false, packageError
	}
	packages.known[directory] = isPackage
	return isPackage, nil
}

// holdsModule says whether directory, repository-relative, holds a go.mod file.
func (packages packageDirectories) holdsModule(directory string) (bool, error) {
	module, statError := os.Stat(filepath.Join(packages.root, filepath.FromSlash(directory), "go.mod"))
	if statError != nil && !errors.Is(statError, os.ErrNotExist) {
		return false, statError
	}
	return statError == nil && !module.IsDir(), nil
}

// PackageListed says whether go list ./... at root lists directory, repository-relative, as a package of the root
// module, as cmd/go's pattern walk decides: no element of its path below the root starts with a dot or an underscore
// or is testdata, no directory from it up to the root's child holds a go.mod (a nested module, which is no package of
// this one), and context's ImportDir finds a Go file context's platform builds in it, a test file included. context
// reads the tree through its own hooks when it sets them, and finds directory under root by its JoinPath when it sets
// one. holdsModule says whether a directory, repository-relative, holds a go.mod.
func PackageListed(
	context build.Context,
	root string,
	directory string,
	holdsModule func(directory string) (bool, error),
) (bool, error) {
	if directory != "." {
		for above := directory; above != "."; above = path.Dir(above) {
			element := path.Base(above)
			if strings.HasPrefix(element, ".") || strings.HasPrefix(element, "_") || element == "testdata" {
				return false, nil
			}
			isModule, moduleError := holdsModule(above)
			if moduleError != nil {
				return false, moduleError
			}
			if isModule {
				return false, nil
			}
		}
	}
	located := filepath.Join(root, filepath.FromSlash(directory))
	if context.JoinPath != nil {
		located = context.JoinPath(root, directory)
	}
	_, importError := context.ImportDir(located, 0)
	var noGo *build.NoGoError
	if errors.As(importError, &noGo) {
		return false, nil
	}
	// Any other error, files naming two packages say, is still a directory go list lists, with its error beside it.
	return true, nil
}
