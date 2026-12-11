package native

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
)

// planReuse makes the plan for a program.
func planReuse(program *ir.Program, lending map[int]bool) *reusePlan {
	plan := &reusePlan{
		consumed:     map[int]bool{},
		spreads:      map[*ir.Statement]map[int]bool{},
		moves:        map[*ir.Statement]map[int]bool{},
		arrays:       map[*ir.Statement]map[int]bool{},
		lending:      lending,
		unconsumable: map[int]bool{},
	}
	for signature, targets := range program.MethodTargets {
		implementations := append([]int{signature}, targets...)
		if !slices.ContainsFunc(
			implementations,
			func(target int) bool { return program.Functions[target].Suspends() },
		) {
			continue
		}
		for _, target := range implementations {
			for _, parameter := range program.Functions[target].Parameters {
				plan.unconsumable[parameter] = true
			}
		}
	}
	comparators := map[int]bool{}
	walkExpressions(program, func(expression ir.Expression) {
		if sort, ok := expression.(ir.ArraySort); ok {
			targets := program.ClosureTargets(sort)
			if targets.Unknown {
				for target := range program.Functions {
					comparators[target] = true
				}
			}
			for _, target := range targets.Functions {
				comparators[target] = true
			}
		}
	})
	type function struct {
		index int
		graph *flow.Function
		live  map[flow.InstructionId]map[flow.DeclarationId]bool
	}
	functions := []function{}
	for index := -1; index < len(program.Functions); index++ {
		// A suspending body plans nothing: its locals live in frame cells, which the reuse entries
		// (e.variable) don't name, and asyncBorrowedSlots' uncounted aliases would make a shared object
		// look unique (#kha2ea0). Leaving it out also leaves its parameters unconsumed. Main, index -1,
		// never suspends: flow.NormalizeAsync moves a top level that awaits into an async module function.
		if index >= 0 && program.Functions[index].Suspends() {
			continue
		}
		graph := flow.Build(program, index)
		functions = append(functions, function{index, graph, flow.LiveOut(graph)})
	}
	// Spreads first: which parameters are consumed depends on them, and moves on that.
	for _, each := range functions {
		forEachInstruction(each.graph, func(instruction *flow.Instruction) {
			for _, literal := range spreadsOf(evaluated(instruction)) {
				source, _ := variableRead(literal.Spread)
				if !plan.reusable(
					program,
					each.index,
					comparators,
					instruction,
					each.live[instruction.Id],
					source.Local,
				) {
					continue
				}
				if plan.spreads[instruction.At] == nil {
					plan.spreads[instruction.At] = map[int]bool{}
				}
				plan.spreads[instruction.At][source.Local] = true
				if program.Locals[source.Local].Borrowed {
					plan.consumed[source.Local] = true
				}
			}
			for _, source := range arraysTaken(program, evaluated(instruction)) {
				if !plan.owned(
					program,
					each.index,
					comparators,
					instruction,
					each.live[instruction.Id],
					source,
					ir.Array,
				) ||
					readsOf(evaluated(instruction), source) != 1 {
					continue
				}
				if plan.arrays[instruction.At] == nil {
					plan.arrays[instruction.At] = map[int]bool{}
				}
				plan.arrays[instruction.At][source] = true
				if program.Locals[source].Borrowed {
					plan.consumed[source] = true
				}
			}
		})
	}
	// Virtual implementations share an ownership convention. If one consumes a position,
	// every implementation takes a count, including those that only read and then release it.
	for changed := true; changed; {
		changed = false
		for signature, targets := range program.MethodTargets {
			for position, parameter := range program.Functions[signature].Parameters {
				consumed := plan.consumed[parameter]
				for _, target := range targets {
					consumed = consumed || plan.consumed[program.Functions[target].Parameters[position]]
				}
				if !consumed {
					continue
				}
				for _, target := range append([]int{signature}, targets...) {
					local := program.Functions[target].Parameters[position]
					if !plan.consumed[local] {
						plan.consumed[local] = true
						changed = true
					}
				}
			}
		}
	}
	for _, each := range functions {
		forEachInstruction(each.graph, func(instruction *flow.Instruction) {
			walk(evaluated(instruction), func(expression ir.Expression) {
				call, ok := expression.(ir.Call)
				if !ok || program.CallExpandsArguments(call) {
					return
				}
				for index, argument := range call.Arguments {
					read, isRead := variableRead(argument)
					if !isRead || !plan.callConsumes(program, call, index) {
						continue
					}
					if plan.movable(program, instruction, each.live[instruction.Id], read) {
						if plan.moves[instruction.At] == nil {
							plan.moves[instruction.At] = map[int]bool{}
						}
						plan.moves[instruction.At][read.Local] = true
					}
				}
			})
		})
	}
	return plan
}

// overwrites reports whether an instruction gives a variable a new value on every way it ends, so
// the old value is dead after it even though the variable is live: a declaration or an assignment
// that can't throw. One that can throw leaves the old value in place for the catch, the finally or
// the caller that takes the throw.
func overwrites(program *ir.Program, instruction *flow.Instruction, local int) bool {
	return defines(instruction, local) && !flow.CanThrow(program, instruction)
}

// touches reports whether a function, or anything it calls, reads or writes a global, or calls a
// function value (which might).
//
// Mutates: seen holds the functions the walk has followed, which this adds function to so a call cycle ends.
func touches(program *ir.Program, function int, global int, seen map[int]bool) bool {
	if seen[function] {
		return false
	}
	seen[function] = true
	found := false
	var statement func(statements []ir.Statement)
	statement = func(statements []ir.Statement) {
		for _, each := range statements {
			if assign, ok := each.(ir.Assign); ok && assign.Local == global {
				found = true
			}
			if declare, ok := each.(ir.Declare); ok && declare.Local == global {
				found = true
			}
			walkStatement(each, func(expression ir.Expression) {
				if read, isRead := expression.(ir.Read); isRead && read.Local == global {
					found = true
				}
				if reachesGlobal(program, expression, global, seen) {
					found = true
				}
			}, statement)
		}
	}
	statement(program.Functions[function].Body)
	return found
}

// reachesGlobal reports whether an expression's own operation, its operands aside, may run code that
// reads or writes a global, or code this can't see into: a function it calls that touches it, a
// generator's body it steps, or a function value, a callback or a getter it calls. An operation with
// no case here must be ir.Inert, or it counts as reaching the global, so one added later fails closed
// (Compiler's and Adamic's ruling on #qk8rztp S2c-2b). A Map's or Set's forEach is void, so it's
// never in the value an assignment evaluates, but in a function this calls it is.
func reachesGlobal(program *ir.Program, expression ir.Expression, global int, seen map[int]bool) bool {
	switch expression := expression.(type) {
	case ir.Call:
		found := false
		for _, target := range program.CallTargets(expression) {
			if touches(program, target, global, seen) {
				found = true
			}
		}
		return found
	case ir.GeneratorNext:
		// A step runs the body of the generator its frame was made by, which may be any of
		// Functions, so each body is followed, as a call's every target is (#qk8rztp S3c-2).
		found := false
		for _, function := range expression.Functions {
			if touches(program, function, global, seen) {
				found = true
			}
		}
		return found
	case ir.IteratorNext:
		// A hand-driven next() steps a generator as GeneratorNext does, and a collection's iterator
		// by the runtime's own next, which runs nothing of the program's.
		return touches(program, expression.Function, global, seen)
	case ir.RegExpCall:
		return expression.Replacement != nil
	case ir.ObjectLiteral:
		// A spread runs every getter its source may own (SpreadGetters), a set lowering reads off
		// the accessor registry, never a test of the source's type, since a getter satisfies a
		// declared plain field (Memory's and Compiler's ruling on #qk8rztp S2c-2b). Each candidate's
		// body is run through touches for this global. Without a spread it runs nothing.
		found := false
		for _, getter := range expression.SpreadGetters {
			if touches(program, getter, global, seen) {
				found = true
			}
		}
		return found
	case ir.CallClosure, ir.MakeClosure, ir.ArrayMap, ir.ArrayVisit, ir.ArrayReduce, ir.ArrayFrom, ir.ArraySort,
		ir.MapForEach:
		return true
	case ir.JsonEncode, ir.FileStatus, ir.NodeFsFile, ir.NodeHostCall, ir.ProcessCall, ir.ProgramArguments,
		ir.ReadBinaryFile, ir.ReadDirectory, ir.ReadTextFile, ir.WriteTextFile:
		// An encoding reads its value's fields, since lowering refuses one that bears a getter, and a
		// host operation runs nothing of the program's: neither can name a global.
		return false
	default:
		// Every other expression reaches the global unless it's inert, as ir.Inert below says.
	}
	return !ir.Inert(expression)
}

// variableRead is the variable an expression reads: a read, or a read checked for undefined
// (ir.Defined), whose check the emitter makes when it evaluates the expression.
func variableRead(expression ir.Expression) (ir.Read, bool) {
	if defined, ok := expression.(ir.Defined); ok {
		read, isRead := defined.Value.(ir.Read)
		return read, isRead
	}
	read, ok := expression.(ir.Read)
	return read, ok
}

func isParameter(program *ir.Program, local int) bool {
	function := program.Locals[local].Function
	if function < 0 {
		return false
	}
	for _, parameter := range program.Functions[function].Parameters {
		if parameter == local {
			return true
		}
	}
	return false
}

// defines reports whether an instruction gives a variable a new value: a declaration or an
// assignment (a global's included, which the graph doesn't track).
func defines(instruction *flow.Instruction, local int) bool {
	switch statement := (*instruction.At).(type) {
	case ir.Assign:
		return statement.Local == local
	case ir.Declare:
		return statement.Local == local
	case ir.AllocateEnvironment, ir.Block, ir.Break, ir.Continue, ir.Debugger, ir.Evaluate, ir.ForOf, ir.If,
		ir.Labeled, ir.Loop, ir.Panic, ir.Return, ir.SetIndex, ir.SetProperty, ir.SourceLine, ir.Switch,
		ir.Throw, ir.Try, ir.WriteLine:
		// These answer no, the cautious answer: a for...of's or a catch's binding isn't counted, so the old
		// value stays live past it.
	}
	return false
}

// evaluated is what an instruction evaluates: its expression, or, for a statement with several
// (a field or element write), the statement itself.
func evaluated(instruction *flow.Instruction) ir.Node {
	if instruction.Expression != nil {
		return instruction.Expression
	}
	switch statement := (*instruction.At).(type) {
	case ir.SetIndex, ir.SetProperty:
		return statement
	case ir.AllocateEnvironment, ir.Assign, ir.Block, ir.Break, ir.Continue, ir.Debugger, ir.Declare,
		ir.Evaluate, ir.ForOf, ir.If, ir.Labeled, ir.Loop, ir.Panic, ir.Return, ir.SourceLine, ir.Switch,
		ir.Throw, ir.Try, ir.WriteLine:
		// An instruction of one of these that evaluates anything holds it in Expression, read above.
	}
	return nil
}

func forEachInstruction(graph *flow.Function, visit func(*flow.Instruction)) {
	for _, block := range graph.Blocks {
		for _, id := range block.Instructions {
			visit(graph.Instructions[id])
		}
	}
}

// spreadsOf is every object literal in a node whose spread is a variable read.
func spreadsOf(node ir.Node) []ir.ObjectLiteral {
	var literals []ir.ObjectLiteral
	walk(node, func(expression ir.Expression) {
		if literal, ok := expression.(ir.ObjectLiteral); ok {
			if _, isRead := variableRead(literal.Spread); isRead && !literal.NoReuse {
				literals = append(literals, literal)
			}
		}
	})
	return literals
}

// readsOf counts the reads of a variable in a node.
func readsOf(node ir.Node, local int) int {
	count := 0
	walk(node, func(expression ir.Expression) {
		if read, ok := expression.(ir.Read); ok && read.Local == local {
			count++
		}
	})
	return count
}

// walk visits every expression in a node, outermost first, by reflection: a switch over the IR's
// expressions would miss one added later, and a missed read here is a reuse that isn't invisible.
func walk(node ir.Node, visit func(ir.Expression)) {
	walkStatement(node, visit, nil)
}

// walkStatement is walk, handing any statements it meets (a block's, a loop's) to statements, or
// skipping them when that's nil.
func walkStatement(node ir.Node, visit func(ir.Expression), statements func([]ir.Statement)) {
	var each func(value reflect.Value)
	each = func(value reflect.Value) {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() {
				return
			}
			if expression, ok := value.Interface().(ir.Expression); ok {
				visit(expression)
			}
			each(value.Elem())
		case reflect.Struct:
			for index := 0; index < value.NumField(); index++ {
				each(value.Field(index))
			}
		case reflect.Slice:
			if inner, ok := value.Interface().([]ir.Statement); ok {
				if statements != nil {
					statements(inner)
				}
				return
			}
			for index := 0; index < value.Len(); index++ {
				each(value.Index(index))
			}
		case reflect.Array:
			for index := 0; index < value.Len(); index++ {
				each(value.Index(index))
			}
		}
	}
	if node == nil {
		return
	}
	// The node itself first: each visits what it meets inside, and the node isn't inside itself.
	if expression, ok := node.(ir.Expression); ok {
		visit(expression)
	}
	each(reflect.ValueOf(node))
}

// walkExpressions visits every expression in a program.
func walkExpressions(program *ir.Program, visit func(ir.Expression)) {
	var statements func([]ir.Statement)
	statements = func(list []ir.Statement) {
		for _, statement := range list {
			walkStatement(statement, visit, statements)
		}
	}
	for _, function := range program.Functions {
		statements(function.Body)
	}
	statements(program.Main)
}

// taking is a spread being reused: while its literal's fields are evaluated, a read of one of the
// fields it replaces moves the value out when the object is unique (unique names the C flag).
type taking struct {
	source   int
	unique   string
	replaced map[string]bool
}

// emptyFields is the layout of the object an undefined spread makes: the source type's fields the
// literal doesn't give, then the literal's own, which are written by name after.
func emptyFields(literal ir.ObjectLiteral) []ir.Field {
	return append(slices.Clone(literal.Empty), literal.Fields...)
}

// arraysTaken is every variable whose array an expression could take over: the array a map maps,
// when its callback is written there and takes no third argument (the array, which would see its
// elements replaced as it went) and its results are held as the elements are; and the array a
// literal spreads first.
func arraysTaken(program *ir.Program, node ir.Node) []int {
	var sources []int
	walk(node, func(expression ir.Expression) {
		switch expression := expression.(type) {
		case ir.ArrayMap:
			read, isRead := variableRead(expression.Array)
			closure, isClosure := expression.Callback.(ir.MakeClosure)
			// Not when the callback can throw: the loop that writes over the array in place (mapped)
			// has no way out halfway, with some elements results and the rest not, so a callback that
			// can throw gets the loop that makes a new array and tests for the throw after each call.
			if isRead &&
				isClosure &&
				len(program.Functions[closure.Function].Parameters) < 3 &&
				sameSlots(expression.Element, expression.Result) &&
				!program.Functions[closure.Function].MayThrow {
				sources = append(sources, read.Local)
			}
		case ir.ArrayLiteral:
			if len(expression.Spread) > 0 && expression.Spread[0] {
				if read, isRead := variableRead(expression.Elements[0]); isRead {
					sources = append(sources, read.Local)
				}
			}
		default:
			// Every other expression takes over no array's storage.
		}
	})
	return sources
}

// sameSlots reports whether values of two types sit in an array's slots alike: the same type, or
// both references held as pointers.
func sameSlots(left, right ir.Type) bool {
	return left == right || lendable(left) && lendable(right)
}

// uniquelyHeld is the C test that a value nothing else can reach: its count is 1, and no Weak points
// at it. A Weak doesn't count, so a count of 1 alone leaves the Weak's holder able to read or write
// the value while it's being taken over, and to find the new value at the old one's place after.
func uniquelyHeld(value string) string {
	return fmt.Sprintf("(adamic_reference_count(&%s->heap) == 1 && !adamic_weak_held(%s))", value, value)
}
