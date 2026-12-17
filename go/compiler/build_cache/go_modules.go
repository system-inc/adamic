package build_cache

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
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

// moduleEntries are modules' entries valued on the tree at root (module_graph.Value).
func moduleEntries(root string, modules ModuleInputs) (module_graph.Entries, error) {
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
// go.sum whole, and why: on standard error, which a test's output carries, and in $ADAMIC_BUILD_LOG.
func sayKeyedWhole(name, reason string) {
	if _, said := keyedWhole.LoadOrStore(name+"\x00"+reason, true); said {
		return
	}
	// Ignored: the line is for a reader of the output, and the key it explains is the same whatever the write did.
	fmt.Fprintf(os.Stderr, "build_cache: %s keys go.mod and go.sum whole: %s\n", name, reason)
	note("modules %s keyed whole: %s", name, reason)
}
