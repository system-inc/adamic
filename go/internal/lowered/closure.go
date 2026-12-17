package lowered

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// loweringEntry is the lowering's two packages, whose Go closure go list computes: what a test that lowers links of the
// compiler, never go/compiler/native or go/compiler/javascript.
var loweringEntry = []string{"./go/compiler/load", "./go/compiler/lower"}

// ownPackage is this package, which builds the product: its files are keyed beside the closure, its tests are not.
const ownPackage = "./go/internal/lowered"

// modulePath is the repository's module, the one whose packages the environment guard reads.
const modulePath = "github.com/system-inc/adamic"

// A closurePackage is one package go list names, as much of it as a key reads.
// Directory and the error's Message keep go list's field names, Dir and Err, as json tags.
type closurePackage struct {
	ImportPath string
	Directory  string `json:"Dir"`
	Standard   bool
	// Every file the package's build reads, by kind, as go list -json names them.
	GoFiles, CgoFiles, CFiles, HFiles, SFiles, SysoFiles, EmbedFiles []string
	CxxFiles                                                         []string `json:"CXXFiles"`
	Module                                                           *closureModule
	Error                                                            *struct {
		Message string `json:"Err"`
	}
}

// closureModule is the module go list reports a package in, as module_graph names it, with its go.mod; Directory keeps
// go list's Dir as its json tag.
type closureModule struct {
	module_graph.Module
	GoMod     string
	Directory string `json:"Dir"`
}

// A closure is a set of packages and the inputs that key them: the files in the repository, by their path from its
// root, each file outside it (go's module cache) as an external= flag, by module, version and its path in the module,
// never by where this machine keeps the cache (estree's loom_family_products_test.go keys its closure the same way),
// and the modules they reach, by their entries (build_cache.ListedModules), or, when those can't stand for what go
// builds with, nil and each module's go.mod and go.sum among the files and flags.
type closure struct {
	packages []closurePackage
	files    []string
	external []string
	modules  *build_cache.ModuleInputs
}

// stage1 is stage 1's closure, computed once a process: go list's answer is the tree's, which a test doesn't change.
var stage1 struct {
	once         sync.Once
	closure      closure
	closureError error
}

// loweringClosure is stage 1's closure: go list -deps of the lowering's packages, and this package's own files.
func loweringClosure() (closure, error) {
	stage1.once.Do(func() {
		root, repositoryRootError := repositoryRoot()
		if repositoryRootError != nil {
			stage1.closureError = repositoryRootError
			return
		}
		packages, listedError := listed(root, nil, true, loweringEntry...)
		if listedError != nil {
			stage1.closureError = listedError
			return
		}
		own, listedError := listed(root, nil, false, ownPackage)
		if listedError != nil {
			stage1.closureError = listedError
			return
		}
		stage1.closure, stage1.closureError = closureOf(root, append(packages, own...))
	})
	return stage1.closure, stage1.closureError
}

// listed is the packages go list names for patterns, with their dependencies when deps is set, run in root under
// toolchain's environment and extra.
func listed(root string, extra []string, deps bool, patterns ...string) ([]closurePackage, error) {
	arguments := []string{"list", "-json"}
	if deps {
		arguments = append(arguments, "-deps")
	}
	command := toolchain.CommandIn(root, "go", append(arguments, patterns...)...)
	command.Env = append(command.Env, extra...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, outputError := command.Output()
	if outputError != nil {
		return nil, fmt.Errorf("go list %s: %w\n%s", strings.Join(patterns, " "), outputError, stderr.Bytes())
	}
	var packages []closurePackage
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var item closurePackage
		if decodeError := decoder.Decode(&item); errors.Is(decodeError, io.EOF) {
			return packages, nil
		} else if decodeError != nil {
			return nil, decodeError
		}
		if item.Error != nil {
			return nil, fmt.Errorf("go list %s: %s", item.ImportPath, item.Error.Message)
		}
		if !item.Standard {
			packages = append(packages, item)
		}
	}
}

// closureOf keys packages: every file their builds read, the modules they reach, and go.work, which picks the
// modules.
func closureOf(root string, packages []closurePackage) (closure, error) {
	keyed := closure{packages: packages}
	var reached []module_graph.Module
	for _, item := range packages {
		if item.Module != nil {
			reached = append(reached, item.Module.Module)
		}
	}
	modules, listedModulesError := build_cache.ListedModules(productName, root, reached)
	if listedModulesError != nil {
		return closure{}, listedModulesError
	}
	keyed.modules = modules
	files := map[string]bool{"go.work": true}
	if modules == nil {
		files["go.mod"] = true
	}
	external := map[string]bool{}
	add := func(path string, module *closureModule) error {
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		if relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			files[filepath.ToSlash(relative)] = true
			return nil
		}
		data, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		name := path
		if module != nil && module.Directory != "" {
			inside, relativePathError := filepath.Rel(module.Directory, path)
			if relativePathError != nil {
				return relativePathError
			}
			name = module.Path + "@" + module.Version + "/" + filepath.ToSlash(inside)
		}
		external[fmt.Sprintf("external=%s:%x", name, sha256.Sum256(data))] = true
		return nil
	}
	for _, item := range packages {
		for _, group := range [][]string{
			item.GoFiles,
			item.CgoFiles,
			item.CFiles,
			item.CxxFiles,
			item.HFiles,
			item.SFiles,
			item.SysoFiles,
			item.EmbedFiles,
		} {
			for _, file := range group {
				if addError := add(filepath.Join(item.Directory, file), item.Module); addError != nil {
					return closure{}, addError
				}
			}
		}
		if item.Module == nil || item.Module.GoMod == "" || modules != nil {
			continue
		}
		if addError := add(item.Module.GoMod, item.Module); addError != nil {
			return closure{}, addError
		}
		sum := filepath.Join(filepath.Dir(item.Module.GoMod), "go.sum")
		if _, statError := os.Stat(sum); statError == nil {
			if addError := add(sum, item.Module); addError != nil {
				return closure{}, addError
			}
		}
	}
	for file := range files {
		keyed.files = append(keyed.files, file)
	}
	for flag := range external {
		keyed.external = append(keyed.external, flag)
	}
	sort.Strings(keyed.files)
	sort.Strings(keyed.external)
	return keyed, nil
}

// repository is the repository's root, found once a process.
var repository struct {
	once      sync.Once
	directory string
	rootError error
}

// repositoryRoot is the nearest directory at or above the working directory whose go.mod is the repository's module.
func repositoryRoot() (string, error) {
	repository.once.Do(func() {
		directory, workingDirectoryError := os.Getwd()
		if workingDirectoryError != nil {
			repository.rootError = workingDirectoryError
			return
		}
		for {
			content, readError := os.ReadFile(filepath.Join(directory, "go.mod"))
			if readError == nil && strings.HasPrefix(string(content), "module "+modulePath+"\n") {
				repository.directory = directory
				return
			}
			parent := filepath.Dir(directory)
			if parent == directory {
				repository.rootError = errors.New("lowered: no adamic go.mod above the working directory")
				return
			}
			directory = parent
		}
	})
	return repository.directory, repository.rootError
}
