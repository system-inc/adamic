package build_cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// treeFiles reads the files of the tree at root for module_graph, by paths relative to it. A file there that git
// doesn't track (in a checkout; an unpacked source tracks everything) is an error: go reads it, and the source a runner
// unpacks doesn't hold it, so no entry can stand for it and the modules are keyed by their files whole instead.
func treeFiles(root string) module_graph.Reader {
	return func(name string) ([]byte, bool, error) {
		path := filepath.Join(root, filepath.FromSlash(name))
		content, readError := os.ReadFile(path)
		switch {
		case errors.Is(readError, fs.ErrNotExist):
			return nil, false, nil
		case readError != nil:
			return nil, false, readError
		case !Tracked(root, path, false):
			return nil, false, fmt.Errorf("%s is in the tree and git doesn't track it, and go reads it", name)
		}
		return content, true, nil
	}
}

// diskFiles reads the files of the tree at root for module_graph as go does, tracked or not: what a key falling back
// to the graph's files whole names (keyAt).
func diskFiles(root string) module_graph.Reader {
	return func(name string) ([]byte, bool, error) {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if errors.Is(readError, fs.ErrNotExist) {
			return nil, false, nil
		}
		return content, readError == nil, readError
	}
}

// moduleEntries are modules' entries valued on the tree at root, each holding what go selects there (goSelection): a
// listed closure's by module_graph.Value, declared modules' by module_graph.Declared.
func moduleEntries(root string, modules ModuleInputs) (module_graph.Entries, error) {
	selection, goSelectionError := goSelection(root, modules.Work, modules.Module)
	if goSelectionError != nil {
		return module_graph.Entries{}, goSelectionError
	}
	if modules.Closure == nil {
		return module_graph.Declared(treeFiles(root), modules.Work, modules.Module, modules.Declared, selection)
	}
	return module_graph.Value(treeFiles(root), modules.Work, modules.Module, modules.Closure, selection)
}

// goSelections holds each tree's selection (goSelection), by a hash of the tree's root, its graph, `GOFLAGS`,
// `GOMODCACHE` and every byte of the graph's files, so go is asked once a process for each tree, and again when a file
// of its graph moves.
var goSelections sync.Map

// A heldSelection is one tree's selection, asked of go once.
type heldSelection struct {
	once      sync.Once
	selection module_graph.Selection
	listError error
}

// goSelection is what go selects in the module graph of the tree at root, as module_graph names the graph (work, or
// the module at module), asked of go once a process for each tree (goSelections): go list -m -json all under the
// tree's own workspace (its root go.work, or `GOWORK=off`), offline, never changing go.mod, with `GOFLAGS` as the
// build has them. A module's entry holds it, since go raises a selection through a go.mod outside the tree, which no
// file of the tree moves for (#xywf356). An error is a graph go can't answer for, whose entries are unreadable.
func goSelection(root string, work bool, module string) (module_graph.Selection, error) {
	read := treeFiles(root)
	files, filesError := module_graph.Files(read, work, module)
	if filesError != nil {
		return nil, filesError
	}
	hash := sha256.New()
	fmt.Fprintf(hash, "%s\x00%t\x00%s\x00%s\x00%s\n", root, work, module, os.Getenv("GOFLAGS"), os.Getenv("GOMODCACHE"))
	for _, name := range files {
		content, there, readError := read(name)
		if readError != nil {
			return nil, readError
		}
		fmt.Fprintf(hash, "%s %t %d\n%s\n", name, there, len(content), content)
	}
	value, _ := goSelections.LoadOrStore(string(hash.Sum(nil)), &heldSelection{})
	held, isHeld := value.(*heldSelection)
	if !isHeld {
		// Invariant: goSelection is the only writer of goSelections, and it stores a *heldSelection.
		panic(fmt.Sprintf("a held selection is a %T", value))
	}
	held.once.Do(func() { held.selection, held.listError = listedSelection(root, work, module) })
	return held.selection, held.listError
}

// listedSelection runs go list -m -json all for goSelection.
func listedSelection(root string, work bool, module string) (module_graph.Selection, error) {
	directory, workspace := filepath.Join(root, filepath.FromSlash(module)), "off"
	if work {
		directory, workspace = root, filepath.Join(root, "go.work")
	}
	command := toolchain.CommandIn(directory, "go", "list", "-mod=readonly", "-m", "-json", "all")
	command.Env = append(command.Env, "GOWORK="+workspace, "GOPROXY=off")
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, outputError := command.Output()
	if outputError != nil {
		return nil, fmt.Errorf("go list -m all, which says what go selects: %w\n%s", outputError, stderr.Bytes())
	}
	selection := module_graph.Selection{}
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var each module_graph.Module
		if decodeError := decoder.Decode(&each); errors.Is(decodeError, io.EOF) {
			return selection, nil
		} else if decodeError != nil {
			return nil, fmt.Errorf("go list -m all: %w", decodeError)
		}
		selection[each.Path] = each
	}
}

// goModuleKeying is how a go request's key holds the modules its build reaches (#xywf356): by their entries, the
// ModuleInputs returned, or by go.mod and go.sum whole, with the reason, when the tree's files can't stand for what go
// builds with. module is the request's module, a directory relative to root; arguments its go arguments; values what
// go env reported under its environment (`GOWORK`, `GOFLAGS`); closure the modules its go list -deps names. Whole is
// today's key, so every fallback is as sound as before it:
//   - -modfile, which builds with a go.mod the graph doesn't hold (plan 3.10);
//   - -mod=mod, under which go may change the requirements it builds with, and any vendor mode, -mod=vendor or a
//     vendor/modules.txt where go looks for one, which builds from the vendored copies (plan 3.9, 3.10);
//   - a `GOWORK` naming a go.work of the tree other than its root's, which the graph doesn't read, or one outside the
//     tree that doesn't say what the root's says, directive by directive (sameWorkspace): a runner's copy of the root
//     go.work, naming the same modules by their absolute paths, does, and is valued as the tree's;
//   - anything module_graph.Value refuses: a graph it can't read whole in the tree, main modules that aren't the
//     tree's go.work's members (plan 3.7), a replacement the tree doesn't state, or a selection its go.mod files don't
//     pin (plan 3.1);
//   - a graph whose selection go can't say (goSelection), or holding a file git doesn't track (treeFiles).
func goModuleKeying(
	root, module string,
	arguments []string,
	values map[string]string,
	closure []module_graph.Module,
) (*ModuleInputs, string) {
	flags := append(strings.Fields(values["GOFLAGS"]), arguments...)
	for index, flag := range flags {
		mode := ""
		switch {
		case flag == "-modfile" || strings.HasPrefix(flag, "-modfile=") ||
			flag == "--modfile" || strings.HasPrefix(flag, "--modfile="):
			return nil, "-modfile builds with a go.mod the module graph doesn't hold"
		case strings.HasPrefix(flag, "-mod="), strings.HasPrefix(flag, "--mod="):
			_, mode, _ = strings.Cut(flag, "=")
		case (flag == "-mod" || flag == "--mod") && index+1 < len(flags):
			mode = flags[index+1]
		}
		switch mode {
		case "mod":
			return nil, "-mod=mod lets go change the requirements it builds with"
		case "vendor":
			return nil, "-mod=vendor builds from vendored copies"
		}
	}
	modules := ModuleInputs{Module: filepath.ToSlash(filepath.Clean(module)), Closure: closure}
	vendored := filepath.Join(root, filepath.FromSlash(modules.Module), "vendor")
	switch workspace := values["GOWORK"]; {
	case workspace == "" || workspace == "off":
	case inside(root, respelled(root, workspace)) &&
		filepath.Clean(respelled(root, workspace)) != filepath.Join(root, "go.work"):
		return nil, fmt.Sprintf("GOWORK names %s, which isn't the tree's root go.work", workspace)
	case !inside(root, respelled(root, workspace)) && !sameWorkspace(workspace, filepath.Join(root, "go.work")):
		return nil, fmt.Sprintf(
			"GOWORK names %s, outside the tree, which doesn't say what the tree's root go.work says",
			workspace,
		)
	default:
		modules.Work, modules.Module, vendored = true, "", filepath.Join(root, "vendor")
	}
	if len(existing(vendored, "modules.txt")) > 0 {
		return nil, "vendor/modules.txt builds from vendored copies"
	}
	if _, valueError := moduleEntries(root, modules); valueError != nil {
		return nil, valueError.Error()
	}
	return &modules, ""
}

// workspaceSaid is what a go.work says as go work edit -json gives it: every directive a go.work holds.
type workspaceSaid struct {
	Go, Toolchain string
	Godebug       []struct{ Key, Value string }
	Use           []workspaceUse
	Replace       []workspaceReplace
}

// workspaceUse is one use directive of a go.work, as go work edit -json gives it.
type workspaceUse struct{ DiskPath, ModulePath string }

// workspaceReplace is one replace directive of a go.work, as go work edit -json gives it.
type workspaceReplace struct{ Old, New workspaceVersion }

// workspaceVersion is one side of a go.work's replace directive: a module path and its version, or a directory alone.
type workspaceVersion struct{ Path, Version string }

// sameWorkspace says whether the go.work files at left and right say the same, as go reads each (saidWorkspace): every
// directive, its go, toolchain and godebug lines, the modules it uses and its replacements, a use's directory and a
// directory replacement's compared as the directories they resolve to. One go can't read, or that says something
// workspaceSaid doesn't hold, says nothing the same.
func sameWorkspace(left, right string) bool {
	leftSaid, leftError := saidWorkspace(left)
	rightSaid, rightError := saidWorkspace(right)
	return leftError == nil && rightError == nil && reflect.DeepEqual(leftSaid, rightSaid)
}

// saidWorkspace is what the go.work at path says, as go work edit -json gives it, refusing a field workspaceSaid
// doesn't hold, with each use's directory and each directory replacement's as the directory it resolves to, links
// followed, and the uses and replacements sorted, since their order says nothing.
func saidWorkspace(path string) (workspaceSaid, error) {
	output, outputError := toolchain.Command("go", "work", "edit", "-json", path).Output()
	if outputError != nil {
		return workspaceSaid{}, outputError
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.DisallowUnknownFields()
	var said workspaceSaid
	if decodeError := decoder.Decode(&said); decodeError != nil {
		return workspaceSaid{}, decodeError
	}
	directory := func(name string) string {
		absolute := name
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(filepath.Dir(path), name)
		}
		if real := resolved(absolute); real != "" {
			return real
		}
		return filepath.Clean(absolute)
	}
	for index := range said.Use {
		said.Use[index].DiskPath = directory(said.Use[index].DiskPath)
	}
	for index := range said.Replace {
		if said.Replace[index].New.Version == "" {
			said.Replace[index].New.Path = directory(said.Replace[index].New.Path)
		}
	}
	slices.SortFunc(said.Use, func(left, right workspaceUse) int {
		return strings.Compare(left.DiskPath+"\x00"+left.ModulePath, right.DiskPath+"\x00"+right.ModulePath)
	})
	slices.SortFunc(said.Replace, func(left, right workspaceReplace) int {
		return strings.Compare(
			left.Old.Path+"\x00"+left.Old.Version+"\x00"+left.New.Path+"\x00"+left.New.Version,
			right.Old.Path+"\x00"+right.Old.Version+"\x00"+right.New.Path+"\x00"+right.New.Version,
		)
	})
	return said, nil
}

// respelled is path under root's own spelling when it names a place under root resolved through a link (macOS's /var
// is /private/var), so a `GOWORK` go reports resolved still reads as the tree's.
func respelled(root, path string) string {
	if real := resolved(root); real != "" && real != root && inside(real, path) {
		return filepath.Join(root, mustRelative(real, path))
	}
	return path
}

// keyedWhole holds each reason this process keyed a request's go.mod and go.sum whole for, by the request's name, so
// each is said once.
var keyedWhole sync.Map

// sayKeyedWhole says, once a process for each request and reason, that a request's modules are keyed by go.mod and
// go.sum whole, and why, in $ADAMIC_BUILD_LOG beside its census lines.
func sayKeyedWhole(name, reason string) {
	if _, said := keyedWhole.LoadOrStore(name+"\x00"+reason, true); said {
		return
	}
	note("build %s keys go.mod and go.sum whole: %s", strings.ReplaceAll(name, " ", "_"), reason)
}

// moduleEntryKind and moduleGraphEntryKind are a read set's module entries (#xywf356): a module's, by its graph and
// its path ("work golang.org/x/sys"), and its graph's, by the graph ("work", or "module <dir>"), each valued on the
// tree at hand as module_graph values it (moduleTreeValue).
const (
	moduleEntryKind      = "module"
	moduleGraphEntryKind = "module graph"
)

// moduleReadEntries are module_graph's entries as a read set's: the graph's, then each module's.
func moduleReadEntries(entries module_graph.Entries) []readEntry {
	found := []readEntry{{Kind: moduleGraphEntryKind, Path: strings.TrimPrefix(entries.Graph.Name, "go module graph ")}}
	for _, entry := range entries.Modules {
		found = append(found, readEntry{Kind: moduleEntryKind, Path: strings.TrimPrefix(entry.Name, "go module ")})
	}
	return found
}

// moduleTreeValue is a module entry's value on the tree at root, kind moduleEntryKind or moduleGraphEntryKind, named
// as moduleReadEntries names it, a module's holding what go selects of it there (goSelection). A graph that can't be
// read there, one whose selection go can't say, or a name that names none, is a value that differs from every one
// recorded, so the set misses rather than errs.
func moduleTreeValue(root, kind, name string) string {
	fields := strings.Fields(name)
	work, module := false, ""
	var rest []string
	switch {
	case len(fields) > 0 && fields[0] == "work":
		work, rest = true, fields[1:]
	case len(fields) > 1 && fields[0] == "module":
		module, rest = fields[1], fields[2:]
	default:
		return "unreadable: " + kind + " " + name + " names no module graph"
	}
	var value string
	var valueError error
	switch {
	case kind == moduleGraphEntryKind && len(rest) == 0:
		value, valueError = module_graph.GraphValue(treeFiles(root), work, module)
	case kind == moduleEntryKind && len(rest) == 1:
		selection, goSelectionError := goSelection(root, work, module)
		if goSelectionError != nil {
			return "unreadable: " + goSelectionError.Error()
		}
		value, valueError = module_graph.ModuleValue(treeFiles(root), work, module, rest[0], selection)
	default:
		return "unreadable: " + kind + " " + name + " names no module graph entry"
	}
	if valueError != nil {
		return "unreadable: " + valueError.Error()
	}
	return value
}

// moduleOutsideClosure is a read in go's module cache (under goModules), when it is a module's content that isn't
// closure's at its keyed version, "" when it is closure's, or no module's content at all. A module's content is its
// source under <path>@<version>/ and its zip and ziphash under cache/download/<path>/@v/; its go.mod, info and the
// version list there are graph loading, which reads what each module's entry's checksum lines pin, and pass, as does
// a directory on the way to either. Every other read under cache/ is refused, since what it holds isn't known to
// be no module's content. goModules spells a module's path as the module cache does, an upper-case letter as ! and its
// lower case.
func moduleOutsideClosure(goModules, read string, closure []module_graph.Module) string {
	relative := strings.TrimPrefix(read, strings.TrimSuffix(goModules, "/")+"/")
	if relative == read {
		return ""
	}
	var escaped string
	var version string
	switch {
	case strings.HasPrefix(relative, "cache/download/"):
		modulePath, file, versioned := strings.Cut(strings.TrimPrefix(relative, "cache/download/"), "/@v/")
		switch {
		case !versioned:
			return ""
		case file == "list" || strings.HasSuffix(file, ".mod") || strings.HasSuffix(file, ".info"):
			return ""
		case strings.HasSuffix(file, ".zip"):
			escaped, version = modulePath, strings.TrimSuffix(file, ".zip")
		case strings.HasSuffix(file, ".ziphash"):
			escaped, version = modulePath, strings.TrimSuffix(file, ".ziphash")
		default:
			return read
		}
	case strings.HasPrefix(relative, "cache/"):
		return read
	default:
		before, rest, versioned := strings.Cut(relative, "@")
		if !versioned {
			return ""
		}
		escaped = before
		version, _, _ = strings.Cut(rest, "/")
	}
	var modulePath strings.Builder
	for index := 0; index < len(escaped); index++ {
		if escaped[index] == '!' && index+1 < len(escaped) {
			index++
			modulePath.WriteString(strings.ToUpper(escaped[index : index+1]))
			continue
		}
		modulePath.WriteByte(escaped[index])
	}
	for _, each := range closure {
		switch {
		case each.Replace != nil && each.Replace.Version != "":
			if each.Replace.Path == modulePath.String() && each.Replace.Version == version {
				return ""
			}
		case each.Replace == nil && each.Path == modulePath.String() && each.Version == version:
			return ""
		}
	}
	return read
}

// ListedModules are the modules a product's own go list names (closure, each package's Module, repeats and main ones
// included), for a product that lists its build's packages itself rather than through a go request
// (go/internal/lowered's closure, the bridge's sources): keyed as keyInputs keys a go request's (goModuleKeying), for a
// go list run at root under environment added to toolchain's. Nil is the fallback: the product keys the go.mod and
// go.sum of each module its listing names whole, as before (#xywf356), and the build log says so once for name, the
// product or products the listing keys, with the reason, as it does for a go request.
func ListedModules(name, root string, closure []module_graph.Module, environment ...string) (*ModuleInputs, error) {
	_, values, goSettingsError := goSettings(
		root,
		toolchain.Environment(environment...),
		[]string{"GOWORK", "GOFLAGS"},
	)
	if goSettingsError != nil {
		return nil, goSettingsError
	}
	var listed []module_graph.Module
	for _, each := range closure {
		if !slices.ContainsFunc(listed, func(held module_graph.Module) bool { return held.Path == each.Path }) {
			listed = append(listed, each)
		}
	}
	modules, whole := goModuleKeying(root, ".", nil, values, listed)
	if modules == nil {
		sayKeyedWhole(name, whole)
	}
	return modules, nil
}
