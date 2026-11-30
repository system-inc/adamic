package lower

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// sentinelArrayReaders names every IR node with an `Array Expression` field that sentinelWriteReceiver doesn't
// count as a write, each with why it leaves its receiver as it was. A node the pass doesn't name reads as no
// write, so checkSentinelWrites would admit a shared array that node changes: the source test below keeps the
// switch and this list together over the IR, as TestCallTargetReadersLower keeps CallClosure's readers.
var sentinelArrayReaders = map[string]string{
	"Length":             "reads the receiver's length",
	"ArrayIndex":         "reads one element",
	"ArraySearch":        "indexOf, lastIndexOf and includes read the elements",
	"ArrayConcat":        "builds a new array of every one's elements, reading the receiver",
	"ArrayReduce":        "hands each element to the callback, whose own writes are their own nodes",
	"ArrayMap":           "builds a new array from the callback's results, whose own writes are their own nodes",
	"ArrayVisit":         "hands each element to the callback, whose own writes are their own nodes",
	"ArraySlice":         "copies a range into a new array",
	"ArrayJoin":          "reads the elements into a string",
	"RegExpProperty":     "reads a match result's metadata",
	"TypedArrayFill":     "writes a typed array, whose storage an ordinary array allocation never becomes, as sentinelWriteReceiver leaves typed arrays out",
	"TypedArraySort":     "writes a typed array, whose storage an ordinary array allocation never becomes, as sentinelWriteReceiver leaves typed arrays out",
	"TypedArraySet":      "writes a typed array, whose storage an ordinary array allocation never becomes, as sentinelWriteReceiver leaves typed arrays out",
	"TypedArraySubarray": "makes a view over a typed array's storage",
	"ViewElement":        "checks one element at the read that hands it out",
	"ViewArrayUse":       "keeps an unsupported array road's source for its own check, writing nothing",
	"ArrayOfScalars":     "tests whether every element is a scalar",
	"JoinEnter":          "pushes the array onto V8's join stack, never into it, keeping only its identity",
}

// TestSentinelWriteReceiverNamesEveryArrayWriter reads internal/ir's sources for every node with an
// `Array Expression` field and fails unless each is a case of sentinelWriteReceiver's switch or a reader named
// in sentinelArrayReaders, never both, so a new IR node that writes an array has to be named in the switch.
func TestSentinelWriteReceiverNamesEveryArrayWriter(t *testing.T) {
	t.Parallel()
	files := token.NewFileSet()
	holders := map[string]bool{}
	sources, err := filepath.Glob(filepath.Join("..", "ir", "*.go"))
	if err != nil || len(sources) == 0 {
		t.Fatalf("no internal/ir sources to read (%v)", err)
	}
	for _, source := range sources {
		if strings.HasSuffix(source, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(files, source, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			spec, isType := node.(*ast.TypeSpec)
			if !isType {
				return true
			}
			structure, isStruct := spec.Type.(*ast.StructType)
			if !isStruct {
				return true
			}
			for _, field := range structure.Fields.List {
				kind, isIdent := field.Type.(*ast.Ident)
				if !isIdent || kind.Name != "Expression" {
					continue
				}
				for _, name := range field.Names {
					if name.Name == "Array" {
						holders[spec.Name.Name] = true
					}
				}
			}
			return true
		})
	}
	for _, holder := range []string{"ArrayPush", "ArrayReverse", "SetIndex", "Length"} {
		if !holders[holder] {
			t.Fatalf("internal/ir's %s isn't read as holding an array (read %v), so the walk below proves nothing", holder, slices.Sorted(maps.Keys(holders)))
		}
	}
	file, err := parser.ParseFile(files, "sentinel_writes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	writers := map[string]bool{}
	for _, declaration := range file.Decls {
		function, isFunction := declaration.(*ast.FuncDecl)
		if !isFunction || function.Name.Name != "sentinelWriteReceiver" {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			clause, isClause := node.(*ast.CaseClause)
			if !isClause {
				return true
			}
			for _, expression := range clause.List {
				if selector, isSelector := expression.(*ast.SelectorExpr); isSelector {
					writers[selector.Sel.Name] = true
				}
			}
			return true
		})
	}
	if !writers["ArrayPush"] || !writers["SetIndex"] {
		t.Fatalf("sentinelWriteReceiver's switch isn't read (cases %v), so the walk below proves nothing", slices.Sorted(maps.Keys(writers)))
	}
	for _, holder := range slices.Sorted(maps.Keys(holders)) {
		why, reads := sentinelArrayReaders[holder]
		switch {
		case writers[holder] && reads:
			t.Errorf("ir.%s is both a case of sentinelWriteReceiver and a reader (%s); it's one or the other", holder, why)
		case !writers[holder] && !reads:
			t.Errorf("ir.%s holds an array that sentinelWriteReceiver doesn't name: if it writes the array, add it to the switch; if not, name it in sentinelArrayReaders with why", holder)
		}
	}
	for _, reader := range slices.Sorted(maps.Keys(sentinelArrayReaders)) {
		if !holders[reader] {
			t.Errorf("sentinelArrayReaders names ir.%s, which holds no Array field any more", reader)
		}
	}
}
