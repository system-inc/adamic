// Package split proves which closed-program functions can cross a Wasm boundary.
package split

import (
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Function is one decision. Index identifies the original IR function.
type Function struct {
	Index    int
	Name     string
	Position ir.SourcePosition
	Eligible bool
	Reason   string
	Entry    bool
}

type roots map[int]bool

// add puts from's roots in into and says whether any was new.
//
// Mutates: into is the may set the caller grows to its fixed point, which this adds from's roots to.
func add(into, from roots) bool {
	changed := false
	for root := range from {
		if !into[root] {
			into[root] = true
			changed = true
		}
	}
	return changed
}
func reference(valueType ir.Type) bool { return valueType.IsReference() && valueType != ir.String }

// summarize works out every local's aliases and contents and every function's returns and writes,
// the may sets Analyze judges each function by.
func summarize(program *ir.Program) *analysis {
	functionCount := len(program.Functions)
	analysis := &analysis{
		program:  program,
		aliases:  make([]roots, len(program.Locals)),
		contents: make([]roots, len(program.Locals)),
		returns:  make([]roots, functionCount),
		writes:   make([]roots, functionCount),
		edges:    make([][]int, functionCount),
		direct:   make([]string, functionCount),
		globals:  roots{},
	}
	for index, local := range program.Locals {
		analysis.aliases[index] = roots{}
		analysis.contents[index] = roots{}
		if reference(local.Type) {
			analysis.aliases[index][index] = true
			if local.Global {
				analysis.contents[index][index] = true
			}
		}
	}
	for index, function := range program.Functions {
		analysis.returns[index], analysis.writes[index] = roots{}, roots{}
		for _, parameter := range function.Parameters {
			if reference(program.Locals[parameter].Type) {
				analysis.aliases[parameter][parameter] = true
				analysis.contents[parameter][parameter] = true
			}
		}
	}
	// Alias and mutation summaries are may sets. Revisit recursive calls, joins,
	// captures and globals until no origin or write can be added.
	for {
		analysis.changed = false
		analysis.current = -1
		analysis.walk(program.Main)
		for index, function := range program.Functions {
			analysis.current = index
			analysis.walk(function.Body)
		}
		if !analysis.changed {
			break
		}
	}
	return analysis
}

// Analyze returns every function in declaration position order. Ties retain IR order.
func Analyze(program *ir.Program) []Function {
	functionCount := len(program.Functions)
	analysis := summarize(program)
	pure := make([]bool, functionCount)
	reasons := make([]string, functionCount)
	work := make([]bool, functionCount)
	for functionIndex, function := range program.Functions {
		reasons[functionIndex] = analysis.direct[functionIndex]
		analysis.current = functionIndex
		walk(reflect.ValueOf(function.Body), func(node ir.Node) {
			if read, ok := node.(ir.Read); ok &&
				program.Locals[read.Local].Global &&
				analysis.globals[read.Local] &&
				reasons[functionIndex] == "" {
				reasons[functionIndex] = "impure: mutable global " + program.Locals[read.Local].Name
			}
			switch node.(type) {
			case ir.Loop, ir.ForOf:
				work[functionIndex] = true
			default:
				// Every other node is no loop, so it does no repeated work.
			}
		})
		pure[functionIndex] = reasons[functionIndex] == ""
		// A path back to this function proves recursion, including mutual recursion.
		seen := map[int]bool{}
		var reaches func(int) bool
		reaches = func(from int) bool {
			for _, target := range analysis.edges[from] {
				if target == functionIndex {
					return true
				}
				if !seen[target] {
					seen[target] = true
					if reaches(target) {
						return true
					}
				}
			}
			return false
		}
		work[functionIndex] = work[functionIndex] || reaches(functionIndex)
	}
	for changed := true; changed; {
		changed = false
		for index := range program.Functions {
			for _, target := range analysis.edges[index] {
				if pure[index] && !pure[target] {
					pure[index] = false
					reasons[index] = "impure: calls " + program.Functions[target].Name
					changed = true
				}
				if !work[index] && work[target] {
					work[index] = true
					changed = true
				}
			}
		}
	}
	constructors := map[int]bool{}
	for _, class := range program.Classes {
		if class.Constructor >= 0 {
			constructors[class.Constructor] = true
		}
	}
	result := make([]Function, functionCount)
	for functionIndex, function := range program.Functions {
		reason := reasons[functionIndex]
		if constructors[functionIndex] && reason == "" {
			reason = "signature: constructor not crossable"
		}
		if pure[functionIndex] && reason == "" {
			for parameterIndex, parameter := range function.Parameters {
				if reason == "" && program.Locals[parameter].Type.IsTypedArray() {
					if analysis.writes[functionIndex][parameter] {
						reason = fmt.Sprintf("writes parameter %d", parameterIndex+1)
					} else {
						reason = fmt.Sprintf("signature: typed-array parameter %d not crossable", parameterIndex+1)
					}
				}
			}
			if reason == "" && function.Returns.IsTypedArray() {
				reason = "signature: typed-array return not crossable"
			}
			if reason == "" && len(function.Boundary.Parameters) != len(function.Parameters) {
				reason = "signature: missing boundary schema"
			}
			for parameterIndex, schema := range function.Boundary.Parameters {
				if reason == "" && !crossable(schema.Schema) {
					reason = fmt.Sprintf("signature: parameter %d not crossable", parameterIndex+1)
				}
			}
			if reason == "" && !crossable(function.Boundary.Return) {
				reason = "signature: return not crossable"
			}
			for parameterIndex, parameter := range function.Parameters {
				if reason == "" && analysis.writes[functionIndex][parameter] {
					reason = fmt.Sprintf("writes parameter %d", parameterIndex+1)
				}
			}
			if reason == "" && !work[functionIndex] {
				reason = "too small to cross"
			}
		}
		result[functionIndex] = Function{
			Index:    functionIndex,
			Name:     function.Name,
			Position: function.Position,
			Eligible: reason == "",
			Reason:   reason,
		}
	}
	for caller, targets := range analysis.edges {
		if !result[caller].Eligible {
			for _, target := range targets {
				if result[target].Eligible {
					result[target].Entry = true
				}
			}
		}
	}
	sort.SliceStable(result, func(first, second int) bool {
		left, right := result[first].Position, result[second].Position
		if (left.File == "") != (right.File == "") {
			return left.File != ""
		}
		if left.File != right.File {
			return left.File < right.File
		}
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		return left.Column < right.Column
	})
	return result
}

// Print uses a stable one-line decision format.
func Print(output io.Writer, functions []Function) error {
	for _, function := range functions {
		state := "javascript"
		if function.Eligible {
			state = "wasm"
		}
		entry := ""
		if function.Entry {
			entry = " entry"
		}
		reason := ""
		if function.Reason != "" {
			reason = " " + function.Reason
		}
		if _, fprintfError := fmt.Fprintf(
			output,
			"%s %s%s%s\n",
			function.Name,
			state,
			entry,
			reason,
		); fprintfError != nil {
			return fprintfError
		}
	}
	return nil
}

func crossable(schema *ir.JsonDecodeSchema) bool {
	if schema == nil {
		return false
	}
	active := map[int]bool{}
	var visit func(int, int, bool) bool
	visit = func(index, depth int, field bool) bool {
		if index < 0 || index >= len(schema.Nodes) || active[index] {
			return false
		}
		node := schema.Nodes[index]
		switch node.Kind {
		case "number", "boolean", "string":
			return true
		case "literal":
			return node.Of == ir.Number || node.Of == ir.Boolean || node.Of == ir.String
		case "array":
			if len(node.Children) != 1 {
				return false
			}
			child := schema.Nodes[node.Children[0]]
			return child.Kind == "number" ||
				child.Kind == "string" ||
				child.Kind == "boolean" ||
				child.Kind == "literal" && (child.Of == ir.Number || child.Of == ir.Boolean || child.Of == ir.String)
		case "object":
			if depth >= 2 {
				return false
			}
			active[index] = true
			defer delete(active, index)
			for _, property := range node.Fields {
				if !visit(property.Node, depth+1, true) {
					return false
				}
			}
			return true
		case "union":
			if !field || len(node.Children) != 2 {
				return false
			}
			first, second := node.Children[0], node.Children[1]
			if schema.Nodes[first].Kind == "undefined" {
				return visit(second, depth, true)
			}
			if schema.Nodes[second].Kind == "undefined" {
				return visit(first, depth, true)
			}
		}
		return false
	}
	return visit(schema.Root, 0, false)
}

// walk follows all embedded IR expressions and statements, including newly nested
// operands. Nodes are visited before their children in deterministic field order. A struct
// that is no node, a Case or a RecordEntry, is gone into but not accepted.
func walk(root reflect.Value, accept func(ir.Node)) {
	var visit func(reflect.Value)
	visit = func(value reflect.Value) {
		if !value.IsValid() {
			return
		}
		switch value.Kind() {
		case reflect.Interface, reflect.Pointer:
			if !value.IsNil() {
				visit(value.Elem())
			}
		case reflect.Struct:
			if node, isNode := value.Interface().(ir.Node); isNode {
				accept(node)
			}
			for index := 0; index < value.NumField(); index++ {
				visit(value.Field(index))
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				visit(value.Index(index))
			}
		}
	}
	visit(root)
}

// JSON decode and encode perform no I/O; their results depend only on arguments.
// Only TypedArrayNew is reviewed; Fill, Sort, Set and sharing Subarray remain unknown.
var knownExpressions = func() map[string]bool {
	result := map[string]bool{}
	for _, name := range strings.Fields(
		`ArrayConcat ArrayFill ArrayFrom ArrayIndex ArrayJoin ArrayLiteral ArrayMap ArrayPop ArrayPush ArrayReduce ArrayReverse ArraySearch ArraySlice ArraySort ArraySplice ArrayVisit Binary BooleanConstant BooleanToString BoundClosure BoundMethod Box Call CallClosure CharacterCodeAt CheckedCast ClosureSelf Coalesce CodePoints CollectionIterator Concat Conditional Defined FileStatus HasAccessor HasOwn InstanceOf IsNull IsUndefined JsonDecode JsonEncode JsonNull JsonStringify FunctionLength Length LibraryGlobal MakeClosure MakeError MapClear MapDelete MapEntries MapForEach MapGet MapHas MapKeys MapNew MapSet MapSize MapValues MathCall MaybeOf MaybeToString Narrow Null NumberCall NumberConstant NumberFormat NumberToString ObjectCall ObjectKeys ObjectLiteral ProgramArguments Property Read ReadBinaryFile ReadDirectory ReadTextFile RegExpCall RegExpGroup RegExpNew RegExpProperty SetAdd SetNew SetValues StringCall StringConstant StringFromCodes StringIndex StringLength ToFixed Trim TypeOf TypedArrayNew Unary Undefined UnionToString Unwrap Utf8At Utf8Length WeakOf WeakTarget WriteTextFile`,
	) {
		result[name] = true
	}
	return result
}()

var knownStatements = func() map[string]bool {
	result := map[string]bool{}
	for _, name := range strings.Fields(
		"Assign Block Break Continue Declare Evaluate ForOf If Loop Panic Return SetIndex SetProperty Switch Throw Try WriteLine",
	) {
		result[name] = true
	}
	return result
}()

type targets struct {
	Functions []int
	Unknown   bool
}

// New runtime operations require a purity review. Reflection traverses operands,
// but an unrecognized operation itself cannot silently become pure.
func knownExpression(expression ir.Expression) bool {
	return knownExpressions[reflect.TypeOf(expression).Name()]
}
