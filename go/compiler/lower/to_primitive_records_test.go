package lower

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// plainMethods asks whether any record may hold a function, by the record-making nodes it names:
// RecordLiteral, RecordCall, RecordCoalesce and a record ObjectLiteral (lowering_to_primitive.go). That list is
// kept by hand beside the IR (Lower's should on #09dvwny), so this holds it to where records are made:
// every native call of a record factory sits in an emitter of a node the list names. A new emitter that
// makes a record goes red here until plainMethods judges its node too. The runtime makes none of its
// own; record.c defines the factories and delegates the default size. Mutant: a name dropped from
// recordMakers, which this names.
func TestPlainMethodsKnowEveryRecordMaker(test *testing.T) {
	test.Parallel()
	// Each emitter that makes a record, and the node plainMethods judges for it.
	recordMakers := map[string]string{
		"dictionaryLiteral": "ir.RecordLiteral",
		"recordLiteral":     "a record ir.ObjectLiteral",
	}
	// A graph record is made by its own factory (#1vb0x5s), in the same emitters.
	maker := regexp.MustCompile(`adamic_record_new(?:_capacity|_graph)?\(`)
	found := map[string]bool{}
	// Reads: go/compiler/native/*.go
	sources, globError := filepath.Glob(filepath.Join("..", "native", "*.go"))
	if globError != nil {
		test.Fatal(globError)
	}
	for _, path := range sources {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		source, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		total := len(maker.FindAll(source, -1))
		if total == 0 {
			continue
		}
		files := token.NewFileSet()
		file, parseFileError := parser.ParseFile(files, path, source, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		inside := 0
		for _, declaration := range file.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction {
				continue
			}
			body := string(source[files.Position(function.Pos()).Offset:files.Position(function.End()).Offset])
			count := len(maker.FindAllString(body, -1))
			if count == 0 {
				continue
			}
			inside += count
			if _, known := recordMakers[function.Name.Name]; !known {
				test.Errorf("%s: %s makes a record, and plainMethods doesn't judge its node", path, function.Name.Name)
			}
			found[function.Name.Name] = true
		}
		if inside != total {
			test.Errorf("%s: %d of %d record makers sit outside any function", path, total-inside, total)
		}
	}
	for name, node := range recordMakers {
		if !found[name] {
			test.Errorf("%s (%s) no longer makes a record; drop it here and check plainMethods", name, node)
		}
	}
	// Reads: go/compiler/native_runtime/c/*.c
	runtime, globError := filepath.Glob(filepath.Join("..", "native_runtime", "c", "*.c"))
	if globError != nil {
		test.Fatal(globError)
	}
	for _, path := range runtime {
		source, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		calls := len(maker.FindAll(source, -1))
		if filepath.Base(path) == "record.c" {
			calls -= 4 // three definitions (new, new_capacity, new_graph) and the default-size delegation
		}
		if calls != 0 {
			test.Errorf("%s makes records of its own (%d), which plainMethods can't see", path, calls)
		}
	}
	if len(sources) == 0 || len(runtime) == 0 {
		test.Fatalf("read no emitter or runtime source (%d, %d)", len(sources), len(runtime))
	}
}
