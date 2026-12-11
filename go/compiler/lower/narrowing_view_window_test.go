package lower

import (
	goast "go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// A narrowing view registered inside a proof's window keeps no slot once the window closes, so the next view
// appended at its index, a predicate's nil here, stays Unknown rather than being read as the old view's resolved
// slot with its values gone (Adamic's must on #ga8cxre). No program reaches narrowedCheckedViews inside castRoad's
// window today, so the window is driven directly. Mutant (narrowing-view-origins.mutants.md): closeViewWindow
// leaves the narrowing bookkeeping as it was, and the predicate's nil is dropped.
func TestNarrowingViewSlotsCloseWithTheirWindow(test *testing.T) {
	test.Parallel()
	lowering := &lowering{result: &ir.Program{}}
	window := lowering.openViewWindow()
	key := narrowedCheckedViewKey{}
	read := &ast.Node{}
	lowering.narrowingOrigins.made()
	lowering.narrowedCheckedViewsDone = map[narrowedCheckedViewKey]bool{key: true}
	lowering.result.ViewOrigins = append(lowering.result.ViewOrigins, nil)
	lowering.narrowingSlot(key, len(lowering.result.ViewOrigins)-1)
	lowering.narrowingOrigins.keys[read] = []narrowedCheckedViewKey{key}
	lowering.narrowingOrigins.sites[key] = []*ast.Node{read}
	lowering.narrowingOrigin(read, ir.NumberConstant{Value: 1})
	lowering.closeViewWindow(window)
	if _, kept := lowering.narrowingOrigins.slots[key]; kept ||
		lowering.narrowedCheckedViewsDone[key] ||
		len(lowering.narrowingOrigins.keys) != 0 {
		test.Fatalf(
			"want the window's narrowing view gone, got slots %v, done %v, keys %d",
			lowering.narrowingOrigins.slots,
			lowering.narrowedCheckedViewsDone,
			len(lowering.narrowingOrigins.keys),
		)
	}
	// A predicate's view, registered after with no value, takes the same index.
	lowering.result.ViewOrigins = append(lowering.result.ViewOrigins, nil)
	if origins := lowering.viewOrigins(lowering.result, 0, 0); len(origins) != 1 || origins[0] != nil {
		test.Fatalf("want the predicate's nil kept, Unknown, got %v", origins)
	}
}

// ViewOrigins and ViewNarrowings are cut only by closeViewWindow, which takes back the narrowing views' slots with
// them. A cut anywhere else would leave a slot naming an index some later view takes.
func TestViewOriginsAreCutOnlyByTheViewWindow(test *testing.T) {
	test.Parallel()
	entries, readDirectoryError := os.ReadDir(".")
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	files := token.NewFileSet()
	var cuts []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(files, entry.Name(), nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		for _, declaration := range file.Decls {
			function, isFunction := declaration.(*goast.FuncDecl)
			if !isFunction || function.Body == nil || function.Name.Name == "closeViewWindow" {
				continue
			}
			goast.Inspect(function.Body, func(node goast.Node) bool {
				slice, isSlice := node.(*goast.SliceExpr)
				if !isSlice {
					return true
				}
				if selector, isSelector := slice.X.(*goast.SelectorExpr); isSelector &&
					(selector.Sel.Name == "ViewOrigins" || selector.Sel.Name == "ViewNarrowings") {
					position := files.Position(slice.Pos())
					cuts = append(cuts, position.Filename+":"+strconv.Itoa(position.Line)+" in "+function.Name.Name)
				}
				return true
			})
		}
	}
	if len(cuts) != 0 {
		test.Fatalf("ViewOrigins or ViewNarrowings cut outside closeViewWindow: %v", cuts)
	}
}
