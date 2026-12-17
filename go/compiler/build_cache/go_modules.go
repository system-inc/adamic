package build_cache

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// treeFiles reads the files of the tree at root for module_graph, by paths relative to it: a file git doesn't track (in
// a checkout; an unpacked source tracks everything) reads as not there, as treeValue reads one.
func treeFiles(root string) module_graph.Reader {
	return func(name string) ([]byte, bool, error) {
		path := filepath.Join(root, filepath.FromSlash(name))
		content, readError := os.ReadFile(path)
		if errors.Is(readError, fs.ErrNotExist) {
			return nil, false, nil
		}
		if readError != nil {
			return nil, false, readError
		}
		return content, Tracked(root, path, false), nil
	}
}

// moduleEntries are modules' entries valued on the tree at root: a listed closure's by module_graph.Value, declared
// modules' by module_graph.Declared.
func moduleEntries(root string, modules ModuleInputs) (module_graph.Entries, error) {
	if modules.Closure == nil {
		return module_graph.Declared(treeFiles(root), modules.Work, modules.Module, modules.Declared)
	}
	return module_graph.Value(treeFiles(root), modules.Work, modules.Module, modules.Closure)
}

// goModuleKeying is how a go request's key holds the modules its build reaches (#xywf356): by their entries, the
// ModuleInputs returned, or by go.mod and go.sum whole, with the reason, when the tree's files can't stand for what go
// builds with. module is the request's module, a directory relative to root; arguments its go arguments; values what
// go env reported under its environment (`GOWORK`, `GOFLAGS`); closure the modules its go list -deps names. Whole is
// today's key, so every fallback is as sound as before it:
//   - -modfile, which builds with a go.mod the graph doesn't hold (plan 3.10);
//   - -mod=mod, under which go may change the requirements it builds with, and any vendor mode, -mod=vendor or a
//     vendor/modules.txt where go looks for one, which builds from the vendored copies (plan 3.9, 3.10);
//   - a `GOWORK` naming a go.work of the tree other than its root's, which the graph doesn't read;
//   - anything module_graph.Value refuses: a graph it can't read whole in the tree, main modules that aren't the
//     tree's go.work's members (plan 3.7, as a `GOWORK` outside the tree can make them), a replacement the tree doesn't
//     state, or a selection its go.mod files don't pin (plan 3.1).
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
// as moduleReadEntries names it. A graph that can't be read there, or a name that names none, is a value that differs
// from every one recorded, so the set misses rather than errs.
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
		value, valueError = module_graph.ModuleValue(treeFiles(root), work, module, rest[0])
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
