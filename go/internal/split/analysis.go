package split

import (
	"maps"
	"reflect"

	"github.com/system-inc/adamic/go/compiler/ir"
)

type analysis struct {
	program         *ir.Program
	aliases         []roots
	contents        []roots
	returns, writes []roots
	edges           [][]int
	direct          []string
	globals         roots
	changed         bool
	current         int
}

func (analysis *analysis) merge(into, from roots) {
	if add(into, from) {
		analysis.changed = true
	}
}

func (analysis *analysis) fail(reason string) {
	if analysis.current >= 0 && analysis.direct[analysis.current] == "" {
		analysis.direct[analysis.current] = reason
	}
}

func (analysis *analysis) mutate(value roots) {
	if analysis.current >= 0 {
		analysis.merge(analysis.writes[analysis.current], value)
	}
	for root := range value {
		if analysis.program.Locals[root].Global {
			analysis.merge(analysis.globals, roots{root: true})
			analysis.fail("impure: writes global " + analysis.program.Locals[root].Name)
		}
	}
}

func (analysis *analysis) walk(body []ir.Statement) {
	walk(reflect.ValueOf(body), func(node ir.Node) {
		if expression, ok := node.(ir.Expression); ok && !knownExpression(expression) {
			analysis.fail("impure: unknown operation " + reflect.TypeOf(expression).Name())
		}
		if statement, ok := node.(ir.Statement); ok && !knownStatements[reflect.TypeOf(statement).Name()] {
			analysis.fail("impure: unknown statement " + reflect.TypeOf(statement).Name())
		}
		switch node := node.(type) {
		case ir.Declare:
			analysis.merge(analysis.aliases[node.Local], analysis.origins(node.Value))
			analysis.merge(analysis.contents[node.Local], analysis.contained(node.Value))
		case ir.Assign:
			analysis.merge(analysis.aliases[node.Local], analysis.origins(node.Value))
			analysis.merge(analysis.contents[node.Local], analysis.contained(node.Value))
			if analysis.program.Locals[node.Local].Global {
				analysis.merge(analysis.globals, roots{node.Local: true})
				analysis.fail("impure: writes global " + analysis.program.Locals[node.Local].Name)
			}
		case ir.ForOf:
			value := analysis.reachable(analysis.origins(node.Iterable))
			if len(node.Pattern) == 0 && reference(analysis.program.Locals[node.Local].Type) {
				analysis.merge(analysis.aliases[node.Local], value)
			}
			for _, binding := range node.Pattern {
				if reference(analysis.program.Locals[binding.Local].Type) {
					analysis.merge(analysis.aliases[binding.Local], value)
				}
			}
		case ir.SetIndex:
			analysis.mutate(analysis.origins(node.Array))
			analysis.store(node.Array, node.Value)
		case ir.SetProperty:
			analysis.mutate(analysis.origins(node.Object))
			analysis.store(node.Object, node.Value)
		case ir.Return:
			if analysis.current >= 0 {
				analysis.merge(analysis.returns[analysis.current], analysis.contained(node.Value))
			}
		case ir.Yield:
			// What a generator yields is what a step of its call is, as a return is a call's.
			if analysis.current >= 0 {
				analysis.merge(analysis.returns[analysis.current], analysis.contained(node.Value))
			}
		case ir.WriteLine:
			analysis.fail("impure: console")
		case ir.Panic, ir.Coalesce:
			// Panic is Wasm-safe: it aborts this call in either backend. The
			// bridge turns AdamicPanic or native exit 70 into the same 500,
			// preserving the message. Operand calls still undergo purity checks.
		case ir.ReadTextFile,
			ir.ReadBinaryFile,
			ir.WriteTextFile,
			ir.ReadDirectory,
			ir.FileStatus,
			ir.ProgramArguments:
			analysis.fail("impure: adamic I/O")
		case ir.Read:
			local := analysis.program.Locals[node.Local]
			if analysis.current >= 0 && !local.Global && local.Function != analysis.current {
				analysis.fail("impure: captured state " + local.Name)
			}
		case ir.LibraryGlobal:
			analysis.fail("impure: external global " + node.Name)
		case ir.WeakTarget:
			analysis.fail("impure: Weak")
		case ir.MathCall:
			if node.Function == "random" {
				analysis.fail("impure: Math.random")
			}
		case ir.ArrayPush:
			analysis.mutate(analysis.origins(node.Array))
			analysis.store(node.Array, node.Value)
		case ir.ArrayPop:
			analysis.mutate(analysis.origins(node.Array))
		case ir.ArraySplice:
			analysis.mutate(analysis.origins(node.Array))
			for _, item := range node.Items {
				analysis.store(node.Array, item)
			}
		case ir.ArrayFill:
			analysis.mutate(analysis.origins(node.Array))
			analysis.store(node.Array, node.Value)
		case ir.ArrayReverse:
			analysis.mutate(analysis.origins(node.Array))
		case ir.MapSet:
			analysis.mutate(analysis.origins(node.Map))
			analysis.store(node.Map, node.Value)
		case ir.ObjectCall:
			if (node.Method == "assign" || node.Method == "freeze") && len(node.Arguments) > 0 {
				analysis.mutate(analysis.origins(node.Arguments[0]))
			}
		case ir.RegExpCall:
			analysis.mutate(analysis.origins(node.Value))
			for _, argument := range node.Arguments {
				analysis.mutate(analysis.origins(argument))
			}
		case ir.MapDelete:
			analysis.mutate(analysis.origins(node.Map))
		case ir.MapClear:
			analysis.mutate(analysis.origins(node.Map))
		case ir.SetAdd:
			analysis.mutate(analysis.origins(node.Set))
			analysis.store(node.Set, node.Value)
		case ir.Call:
			analysis.call(analysis.program.CallTargets(node), node.Arguments)
		case ir.CallClosure:
			analysis.closure(node, node.Arguments)
		case ir.ArrayMap:
			analysis.closure(node, []ir.Expression{node.Array, node.Array, node.Array})
		case ir.ArrayVisit:
			analysis.closure(node, []ir.Expression{node.Array, node.Array, node.Array})
		case ir.ArrayReduce:
			analysis.closure(node, []ir.Expression{node.Initial, node.Array, node.Array, node.Array})
		case ir.ArrayFrom:
			if node.Callback != nil {
				analysis.closure(node, []ir.Expression{nil, node.Length})
			}
		case ir.ArraySort:
			analysis.mutate(analysis.origins(node.Array))
			analysis.closure(node, []ir.Expression{node.Array, node.Array})
		case ir.MapForEach:
			analysis.closure(node, []ir.Expression{node.Map, node.Map, node.Map})
		default:
			// Every other node has no alias, write or call of its own, and the walk visits its operands.
		}
	})
}

func (analysis *analysis) store(container, value ir.Expression) {
	held := analysis.contained(value)
	for root := range analysis.origins(container) {
		analysis.merge(analysis.contents[root], held)
	}
}

func (analysis *analysis) closure(node ir.Expression, arguments []ir.Expression) {
	targets := analysis.closureTargets(node)
	if targets.Unknown {
		analysis.fail("impure: unknown callee")
		for _, argument := range arguments {
			analysis.mutate(analysis.origins(argument))
		}
		// An unresolved closure can reach all reference globals.
		for index, local := range analysis.program.Locals {
			if local.Global && reference(local.Type) {
				analysis.mutate(roots{index: true})
			}
		}
		return
	}
	analysis.call(targets.Functions, arguments)
}

func (analysis *analysis) substitute(target int, value roots, arguments []ir.Expression) roots {
	result := roots{}
	function := analysis.program.Functions[target]
	for root := range value {
		mapped := false
		for index, parameter := range function.Parameters {
			if root == parameter {
				if index < len(arguments) {
					add(result, analysis.contained(arguments[index]))
				}
				mapped = true
			}
		}
		if !mapped {
			add(result, analysis.aliases[root])
			result[root] = true
		}
	}
	return result
}

func (analysis *analysis) call(targets []int, arguments []ir.Expression) {
	if len(targets) == 0 {
		analysis.fail("impure: unknown callee")
	}
	for _, target := range targets {
		if analysis.current >= 0 {
			found := false
			for _, previous := range analysis.edges[analysis.current] {
				if previous == target {
					found = true
				}
			}
			if !found {
				analysis.edges[analysis.current] = append(analysis.edges[analysis.current], target)
			}
		}
		analysis.mutate(analysis.substitute(target, analysis.writes[target], arguments))
	}
}

func (analysis *analysis) origins(value ir.Expression) roots {
	result := roots{}
	if value == nil || !reference(value.Type()) {
		return result
	}
	switch node := value.(type) {
	case ir.Read:
		add(result, analysis.aliases[node.Local])
	case ir.Call:
		for _, target := range analysis.program.CallTargets(node) {
			add(result, analysis.substitute(target, analysis.returns[target], node.Arguments))
		}
	case ir.CallClosure:
		targets := analysis.closureTargets(node)
		for _, target := range targets.Functions {
			add(result, analysis.substitute(target, analysis.returns[target], node.Arguments))
		}
		if targets.Unknown {
			for _, argument := range node.Arguments {
				add(result, analysis.origins(argument))
			}
		}
	case ir.BoundMethod:
		add(result, analysis.origins(node.Object))
		// The saved own closure survives a later replacement of the field.
		add(result, analysis.elements(node.Object))
		for _, fixed := range node.Fixed {
			add(result, analysis.origins(fixed))
		}
	case ir.BoundClosure:
		add(result, analysis.origins(ir.MakeClosure{Function: node.Function}))
	case ir.MakeClosure:
		for _, local := range analysis.program.Functions[node.Function].Environment {
			add(result, analysis.aliases[local])
		}
	case ir.GeneratorNext:
		// A step is one of the values the generator's call stands for: its yields, substituted at
		// the call that made it.
		add(result, analysis.origins(node.Generator))
	case ir.IteratorNext:
		// A hand-driven next's result holds what the step yields, as GeneratorNext's value is.
		add(result, analysis.origins(node.Iterator))
	case ir.Property:
		add(result, analysis.elements(node.Object))
	case ir.ArrayIndex:
		add(result, analysis.elements(node.Array))
	case ir.MapGet:
		add(result, analysis.elements(node.Map))
	case ir.ArrayPop:
		add(result, analysis.elements(node.Array))
	case ir.ArrayReduce:
		add(result, analysis.origins(node.Initial))
		for _, target := range analysis.closureTargets(node).Functions {
			add(result, analysis.substitute(
				target,
				analysis.returns[target],
				[]ir.Expression{node.Initial, node.Array, node.Array, node.Array},
			))
		}
	case ir.ArrayReverse:
		add(result, analysis.origins(node.Array))
	case ir.ArraySort:
		add(result, analysis.origins(node.Array))
	case ir.ArrayFill:
		add(result, analysis.origins(node.Array))
	case ir.ArrayVisit:
		if node.Method != "filter" && reference(node.Element) {
			add(result, analysis.elements(node.Array))
		}
	case ir.ObjectCall:
		if (node.Method == "assign" || node.Method == "freeze") && len(node.Arguments) > 0 {
			add(result, analysis.origins(node.Arguments[0]))
		}
	case ir.TypedArrayNew, ir.ArrayLiteral, ir.ObjectLiteral, ir.MapNew, ir.SetNew, ir.ArraySlice, ir.ArrayConcat,
		ir.ArrayMap, ir.ArrayFrom, ir.ArraySplice, ir.JsonDecode, ir.RegExpNew, ir.ObjectKeys:
		// Allocated containers have their own identity at the binding. Their shared
		// fields and elements are tracked separately by contained.

	default:
		// Propagate reference origins through fields, narrowing, joins and containers.
		fields := reflect.ValueOf(value)
		for index := 0; index < fields.NumField(); index++ {
			walk(reflect.ValueOf(fields.Field(index).Interface()), func(child ir.Node) {
				if expression, ok := child.(ir.Expression); ok {
					add(result, analysis.origins(expression))
				}
			})
		}
	}
	return result
}

// closureTargets resolves bindings over every definition in the closed program.
// Any parameter, unknown value, or cyclic unresolved alias leaves the call unknown.
func (analysis *analysis) closureTargets(call ir.Expression) targets {
	var value ir.Expression
	switch node := call.(type) {
	case ir.CallClosure:
		value = node.Closure
	case ir.ArrayMap:
		value = node.Callback
	case ir.ArrayVisit:
		value = node.Callback
	case ir.ArrayReduce:
		value = node.Callback
	case ir.ArrayFrom:
		value = node.Callback
	case ir.MapForEach:
		value = node.Callback
	case ir.ArraySort:
		if node.Callback == nil {
			return targets{Functions: []int{node.Comparator}}
		}
		value = node.Callback
	default:
		// Every other expression names no callback, so value stays nil and resolves as unknown.
	}
	seen := map[int]bool{}
	result := targets{}
	var resolve func(ir.Expression)
	resolve = func(value ir.Expression) {
		switch node := value.(type) {
		case ir.ClosureSelf:
			if analysis.current >= 0 && analysis.program.Functions[analysis.current].Closure {
				resolve(ir.MakeClosure{Function: analysis.current})
			} else {
				result.Unknown = true
			}
		case ir.BoundClosure:
			resolve(ir.MakeClosure{Function: node.Function})
		case ir.MakeClosure:
			for _, previous := range result.Functions {
				if previous == node.Function {
					return
				}
			}
			result.Functions = append(result.Functions, node.Function)
		case ir.Read:
			if seen[node.Local] {
				result.Unknown = true
				return
			}
			seen[node.Local] = true
			defer delete(seen, node.Local)
			found := false
			definitions := func(value ir.Node) {
				switch binding := value.(type) {
				case ir.Declare:
					if binding.Local == node.Local {
						found = true
						resolve(binding.Value)
					}
				case ir.Assign:
					if binding.Local == node.Local {
						found = true
						resolve(binding.Value)
					}
				default:
					// Every other node binds no local.
				}
			}
			walk(reflect.ValueOf(analysis.program.Main), definitions)
			for _, function := range analysis.program.Functions {
				for _, parameter := range function.Parameters {
					if parameter == node.Local {
						result.Unknown = true
					}
				}
				walk(reflect.ValueOf(function.Body), definitions)
			}
			if !found {
				result.Unknown = true
			}
		case ir.Conditional:
			resolve(node.WhenTrue)
			resolve(node.WhenNot)
		default:
			result.Unknown = true
		}
	}
	resolve(value)
	return result
}

func (analysis *analysis) scalarArray(value ir.Expression, seen map[int]bool) bool {
	schema, index := analysis.schema(value)
	if schema != nil && schema.Nodes[index].Kind == "array" {
		child := schema.Nodes[schema.Nodes[index].Children[0]]
		return !reference(child.Of)
	}
	switch node := value.(type) {
	case ir.ArrayLiteral:
		return !reference(node.Element)
	case ir.ArrayFill:
		return !reference(node.Element)
	case ir.ArrayMap:
		return !reference(node.Result)
	case ir.ArrayVisit:
		return !reference(node.Element)
	case ir.ArrayFrom:
		return !reference(node.Element)
	case ir.ArraySlice:
		return analysis.scalarArray(node.Array, seen)
	case ir.Read:
		if seen[node.Local] {
			return false
		}
		// Each step follows its own copy of the locals being followed, so the caller's stays as it was.
		followed := maps.Clone(seen)
		followed[node.Local] = true
		found, scalar := false, true
		check := func(value ir.Node) {
			switch binding := value.(type) {
			case ir.Declare:
				if binding.Local == node.Local {
					found = true
					scalar = scalar && analysis.scalarArray(binding.Value, followed)
				}
			case ir.Assign:
				if binding.Local == node.Local {
					found = true
					scalar = scalar && analysis.scalarArray(binding.Value, followed)
				}
			default:
				// Every other node binds no local.
			}
		}
		walk(reflect.ValueOf(analysis.program.Main), check)
		for _, function := range analysis.program.Functions {
			walk(reflect.ValueOf(function.Body), check)
		}
		return found && scalar
	default:
		// Every other expression isn't known to make an array of scalars.
	}
	return false
}

func (analysis *analysis) schema(value ir.Expression) (*ir.JsonDecodeSchema, int) {
	switch node := value.(type) {
	case ir.Read:
		for _, function := range analysis.program.Functions {
			for index, parameter := range function.Parameters {
				if parameter == node.Local && index < len(function.Boundary.Parameters) {
					schema := function.Boundary.Parameters[index].Schema
					if schema != nil {
						return schema, schema.Root
					}
				}
			}
		}
	case ir.Property:
		schema, index := analysis.schema(node.Object)
		if schema != nil {
			for _, field := range schema.Nodes[index].Fields {
				if field.Name == node.Name {
					return schema, field.Node
				}
			}
		}
	default:
		// Every other expression reads no decoded boundary parameter's schema.
	}
	return nil, 0
}

func (analysis *analysis) reachable(value roots) roots {
	result := roots{}
	queue := []int{}
	for root := range value {
		queue = append(queue, root)
	}
	for len(queue) > 0 {
		root := queue[0]
		queue = queue[1:]
		for child := range analysis.contents[root] {
			if !result[child] {
				result[child] = true
				queue = append(queue, child)
			}
		}
	}
	return result
}

// contained follows mutable fields and elements, independently of the outer
// container's identity. Scalar array copies share no mutable storage.
func (analysis *analysis) contained(value ir.Expression) roots {
	result := analysis.origins(value)
	if value == nil || !reference(value.Type()) {
		return result
	}
	add(result, analysis.reachable(result))
	switch node := value.(type) {
	case ir.Read, ir.Call, ir.CallClosure, ir.Property, ir.ArrayIndex, ir.MapGet, ir.ArrayPop:
		return result
	case ir.ArraySlice:
		if !analysis.scalarArray(node.Array, map[int]bool{}) {
			add(result, analysis.elements(node.Array))
		}
		return result
	case ir.ArrayConcat:
		for _, array := range append([]ir.Expression{node.Array}, node.Others...) {
			if !analysis.scalarArray(array, map[int]bool{}) {
				add(result, analysis.elements(array))
			}
		}
		return result
	case ir.ArraySplice:
		if reference(node.Element) {
			add(result, analysis.elements(node.Array))
		}
		return result
	case ir.ArrayMap:
		for _, target := range analysis.closureTargets(node).Functions {
			add(result, analysis.substitute(
				target,
				analysis.returns[target],
				[]ir.Expression{node.Array, node.Array, node.Array},
			))
		}
		return result
	case ir.ArrayFrom:
		for _, target := range analysis.closureTargets(node).Functions {
			add(result, analysis.substitute(target, analysis.returns[target], []ir.Expression{nil, node.Length}))
		}
		return result
	case ir.ArrayVisit:
		if reference(node.Element) {
			add(result, analysis.elements(node.Array))
		}
		return result
	case ir.TypedArrayNew:
		// Length allocation and FromArray scalar copies share no source storage.
		return result
	case ir.JsonDecode, ir.ObjectKeys, ir.RegExpNew:
		return result
	default:
		// Every other expression holds what its operands hold, gathered below.
	}
	fields := reflect.ValueOf(value)
	for index := 0; index < fields.NumField(); index++ {
		walk(reflect.ValueOf(fields.Field(index).Interface()), func(child ir.Node) {
			if expression, ok := child.(ir.Expression); ok {
				add(result, analysis.contained(expression))
			}
		})
	}
	return result
}

func (analysis *analysis) elements(value ir.Expression) roots {
	identity := analysis.origins(value)
	if len(identity) == 0 {
		return analysis.contained(value)
	}
	return analysis.reachable(identity)
}
