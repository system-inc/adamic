package lower

import (
	"path"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/compiler/load"
)

// Register only members with real lowering and runtime support. Host units add
// their names during init; the default is a named NotYet, never erased code.
var implementedNodeMembers = map[string]bool{
	"node:console.Console.log":   true,
	"node:console.Console.error": true,
	"node:console.console":       true,
}

func RegisterNodeLibraryMembers(names ...string) {
	for _, name := range names {
		implementedNodeMembers[name] = true
	}
}

// nodeLibraryName is the name a Node library declaration is registered by: its module, the classes
// and interfaces it's declared in, and its own name, as node:perf_hooks.Performance.timeOrigin. It's
// empty for a symbol no Node library file declares, or a module.
func nodeLibraryName(symbol *ast.Symbol) string {
	if symbol == nil {
		return ""
	}
	for _, declaration := range symbol.Declarations() {
		file := ast.GetSourceFileOfNode(declaration)
		if !load.IsNodeLibrary(file) {
			continue
		}
		if declaration.Kind == ast.KindModuleDeclaration {
			return ""
		}
		module := ""
		owners := []string{}
		for parent := declaration.Parent; parent != nil; parent = parent.Parent {
			if (parent.Kind == ast.KindClassDeclaration || parent.Kind == ast.KindInterfaceDeclaration) &&
				parent.Name() != nil {
				owners = append([]string{parent.Name().Text()}, owners...)
			}
			if parent.Kind == ast.KindModuleDeclaration &&
				parent.Name() != nil &&
				parent.Name().Kind == ast.KindStringLiteral {
				module = parent.Name().Text()
				break
			}
		}
		if module == "" {
			module = strings.TrimSuffix(path.Base(file.FileName().AsString()), ".d.ts")
		}
		if !strings.HasPrefix(module, "node:") {
			module = "node:" + module
		}
		return strings.Join(append([]string{module}, append(owners, symbol.Name())...), ".")
	}
	return ""
}

// nodeHostViewDepth bounds how far nodeHostViewReach follows a view into its members' types, and
// nodeHostViewTooDeep starts what it reaches when it stops there, naming the type it stopped at.
const (
	nodeHostViewDepth   = 8
	nodeHostViewTooDeep = "past the depth the view check follows, at "
	nodeHostViewOpaque  = "an opaque view of "
	nodeHostViewMethod  = "a host method, "
)

// nodeHostSlotMethods are the registered host methods the runtime shape holds as slots, keyed by the
// host type's name and the member's, so a view the program declares reads them where the host put them:
// node_process.c's performance object and node_fs_watch_impl.h's fs_watcher_shape ({close, on}, which
// tsc's FsWatchWorkerWatcher view reads), each fields.go's row. An FSWatcher's on is keyed by FSWatcher,
// the type that holds it, never by InternalEventEmitter, which declares it for ChildProcess too, whose
// shape has no on. Every other registered host method is lowered only where it's called on its own type.
var nodeHostSlotMethods = map[string]bool{
	"node:perf_hooks.Performance.now":           true,
	"node:perf_hooks.Performance.mark":          true,
	"node:perf_hooks.Performance.measure":       true,
	"node:perf_hooks.Performance.clearMarks":    true,
	"node:perf_hooks.Performance.clearMeasures": true,
	"node:fs.FSWatcher.close":                   true,
	"node:fs.FSWatcher.on":                      true,
}

// parameter distinguishes the opaque-view policy of a callback's incoming values from the
// existing result policy. Keep both in the seen key: visiting one must not suppress the other.
type nodeHostViewPair struct {
	own, view *checker.Type
	parameter bool
}

// nodeHostViewKey is a value type and the view it's seen through, as nodeHostViews keys them. It's a
// named struct, not a [2]*checker.Type, so the latent census's state copy (measure/typescript/census/latent/
// state_copy) copies it field by field, as it copies the lowering's other state.
type nodeHostViewKey struct{ own, view *checker.Type }

func init() { refusalRules.register(800, "nodeLibraryRefusal", (*lowering).nodeLibraryRefusal) }
