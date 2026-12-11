package closure

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// GoClosure is what go needs: the toolchain and the module build list, with the go.sum files that fix each module's
// bytes.
type GoClosure struct {
	// Version is go.mod's go line.
	Version string `json:"version"`
	// Toolchain is go.mod's toolchain line, or go<Version> when it has none, which is the toolchain go takes then.
	Toolchain string `json:"toolchain"`
	// Workspace is go.work, when go reads one.
	Workspace *GoWorkspace `json:"workspace,omitempty"`
	// SumFiles are the go.sum files go checks modules against: each main module's go.sum and the workspace's
	// go.work.sum, those the tree holds.
	SumFiles []HashedFile `json:"sumFiles"`
	// Modules is `go list -m -json all`: the main modules first, then every module of the build list.
	Modules []GoModule `json:"modules"`
}

// GoWorkspace is the go.work file go reads, its go line and its toolchain line.
type GoWorkspace struct {
	Path      string `json:"path"`
	Version   string `json:"version"`
	Toolchain string `json:"toolchain,omitempty"`
}

// A GoModule is one module of the build list.
type GoModule struct {
	Path     string `json:"path"`
	Version  string `json:"version,omitempty"`
	Main     bool   `json:"main,omitempty"`
	Indirect bool   `json:"indirect,omitempty"`
	// Directory is a main module's directory in the tree.
	Directory string         `json:"directory,omitempty"`
	Replace   *GoReplacement `json:"replace,omitempty"`
	// Sum and GoModSum are the hashes go.sum records for the module's files and its go.mod, as go reads them.
	Sum      string `json:"sum,omitempty"`
	GoModSum string `json:"goModSum,omitempty"`
	// SumFiles are the go.sum files of GoClosure.SumFiles that name the module at its version, or its replacement's.
	SumFiles []string `json:"sumFiles,omitempty"`
}

// A GoReplacement is what a replace directive puts in a module's place: a directory of the tree, or another module.
type GoReplacement struct {
	Path      string `json:"path"`
	Version   string `json:"version,omitempty"`
	Directory string `json:"directory,omitempty"`
	Sum       string `json:"sum,omitempty"`
	GoModSum  string `json:"goModSum,omitempty"`
}

// goModuleListed is the part of one module `go list -m -json` prints that the listing reads.
type goModuleListed struct {
	Path      string
	Version   string
	Main      bool
	Indirect  bool
	Directory string `json:"Dir"`
	Sum       string
	GoModSum  string
	Replace   *goModuleListed
	Error     *struct {
		Error string `json:"Err"`
	}
}

// goFileEdited is the part of `go mod edit -json` and `go work edit -json` the listing reads: the go and toolchain
// lines, as go's own parser reads them.
type goFileEdited struct {
	Go        string
	Toolchain string
}

// readGo asks go for the toolchain, the workspace and the build list of the tree at top, and reads the go.sum files go
// checks them against.
func readGo(top string, run Runner) (GoClosure, error) {
	moduleFile, moduleFileError := goFile(top, run, "mod", "go.mod")
	if moduleFileError != nil {
		return GoClosure{}, moduleFileError
	}
	closure := GoClosure{Version: moduleFile.Go, Toolchain: moduleFile.Toolchain}
	if closure.Toolchain == "" {
		closure.Toolchain = "go" + moduleFile.Go
	}

	workspaceOutput, workspaceError := run(top, "go", "env", "GOWORK")
	if workspaceError != nil {
		return GoClosure{}, workspaceError
	}
	workspacePath := strings.TrimSpace(string(workspaceOutput))
	sumPaths := []string{}
	if workspacePath != "" && workspacePath != "off" {
		inside, insideError := insideRoot(top, workspacePath)
		if insideError != nil {
			return GoClosure{}, fmt.Errorf("the workspace file go reads: %w", insideError)
		}
		workspaceFile, workspaceFileError := goFile(top, run, "work", inside)
		if workspaceFileError != nil {
			return GoClosure{}, workspaceFileError
		}
		closure.Workspace = &GoWorkspace{Path: inside, Version: workspaceFile.Go, Toolchain: workspaceFile.Toolchain}
		sumPaths = append(sumPaths, joinedPath(filepath.ToSlash(filepath.Dir(inside)), "go.work.sum"))
	}

	listed, listError := run(top, "go", "list", "-m", "-json", "all")
	if listError != nil {
		return GoClosure{}, listError
	}
	decoder := json.NewDecoder(bytes.NewReader(listed))
	for {
		var module goModuleListed
		decodeError := decoder.Decode(&module)
		if errors.Is(decodeError, io.EOF) {
			break
		}
		if decodeError != nil {
			return GoClosure{}, fmt.Errorf("reading go list -m -json all: %w", decodeError)
		}
		if module.Error != nil {
			return GoClosure{}, fmt.Errorf("go lists the module %s with an error: %s", module.Path, module.Error.Error)
		}
		entry := GoModule{Path: module.Path, Version: module.Version, Main: module.Main, Indirect: module.Indirect,
			Sum: module.Sum, GoModSum: module.GoModSum}
		if module.Main {
			directory, insideError := insideRoot(top, module.Directory)
			if insideError != nil {
				return GoClosure{}, fmt.Errorf("the main module %s: %w", module.Path, insideError)
			}
			entry.Directory = directory
			sumPaths = append(sumPaths, joinedPath(directory, "go.sum"))
		}
		if module.Replace != nil {
			entry.Replace = &GoReplacement{Path: module.Replace.Path, Version: module.Replace.Version,
				Sum: module.Replace.Sum, GoModSum: module.Replace.GoModSum}
			// A replacement by a directory has no version, and its directory is the tree's; a replacement by another
			// module is fetched like any other and lives in the module cache, which is no path of the tree's.
			if module.Replace.Version == "" {
				directory, insideError := insideRoot(top, module.Replace.Directory)
				if insideError != nil {
					return GoClosure{}, fmt.Errorf("the replacement of %s: %w", module.Path, insideError)
				}
				entry.Replace.Directory = directory
			}
		}
		closure.Modules = append(closure.Modules, entry)
	}
	if len(closure.Modules) == 0 {
		return GoClosure{}, fmt.Errorf("go list -m -json all printed no module")
	}

	slices.Sort(sumPaths)
	sumPaths = slices.Compact(sumPaths)
	namedIn := map[string][]string{}
	closure.SumFiles = []HashedFile{}
	for _, sumPath := range sumPaths {
		information, statError := os.Lstat(filepath.Join(top, filepath.FromSlash(sumPath)))
		if errors.Is(statError, os.ErrNotExist) {
			continue
		}
		if statError != nil {
			return GoClosure{}, statError
		}
		if !information.Mode().IsRegular() {
			return GoClosure{}, fmt.Errorf("%s is no regular file", sumPath)
		}
		hashed, contents, hashError := hashedFile(top, sumPath)
		if hashError != nil {
			return GoClosure{}, hashError
		}
		closure.SumFiles = append(closure.SumFiles, hashed)
		named, sumError := sumModules(sumPath, contents)
		if sumError != nil {
			return GoClosure{}, sumError
		}
		for _, module := range named {
			namedIn[module] = append(namedIn[module], sumPath)
		}
	}
	for index := range closure.Modules {
		module := &closure.Modules[index]
		key := module.Path + "@" + module.Version
		if module.Replace != nil && module.Replace.Version != "" {
			key = module.Replace.Path + "@" + module.Replace.Version
		}
		module.SumFiles = namedIn[key]
	}
	return closure, nil
}

// goFile is what `go <command> edit -json <path>` reads of the go.mod or go.work file at path, relative to top.
func goFile(top string, run Runner, command string, path string) (goFileEdited, error) {
	output, editError := run(top, "go", command, "edit", "-json", path)
	if editError != nil {
		return goFileEdited{}, editError
	}
	var edited goFileEdited
	if decodeError := json.Unmarshal(output, &edited); decodeError != nil {
		return goFileEdited{}, fmt.Errorf("reading go %s edit -json %s: %w", command, path, decodeError)
	}
	if edited.Go == "" {
		return goFileEdited{}, fmt.Errorf("%s has no go line", path)
	}
	return edited, nil
}

// sumModules is each module@version a go.sum file names, by either of its lines, once each. A line that isn't
// `<module> <version>[/go.mod] <hash>` is refused, as go refuses it.
func sumModules(path string, contents []byte) ([]string, error) {
	named := []string{}
	scanner := bufio.NewScanner(bytes.NewReader(contents))
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 3 {
			return nil, fmt.Errorf("%s:%d is no go.sum line", path, lineNumber)
		}
		module := fields[0] + "@" + strings.TrimSuffix(fields[1], "/go.mod")
		if !slices.Contains(named, module) {
			named = append(named, module)
		}
	}
	if scanError := scanner.Err(); scanError != nil {
		return nil, fmt.Errorf("%s: %w", path, scanError)
	}
	return named, nil
}
