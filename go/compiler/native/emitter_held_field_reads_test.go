package native

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fieldNaming is every IR struct that names an object or a field, and whether native's read of it can follow a
// bare number as an address. A struct that reads a named field as a union goes through holdBoxed
// (emitter_held_field_reads.go); every other says why it can't.
var fieldNaming = map[string]string{
	"Property":          "guarded where its type is a union; any other type is read as what the checker proved",
	"Binding":           "guarded where the local it declares is a union: a for-of tuple pattern's name",
	"LogicalAssignment": "guarded where the field is stored as a union: ||=, &&= and ??= load the slot they write back",

	"CheckedCast":            "reads a discriminant as its own declared kind, a number, a boolean or a string",
	"DynamicProperty":        "boxes by the slot's kind (union.c), so a bare number comes back a box",
	"DynamicKeyedProperty":   "boxes by the slot's kind (union.c), so a bare number comes back a box",
	"HasProperty":            "asks whether the field is there, never its value",
	"HasOwn":                 "asks whether the field is there, never its value",
	"HasAccessor":            "asks which accessor a class has, never a field's value",
	"BoundMethod":            "reads a method, a closure",
	"OwnFunction":            "reads a function the object holds, a closure",
	"PhantomMember":          "reads a member no object holds: the answer is undefined",
	"RegExpGroup":            "reads a match's capture groups, which hold strings",
	"RegExpProperty":         "reads a regex's own field as its declared type",
	"RegExpReplacementGroup": "reads a capture group's text",
	"ObjectLiteral":          "writes the fields",

	"DynamicKeyedStop":     "names a stop's words",
	"DynamicKeyedFunction": "names a function",
	"NativeType":           "names a type",
	"Delegate":             "names a method",
	"Function":             "names a function",
	"GeneratedType":        "names a type",
	"generatedTypeWire":    "names a type",
	"Export":               "names an export",
	"Class":                "declares a class's fields",
	"Accessor":             "names an accessor",
	"Local":                "names a variable",
	"Field":                "writes a field's value",
	"Method":               "names a method",
	"JsonDecodeNode":       "writes the fields of the object it makes",
	"JsonDecodeField":      "names a decoded field",
	"JsonSchema":           "describes what JSON.stringify and decode walk, which box by the slot's kind",
	"Labeled":              "names a label",
	"ViewContract":         "describes a checked view, read through viewField, which boxes by the slot's kind",
	"ViewArrayUse":         "uses an array through a checked view, never a field's slot",
	"JsonField":            "describes a JSON.stringify schema, read by the slot's kind (json_objects.c)",

	"SetProperty":          "writes a field",
	"MakeError":            "writes an Error's fields",
	"DispatchCheck":        "checks a method table, reading no field's value",
	"ObjectKeys":           "reads the names, never a value",
	"ForOf":                "a tuple pattern's names are Bindings, guarded there",
	"RecordEntry":          "reads a record's entry, held in the record's own storage by its own kind",
	"RecordCoalesce":       "reads a record's entry, held in the record's own storage by its own kind",
	"LibraryGlobal":        "names a global",
	"NodeHostCall":         "names a host's member, a function the runtime has",
	"RegExpProgram":        "holds a compiled pattern",
	"MapNew":               "makes a map, whose entries hold their own declared types",
	"MapGet":               "reads a map's entry, held as the map's declared type",
	"MapSet":               "writes a map's entry",
	"MapHas":               "asks whether a key is there",
	"MapDelete":            "removes a map's entry",
	"MapKeys":              "reads a map's keys, held as the map's declared type",
	"MapForEach":           "walks a map's entries, held as the map's declared types",
	"CollectionIterator":   "walks a map's or set's entries, held as their declared types",
	"WeakMapGet":           "reads a weak map's entry, held as the map's declared type",
	"WeakMapSet":           "writes a weak map's entry",
	"WeakSetAdd":           "writes a weak set's entry",
	"WeakCollectionNew":    "makes an empty weak collection",
	"WeakCollectionHas":    "asks whether a key is there",
	"WeakCollectionDelete": "removes a weak collection's entry",
	"mapEntry":             "encodes the IR, and is no operation",
	"floatBits":            "encodes the IR, and is no operation",
	"ViewFieldContract":    "describes a checked view's field",
}

// fieldStoring is every IR struct among those that stores into an object's field, and whether native asks how the
// object holds it first. A store into a slot another way than the object holds it frees bits that aren't an address.
var fieldStoring = map[string]string{
	"SetProperty": "asked (writeProperty): a plain write, a compound one, ++, a keyed write, a destructuring " +
		"target, a class field's initializer and an accessor's store are each this statement",
	"LogicalAssignment": "asked where it writes a field: ||=, &&= and ??=",
	"ObjectLiteral": "a fresh object takes its own shape, and a spread's copy with a field replaced is built as " +
		"it runs, by the value's kind (object_spread.c)",
	"Field":          "a literal's own field, stored as ObjectLiteral says",
	"MakeError":      "writes a fresh Error's own fields",
	"JsonDecodeNode": "writes the fields of the object it makes, whose shape is built from the same schema",
	"RecordCoalesce": "stores into a record, whose values are all one kind",
	"MapSet":         "stores a map's entry, held as the map's declared type",
	"WeakMapSet":     "stores a weak map's entry, held as the map's declared type",
	"WeakSetAdd":     "stores a weak set's entry",
}

// fieldNotStoring is every other one: none stores into a field.
var fieldNotStoring = []string{
	"Accessor", "BoundMethod", "CheckedCast", "Binding", "Class", "CollectionIterator", "Delegate", "DispatchCheck",
	"DynamicKeyedFunction", "DynamicKeyedProperty", "DynamicKeyedStop", "DynamicProperty", "Export", "ForOf",
	"Function", "GeneratedType", "HasAccessor", "HasOwn", "HasProperty", "JsonDecodeField", "JsonField",
	"JsonSchema", "Labeled", "LibraryGlobal", "Local", "MapDelete", "MapForEach", "MapGet", "MapHas", "MapKeys",
	"MapNew", "Method", "NativeType", "NodeHostCall", "ObjectKeys", "OwnFunction", "PhantomMember", "Property",
	"RecordEntry", "RegExpGroup", "RegExpProgram", "RegExpProperty", "RegExpReplacementGroup", "ViewArrayUse",
	"ViewContract", "ViewFieldContract", "WeakCollectionDelete", "WeakCollectionHas", "WeakCollectionNew",
	"WeakMapGet", "floatBits", "generatedTypeWire", "mapEntry",
}

// fieldNamingMembers are the member names a struct names a field or an object by.
var fieldNamingMembers = []string{
	"Name", "Field", "Key", "Keys", "Names", "KeyNames", "Property", "Member", "Discriminant", "Object", "Pattern",
	"Fields",
}

// A new IR operation that names a field or an object fails here until someone says whether native's read of it
// is guarded, whether it stores into a field, and why.
func TestEveryIrFieldReadIsDecided(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/ir/*
	directory := filepath.Join("..", "ir")
	entries, readError := os.ReadDir(directory)
	if readError != nil {
		test.Fatal(readError)
	}
	found := map[string]bool{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, parseError := parser.ParseFile(token.NewFileSet(), filepath.Join(directory, entry.Name()), nil, 0)
		if parseError != nil {
			test.Fatal(parseError)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			declared, ok := node.(*ast.TypeSpec)
			if !ok {
				return true
			}
			structure, ok := declared.Type.(*ast.StructType)
			if !ok {
				return true
			}
			for _, member := range structure.Fields.List {
				for _, name := range member.Names {
					if slices.Contains(fieldNamingMembers, name.Name) {
						found[declared.Name.Name] = true
					}
				}
			}
			return true
		})
	}
	for name := range found {
		if _, decided := fieldNaming[name]; !decided {
			test.Errorf("ir.%s names a field or an object: say whether native's read of it is guarded", name)
		}
	}
	for name := range found {
		if _, storing := fieldStoring[name]; storing == slices.Contains(fieldNotStoring, name) {
			test.Errorf("ir.%s names a field or an object: say in one list whether it stores into a field", name)
		}
	}
	for name := range fieldNaming {
		if !found[name] {
			test.Errorf("fieldNaming lists ir.%s, which names no field or object", name)
		}
	}
}

// runtimeHeldFieldKinds is every name the runtime's own shapes hold, with each kind they hold it as, read out of its
// sources, so a shape added there can't go unasked.
func TestRuntimeHeldFieldKindsAreListed(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/native_runtime/c/*
	named := kindsInRuntime(test)
	if !maps.Equal(named, runtimeHeldFieldKinds) {
		test.Errorf("runtimeHeldFieldKinds isn't what the runtime's shapes hold, which is %#v", named)
	}
}

// runtimeShapesBuiltAsItRuns are the files that build a shape's kinds while the program runs, so its names can't
// be read out here, and why that needs no name in runtimeHeldFieldKinds.
var runtimeShapesBuiltAsItRuns = map[string]string{
	"object_spread.c":           "copies the kinds of the shapes it spreads, each declared",
	"regexp_compile_bytecode.c": "named capture groups, every one a reference",
	"regexp_compile_runtime.c":  "a regex's named groups and its #compiler, every one a reference",
}

// kindsInRuntime is each name a shape initializer in the runtime's sources holds, with the kinds it holds it as.
func kindsInRuntime(test *testing.T) map[string]uint8 {
	test.Helper()
	paths, globError := filepath.Glob(filepath.Join("..", "native_runtime", "c", "*.[ch]"))
	if globError != nil || len(paths) == 0 {
		test.Fatal("no runtime sources", globError)
	}
	held := map[string]uint8{}
	for _, path := range paths {
		source, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		tokens, tokensError := cTokens(strings.ReplaceAll(string(source), "\\\n", "  "))
		if tokensError != nil {
			test.Fatal(path, tokensError)
		}
		for index := range tokens {
			for _, shape := range shapeInitializers(tokens, index) {
				elements := initializerElements(shape)
				if len(elements) < 5 || elements[4][0].text == "NULL" {
					continue
				}
				names := arrayElements(tokens, index, elements[1])
				kinds := arrayElements(tokens, index, elements[4])
				if names == nil || kinds == nil || len(names) != len(kinds) {
					if runtimeShapesBuiltAsItRuns[filepath.Base(path)] == "" {
						last := shape[len(shape)-1].text
						test.Errorf("%s: a shape whose names and kinds can't be read: %s", path, last)
					}
					continue
				}
				for position, kind := range kinds {
					name, unquoteError := strconv.Unquote(names[position][0].text)
					if unquoteError != nil {
						test.Fatal(path, unquoteError)
					}
					bit, known := heldKindBits[kind[0].text]
					if !known {
						test.Fatalf("%s: a slot kind this doesn't know: %s", path, kind[0].text)
					}
					held[name] |= bit
				}
			}
		}
	}
	return held
}

// shapeInitializers is the braces' contents of each adamic_shape initialized at tokens[index]: one for a shape or
// a compound literal, one for each element of an array of shapes, and none elsewhere.
func shapeInitializers(tokens []cToken, index int) [][]cToken {
	at := func(position int) string {
		if position >= len(tokens) {
			return ""
		}
		return tokens[position].text
	}
	if tokens[index].text != "adamic_shape" {
		return nil
	}
	open, array := 0, false
	switch {
	case at(index+1) == ")" && at(index+2) == "{":
		open = index + 2
	case at(index+2) == "=" && at(index+3) == "{":
		open = index + 3
	case at(index+2) == "[":
		position := index + 3
		for at(position) != "]" && at(position) != "" {
			position++
		}
		if at(position+1) != "=" || at(position+2) != "{" {
			return nil
		}
		open, array = position+2, true
	default:
		return nil
	}
	contents := tokens[open+1 : closingBrace(tokens, open)]
	if !array {
		return [][]cToken{contents}
	}
	var shapes [][]cToken
	for _, element := range initializerElements(contents) {
		if len(element) > 1 && element[0].text == "{" {
			shapes = append(shapes, element[1:len(element)-1])
		}
	}
	return shapes
}

// arrayElements is the elements of the array an initializer's element names, as name or name[k], declared last
// before tokens[before], or nil where there's no such declaration.
func arrayElements(tokens []cToken, before int, element []cToken) [][]cToken {
	for index := before - 1; index >= 0; index-- {
		if tokens[index].text != element[0].text || index+1 >= len(tokens) || tokens[index+1].text != "[" {
			continue
		}
		position := index + 1
		for position < len(tokens) && tokens[position].text == "[" {
			for position < len(tokens) && tokens[position].text != "]" {
				position++
			}
			position++
		}
		if position+1 >= len(tokens) || tokens[position].text != "=" || tokens[position+1].text != "{" {
			continue
		}
		elements := initializerElements(tokens[position+2 : closingBrace(tokens, position+1)])
		if len(element) == 4 && element[1].text == "[" {
			row, rowError := strconv.Atoi(element[2].text)
			if rowError != nil || row >= len(elements) || len(elements[row]) < 2 {
				return nil
			}
			return initializerElements(elements[row][1 : len(elements[row])-1])
		}
		return elements
	}
	return nil
}
