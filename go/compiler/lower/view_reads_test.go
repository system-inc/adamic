package lower

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Every IR expression that holds an operand is one of viewRead's three classes, and
// TestEveryOperandIsClassedForViews finds them in go/compiler/ir's source rather than among values some
// program made, as go/internal/flow's writes_test.go does for writes (#8krmqk4), so an expression added
// to the IR fails it until someone says which. A class can turn on the value: a field read checks the
// view under a checked receiver and is NotYet under any other, and an object literal copies whole only
// with a spread. Each example is that value, and viewReadOf must give it its class.

// viewReadProgram checks text under receiver type 1, so a Property's class turns on its receiver.
var viewReadProgram = &ir.Program{CheckedFields: ir.SortedMap[string, bool]{ir.CheckedFieldKey(1, "text"): true}}

type viewReadExample struct {
	expression ir.Expression
	why        string
}

// viewChecks read each field they read through a check.
var viewChecks = []viewReadExample{
	{ir.ViewElement{}, "checks an element against its declared contract at the read"},
	{
		ir.Property{ViewReceiverTypeId: 1, Name: "text"},
		"a field a view checks under its receiver's type: emitted through the view's check (checkLazyViewReads, unemittableCheckedViewRead)",
	},
	{ir.CheckedCast{}, "reads the discriminant through the cast's own check"},
	{ir.ObjectCall{Method: "values", Checked: true}, "checks each value against the declared element at run time"},
	{ir.ObjectCall{Method: "entries", Checked: true}, "checks each value against the declared element at run time"},
	{
		ir.DynamicProperty{},
		"a dynamic read of an unknown or a Function, by the allocation's own runtime shape, never a type's claim",
	},
	{
		ir.DynamicKeyedProperty{},
		"a run-time key read of an unknown, by the allocation's own runtime shape, never a type's claim",
	},
}

// viewNotYet read fields raw, and are NotYet where their operand may hold a viewed value.
var viewNotYet = []viewReadExample{
	{ir.ParallelMap{}, "parallel workers have no checked element handout yet"},
	{
		ir.ObjectCall{Method: "values", Arguments: []ir.Expression{ir.Read{Of: ir.Array}}},
		"Object.values reads an array's elements whole",
	},
	{
		ir.ObjectCall{Method: "entries", Arguments: []ir.Expression{ir.Read{Of: ir.Array}}},
		"Object.entries reads an array's elements whole",
	},
	{ir.JsonStringify{Value: ir.Read{Of: ir.Array}}, "JSON.stringify reads an array's elements whole"},
	{ir.CollectionIterator{Collection: ir.Read{Of: ir.Array}}, "a stored array iterator has no checked handout"},
	{ir.ArrayConcat{}, "an array road whose element handouts are not checked yet"},
	{ir.ArrayFill{}, "an array road whose element handouts are not checked yet"},
	{ir.ArrayFrom{}, "an array road whose element handouts are not checked yet"},
	{ir.ArrayJoin{}, "an array road whose element handouts are not checked yet (pinned by view_widened_held_join.ts)"},
	{ir.ArrayOfScalars{}, "an array road whose element handouts are not checked yet"},
	{ir.ArrayPop{}, "an array road whose element handouts are not checked yet"},
	{ir.ArrayPush{}, "an array road whose element handouts are not checked yet"},
	{ir.ArrayReverse{}, "an array road whose element handouts are not checked yet"},
	{ir.ArraySearch{}, "an array road whose element handouts are not checked yet"},
	{ir.ArraySlice{}, "an array road whose element handouts are not checked yet"},
	{ir.ArraySort{}, "an array road whose element handouts are not checked yet"},
	{ir.ArraySplice{}, "an array road whose element handouts are not checked yet"},
	{ir.BoundMethod{}, "reads its method through raw dispatch; its registered receiver read refuses viewed reach"},
	{
		ir.Property{ViewReceiverTypeId: 2, Name: "text"},
		"a field read through a receiver type no view checks it under (checkViewWidenedReads)",
	},
	{ir.ObjectLiteral{Spread: ir.Read{}}, "copies its spread source's fields whole (checkViewCopies)"},
	{ir.ObjectCall{Method: "assign"}, "copies each source's fields whole (checkViewCopies)"},
	{
		ir.JsonEncode{},
		"reads every field of the value and of what it holds, by its schema (checkViewWidenedReads' whole-value readers)",
	},
}

// viewNoField read no field of an object operand, each with why.
var viewNoField = []viewReadExample{
	{ir.ArrayIndex{}, "reads an array's element, which is no field; a tuple's is a Property"},
	{ir.ArrayIsArray{}, "tests a value's brand"},
	{ir.ArrayLiteral{}, "a new array of the elements it's given, moved"},
	{ir.ArrayMap{}, "calls back with the elements, moved; the callback's reads are classed where they are"},
	{ir.ArrayReduce{}, "calls back with the elements, moved"},
	{ir.ArrayVisit{}, "calls back with the elements, moved"},
	{ir.Await{}, "the settled value itself"},
	{ir.Binary{}, "an operator on numbers, booleans or strings, or an identity comparison"},
	{ir.BooleanToString{}, "a boolean's spelling"},
	{ir.Box{}, "the value itself, where a union goes"},
	{ir.Call{}, "moves its arguments into the callee's parameters, where the reads are classed"},
	{ir.CallClosure{}, "moves its arguments into the closure's parameters, where the reads are classed"},
	{ir.CharacterCodeAt{}, "reads a string"},
	{ir.Coalesce{}, "one of its operands"},
	{ir.CodePoints{}, "a new array of a string's code points"},
	{ir.CollectionIterator{}, "an iterator over a Map or a Set, which holds no field a view checks"},
	{ir.Comma{}, "its operands, in order"},
	{ir.Concat{}, "a new string"},
	{ir.Conditional{}, "one of its branches"},
	{ir.Defined{}, "the value itself, checked for undefined"},
	{ir.Effects{}, "runs statements; a field read in them is a Property, classed on its own"},
	{
		ir.ErrorToString{},
		"an Error's own name and message, which the runtime made and no view claims; to_string_hint takes it only where adamic_error_is says the value is one",
	},
	{ir.FileStatus{}, "reads a path from the host"},
	{ir.GeneratorDone{}, "reads whether the generator's body finished"},
	{ir.GeneratorNext{}, "the value its body yields, moved; the body's reads are classed where they are"},
	{ir.HasAccessor{}, "tests for an accessor"},
	{ir.HasOwn{}, "tests for an own field without reading its value"},
	{ir.HasProperty{}, "tests for a field without reading its value"},
	{ir.InstanceOf{}, "tests a class chain"},
	{ir.IntlCollatorCompareValue{}, "the compare closure of the collator made right there, which no view checks"},
	{ir.IntlCollatorNew{}, "a new collator from its locale, a string, which no view checks"},
	{
		ir.IteratorNext{},
		"a hand-driven next()'s result, which the runtime builds of what the step yields, moved; the body's reads are classed where they are, and the step reads no viewed slot",
	},
	{
		ir.IterableOf{},
		"a generator where an Iterable<T> slot holds it, whose steps hand over what its body yields; it holds no field a view checks",
	},
	{ir.IsCollectionIterator{}, "tests whether a view's object is a collection's iterator"},
	{ir.IsRegExpGroups{}, "tests whether an object is a RegExp match's groups, by its shape's sentinel"},
	{ir.ObjectTag{}, "answers an object's library tag from its shape's address or its kind, and reads no field"},
	{ir.IsGenerator{}, "tests a view's object's heap kind"},
	{ir.IsMapOrSet{}, "tests a view's object's heap kind"},
	{ir.IsNull{}, "tests a reference"},
	{ir.IsUndefined{}, "tests a reference"},
	{ir.JsonDecode{}, "parses a string"},
	{
		ir.JsonStringify{},
		"a scalar or an array of scalars, or an object reference, whose fields json_objects.c reads by the allocation's own representation bytes, never a type's claim (view_widened_held_json.ts agrees with Node in TestViewWidenedRoadsHeld)",
	},
	{ir.JoinEnter{}, "compares the array's identity with the arrays being joined"},
	{ir.FunctionLength{}, "a closure's runtime source arity, not an object field"},
	{ir.Length{}, "an array's length"},
	{ir.Logical{}, "one of its operands"},
	{ir.LogicalAssignment{}, "its read is a Property and its write a SetProperty, each classed where it is"},
	{ir.MakeError{}, "a new Error from strings"},
	{ir.MapClear{}, "empties a map"},
	{ir.MapDelete{}, "removes an entry"},
	{ir.MapEntries{}, "a new array of a map's entries, moved"},
	{ir.MapForEach{}, "calls back with a map's entries, moved"},
	{ir.MapGet{}, "moves an entry's value out"},
	{ir.MapHas{}, "tests for an entry"},
	{ir.MapKeys{}, "a new array of a map's keys"},
	{ir.MapNew{}, "a new map from pairs, each pair's key and value moved"},
	{ir.MapSet{}, "moves a value in"},
	{ir.MapSize{}, "a map's size"},
	{ir.MapValues{}, "a new array of a map's values, moved"},
	{ir.MathCall{}, "a function of numbers"},
	{ir.MaybeOf{}, "a number or a boolean that may be missing"},
	{ir.MaybeToString{}, "a new string"},
	{ir.Narrow{}, "the value itself, as one member of its union"},
	{ir.NodeBufferCall{}, "a host operation on buffers, strings and numbers"},
	{ir.NodeFsFile{}, "a host operation on strings, numbers and host-made handles, which no view admits"},
	{ir.NodeHostCall{}, "a host operation on strings and numbers"},
	{ir.NumberCall{}, "a function of numbers and strings"},
	{ir.NumberFormat{}, "a new string"},
	{ir.NumberToString{}, "a new string"},
	{ir.ObjectCall{Method: "keys"}, "an object's own keys, no field's value"},
	{ir.ObjectCall{Method: "hasOwn"}, "tests for an own field without reading its value"},
	{ir.ObjectCall{Method: "is"}, "compares by SameValue"},
	{ir.ObjectCall{Method: "isFrozen"}, "tests a flag"},
	{ir.ObjectCall{Method: "freeze"}, "sets a flag on a shape a literal proves"},
	{
		ir.ObjectCall{Method: "values"},
		"unchecked only for a literal's own const binding (enumerationProven), whose fields no cast claimed; a viewed value is refused through an interface and checked through a type literal (pinned by view_widened_held_values.ts, view_widened_held_entries.ts, view_widened_held_values_checked.ts, view_widened_held_entries_checked.ts)",
	},
	{ir.ObjectKeys{}, "an object's own keys, no field's value"},
	{ir.ObjectLiteral{}, "a new object of the values it's given, moved"},
	{ir.OwnFunction{}, "tests an own property by the object's own runtime shape, never a view's claim"},
	{ir.PhantomMember{}, "a member read from a primitive"},
	{ir.PlaceholderUse{}, "the placeholder's value itself, once its readiness flag is checked (slice 5)"},
	{ir.ProcessCall{}, "a host operation on the prelude's process"},
	{ir.PromiseValue{}, "the value itself, settled"},
	{ir.ReadBinaryFile{}, "reads a path from the host"},
	{ir.ReadDirectory{}, "reads a path from the host"},
	{ir.ReadTextFile{}, "reads a path from the host"},
	{
		ir.RecordCall{},
		"a record's own entries; a fixed object seen as a record is NotYet before it lowers (pinned by view_widened_held_record.ts)",
	},
	{ir.RecordCoalesce{}, "a record's own entries"},
	{
		ir.RecordLiteral{},
		"a record's own entries; a fixed object spread into one is NotYet before it lowers (pinned by view_widened_held_record_spread.ts)",
	},
	{ir.RecordStorage{}, "tests an object's storage"},
	{ir.RegExpCall{}, "a pattern on a string"},
	{ir.RegExpGroup{}, "a match's named group, which no view claims"},
	{ir.RegExpNew{}, "a new pattern"},
	{ir.RegExpProperty{}, "a match's own field, which no view claims"},
	{ir.SetAdd{}, "moves a value in"},
	{ir.SetNew{}, "a new set of an array's elements, moved"},
	{ir.SetValues{}, "a new array of a set's elements, moved"},
	{ir.StringCall{}, "a string's method"},
	{ir.StringFromCodes{}, "a new string"},
	{ir.StringIndex{}, "reads a string"},
	{ir.StringIterator{}, "an iterator over a string"},
	{ir.StringLength{}, "reads a string"},
	{ir.ToFixed{}, "a new string"},
	{ir.Trim{}, "a new string"},
	{ir.Truthy{}, "tests a value"},
	{ir.TypeOf{}, "tests a value"},
	{ir.TypedArrayFill{}, "writes a typed array"},
	{ir.TypedArrayNew{}, "a new typed array"},
	{ir.TypedArraySet{}, "writes a typed array"},
	{ir.TypedArraySort{}, "sorts a typed array"},
	{ir.TypedArraySubarray{}, "a view of a typed array"},
	{ir.Unary{}, "an operator on a number or a boolean"},
	{
		ir.UnionToString{},
		"a scalar union's spelling; a union with an object in it is NotYet before it lowers, in String and in a template, as an object alone is (pinned by view_widened_held_union_string.ts, view_widened_held_union_template.ts, view_widened_held_string.ts, view_widened_held_template_object.ts), but for an unknown, which goes to to_string_hint and is read only by its own runtime tags and shape (UnknownKind, OwnFunction), never by a view's claim; console.log takes a string in Adamic's library, so an object passed to it doesn't type-check",
	},
	{ir.UnknownKind{}, "tests a value's own runtime tags"},
	{ir.Unwrap{}, "the value itself, checked present"},
	{ir.Utf8At{}, "reads a string"},
	{ir.Utf8Length{}, "reads a string"},
	{ir.Void{}, "evaluates its operand and reads nothing of it"},
	{ir.WeakCollectionDelete{}, "removes a key's entry by its weak handle, reading no field of the key"},
	{ir.WeakCollectionHas{}, "tests for a key's entry by its weak handle, reading no field of the key"},
	{ir.WeakCollectionNew{}, "a new WeakMap or WeakSet, holding nothing"},
	{
		ir.WeakMapGet{},
		"looks up a key's entry by its weak handle, reading no field of the key, and hands back a number, a boolean or a string",
	},
	{ir.WeakMapSet{}, "keeps a key's weak handle and a number, a boolean or a string, reading no field of either"},
	{ir.WeakOf{}, "the target's weak handle"},
	{ir.WeakSetAdd{}, "keeps a key's weak handle, reading no field of the key"},
	{ir.WeakTarget{}, "reads a weak reference"},
	{ir.WriteTextFile{}, "writes a string to the host"},
	{ir.Yield{}, "moves the value out to the consumer"},
}

func TestEveryOperandIsClassedForViews(test *testing.T) {
	test.Parallel()
	holders := irOperandHolders(test)
	name := func(expression ir.Expression) string { return reflect.TypeOf(expression).Name() }
	classed := map[string]bool{}
	for _, list := range []struct {
		class    viewRead
		named    string
		examples []viewReadExample
	}{
		{viewReadChecks, "checks the view", viewChecks},
		{viewReadsNoField, "reads no field", viewNoField},
		{viewReadNotYet, "NotYet on viewed reach", viewNotYet},
	} {
		for _, example := range list.examples {
			classed[name(example.expression)] = true
			if strings.TrimSpace(example.why) == "" {
				test.Errorf("ir.%s is listed as %s without saying why", name(example.expression), list.named)
			}
			if got := viewReadOf(viewReadProgram, example.expression); got != list.class {
				test.Errorf(
					"viewReadOf(ir.%s %+v) = %d, want %s",
					name(example.expression),
					example.expression,
					got,
					list.named,
				)
			}
		}
	}
	expressions := slices.Sorted(maps.Keys(holders))
	for _, expression := range expressions {
		if holders[expression] && !classed[expression] {
			test.Errorf(
				"ir.%s holds an operand and has no class for checked views: give it one in viewReadOf (view_reads.go) and list it in view_reads_test.go with why",
				expression,
			)
		}
	}
	for listed := range classed {
		if _, ok := holders[listed]; !ok {
			test.Errorf("ir.%s is classed but isn't an expression in go/compiler/ir", listed)
		}
	}
	operands := 0
	for _, holds := range holders {
		if holds {
			operands++
		}
	}
	test.Logf(
		"%d expressions, %d with an operand: %d examples check the view, %d read no field, %d are NotYet on viewed reach",
		len(expressions),
		operands,
		len(viewChecks),
		len(viewNoField),
		len(viewNotYet),
	)
}

// irOperandHolders is every type go/compiler/ir declares that implements ir.Expression, from its source,
// and whether one of its fields can hold an operand: an Expression or a Statement, directly or in a
// slice, an array, a pointer or an ir struct that holds one. With Expression one method, Type() Type,
// that's every type with that method, as writes_test.go's irExpressions relies on.
func irOperandHolders(test *testing.T) map[string]bool {
	test.Helper()
	// Reads: go/compiler/ir/*.go
	paths, globError := filepath.Glob("../ir/*.go")
	if globError != nil {
		test.Fatal(globError)
	}
	files := token.NewFileSet()
	var expressions []string
	structs := map[string][]ast.Expr{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(files, path, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.TypeSpec:
				if structure, ok := node.Type.(*ast.StructType); ok {
					for _, field := range structure.Fields.List {
						if len(field.Names) == 0 {
							test.Fatalf(
								"%s: ir.%s embeds a type, whose fields this enumeration can't see",
								files.Position(field.Pos()),
								node.Name.Name,
							)
						}
						structs[node.Name.Name] = append(structs[node.Name.Name], field.Type)
					}
				}
			case *ast.FuncDecl:
				if node.Recv == nil ||
					node.Name.Name != "Type" ||
					node.Type.Params.NumFields() != 0 ||
					node.Type.Results.NumFields() != 1 {
					return false
				}
				if result, ok := node.Type.Results.List[0].Type.(*ast.Ident); !ok || result.Name != "Type" {
					return false
				}
				identifier, ok := node.Recv.List[0].Type.(*ast.Ident)
				if !ok {
					test.Fatalf(
						"%s: a Type method on %T: only a value receiver is enumerated",
						files.Position(node.Pos()),
						node.Recv.List[0].Type,
					)
				}
				expressions = append(expressions, identifier.Name)
				return false
			}
			return true
		})
	}
	if len(expressions) < 100 {
		test.Fatalf("found %d expressions in ../ir: the enumeration no longer finds the IR", len(expressions))
	}
	var holds func(ast.Expr, map[string]bool) bool
	holds = func(held ast.Expr, seen map[string]bool) bool {
		switch held := held.(type) {
		case *ast.ArrayType:
			return holds(held.Elt, seen)
		case *ast.StarExpr:
			return holds(held.X, seen)
		case *ast.MapType:
			return holds(held.Key, seen) || holds(held.Value, seen)
		case *ast.Ident:
			if held.Name == "Expression" || held.Name == "Statement" {
				return true
			}
			if seen[held.Name] {
				return false
			}
			seen[held.Name] = true
			for _, field := range structs[held.Name] {
				if holds(field, seen) {
					return true
				}
			}
		}
		return false
	}
	result := map[string]bool{}
	for _, expression := range expressions {
		holder := false
		for _, field := range structs[expression] {
			holder = holder || holds(field, map[string]bool{expression: true})
		}
		result[expression] = holder
	}
	return result
}

// viewReadPins are where each rule a "reads no field" reason rests on is handed a viewed value: the
// reason names the fixture, and the fixture stops there, at stops, or lowers to the checked call its
// reason says. TestViewReadReasonsArePinned holds them, so the day such a rule loosens, the reason
// goes red here before a lying layout is read raw natively.
var viewReadPins = map[string]struct{ at, stops, checked string }{
	"view_widened_held_join.ts":            {"16:21", "join on an array of objects", ""},
	"view_widened_held_values.ts":          {"17:28", "refuses Object.values", ""},
	"view_widened_held_entries.ts":         {"17:29", "refuses Object.entries", ""},
	"view_widened_held_values_checked.ts":  {"", "", "values"},
	"view_widened_held_entries_checked.ts": {"", "", "entries"},
	"view_widened_held_record.ts": {
		"17:15",
		"seen as Record<string, string> (fixed objects and records have different storage",
		"",
	},
	"view_widened_held_record_spread.ts":   {"17:45", "a spread into record storage from a fixed object", ""},
	"view_widened_held_union_string.ts":    {"17:28", "String conversion of an object", ""},
	"view_widened_held_union_template.ts":  {"17:26", "a template interpolating a union with an object", ""},
	"view_widened_held_string.ts":          {"16:28", "String conversion of an object", ""},
	"view_widened_held_template_object.ts": {"16:26", "a template interpolating an object", ""},
}

func TestViewReadReasonsArePinned(test *testing.T) {
	test.Parallel()
	named := map[string]bool{}
	for _, example := range append(append([]viewReadExample{}, viewNoField...), viewNotYet...) {
		rests := strings.Contains(example.why, "before it lowers") || strings.Contains(example.why, "const binding")
		_, pinned, found := strings.Cut(example.why, "(pinned by ")
		if rests && !found {
			test.Errorf(
				"ir.%s's reason rests on another rule and names no pin: %q",
				reflect.TypeOf(example.expression).Name(),
				example.why,
			)
		}
		if !found {
			continue
		}
		pinned, _, _ = strings.Cut(pinned, ")")
		for _, file := range strings.Split(pinned, ", ") {
			named[file] = true
			if _, ok := viewReadPins[file]; !ok {
				test.Errorf(
					"ir.%s's reason names %s, which viewReadPins doesn't hold",
					reflect.TypeOf(example.expression).Name(),
					file,
				)
			}
		}
	}
	for file, pin := range viewReadPins {
		test.Run(file, func(test *testing.T) {
			test.Parallel()
			if !named[file] {
				test.Fatalf("%s pins no reason", file)
			}
			source, readError := os.ReadFile(filepath.Join("../../tests/oracle/testdata/reland_refused", file))
			if readError != nil {
				test.Fatal(readError)
			}
			program, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
			if pin.checked == "" {
				if lowerSourceAsError == nil ||
					!strings.Contains(lowerSourceAsError.Error(), "main.ts:"+pin.at+":") ||
					!strings.Contains(lowerSourceAsError.Error(), pin.stops) {
					test.Fatalf("want it stopped at %s by %q, got %v", pin.at, pin.stops, lowerSourceAsError)
				}
				return
			}
			if lowerSourceAsError != nil {
				test.Fatalf("want it lowered to a checked Object.%s, got %v", pin.checked, lowerSourceAsError)
			}
			checked := false
			inspect := func(node any) bool {
				call, isCall := node.(ir.ObjectCall)
				checked = checked || isCall && call.Method == pin.checked && call.Checked
				return true
			}
			walk(program.Main, inspect)
			for _, function := range program.Functions {
				walk(function.Body, inspect)
			}
			if !checked {
				test.Fatalf("want a checked Object.%s, lowered without one", pin.checked)
			}
		})
	}
}
