package flow

import (
	"fmt"
	"reflect"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Build makes the graph of one IR function, or of the program's top level when function is -1, and
// finalizes it (reverse postorder, predecessors). It isn't in single assignment form until Construct.
//
// Before Construct, every read and every write of a variable names the same identifier, the
// variable's own: Braun's construction keys on the declaration, and mints a value per definition.
func Build(program *ir.Program, function int) *Function {
	builder := &builder{program: program, identifiers: map[int]IdentifierId{}}
	var statements []ir.Statement
	if function < 0 {
		builder.function = NewFunction("main")
		statements = program.Main
	} else {
		builder.function = NewFunction(program.Functions[function].Name)
		statements = program.Functions[function].Body
	}
	entry := builder.function.NewBlock()
	builder.function.Entry = entry.Id
	builder.current = entry
	if function >= 0 {
		for _, parameter := range program.Functions[function].Parameters {
			if builder.tracked(parameter) {
				builder.function.Parameters = append(builder.function.Parameters, builder.place(parameter))
			}
		}
		if count := program.Functions[function].ArgumentsCount; count != 0 && builder.tracked(count-1) {
			builder.function.Parameters = append(builder.function.Parameters, builder.place(count-1))
		}

	}
	builder.function.Program = program
	builder.statements(statements)
	// Falling off the end returns, as a void function and the top level do.
	builder.terminate(&Return{})
	Finalize(builder.function)
	// The pending switch to the shared static single assignment form owns general ordering. Extend its terminal
	// adapter here.
	order := EvaluationOrder(1)
	for _, block := range builder.function.Blocks {
		order += EvaluationOrder(len(block.Instructions))
		switch terminal := block.Terminal.(type) {
		case *Suspend:
			terminal.Order = order
		case *Yield:
			terminal.Order = order
		case *Goto, *If, *Return, *Unreachable, *MayThrow, *Throw, *Choose:
			// General ordering owns these; only the suspensions are ordered here.
		}
		order++
	}
	return builder.function
}

// attempt is an open try: its finally, if it has one, where that finally may go on to, and how many
// jumps were open when it began (a break or continue to one of those leaves it).
type attempt struct {
	finally   *BasicBlock
	exits     []BlockId
	jumpDepth int
}

type jump struct {
	name                string
	breakTo, continueTo BlockId
}

var readType = reflect.TypeOf(ir.Read{})

// CanThrow reports whether an instruction can throw: it calls a function a throw can leave, directly,
// through a function value when one in the program can throw, or as a sort's comparator, it reads
// or writes a binding in its temporal dead zone (ir.Program's DeadZoneMayThrow), or it makes a string
// that can be longer than V8's longest (ir.StringLengthMayThrow). A throw
// statement isn't one of these: it always throws, and its block goes straight to its handler.
func CanThrow(program *ir.Program, instruction *Instruction) bool {
	return canThrow(program, instruction, true)
}

// CanThrowBeyondStringLength is CanThrow with the instruction's own strings past V8's longest set
// aside: whether it can throw for any other reason. Lowering's promise consumption proof asks it to
// tell a stop the string-length limit causes from any other (async_consumption.go). A call is still
// one that can throw when its callee can, whatever the reason.
func CanThrowBeyondStringLength(program *ir.Program, instruction *Instruction) bool {
	return canThrow(program, instruction, false)
}

func canThrow(program *ir.Program, instruction *Instruction, lengths bool) bool {
	node := reflect.ValueOf(instruction.Expression)
	if instruction.Expression == nil {
		switch statement := (*instruction.At).(type) {
		case ir.SetIndex, ir.SetProperty:
			node = reflect.ValueOf(statement)
		default:
			return false
		}
	}
	if _, isThrow := (*instruction.At).(ir.Throw); isThrow {
		return false
	}
	// An assignment's own dead-zone test runs after its value, as JavaScript's store throws once the
	// right side has run (#bxmdk73), and the instruction's Expression is only that value. The throw
	// edge sees the state before the instruction's define, as every throw edge does.
	if assign, isAssign := (*instruction.At).(ir.Assign); isAssign && program.DeadZoneMayThrow(assign) {
		return true
	}
	throws := false
	var walk func(value reflect.Value)
	walk = func(value reflect.Value) {
		switch value.Kind() {
		case reflect.Interface, reflect.Pointer:
			if !value.IsNil() {
				walk(value.Elem())
			}
		case reflect.Struct:
			// The IR's predicates below take a node. A struct the walk reaches that is none, a Case or a
			// RecordEntry, can't throw by any of them.
			reached, isNode := value.Interface().(ir.Node)
			if literal, ok := value.Interface().(ir.ObjectLiteral); ok && program.ObjectSpreadMayThrow(literal) {
				throws = true
			}
			if call, ok := value.Interface().(ir.RegExpCall); ok &&
				call.Replacement != nil &&
				program.ClosuresMayThrow {
				throws = true
			}
			if _, ok := value.Interface().(ir.ParallelMap); ok && program.ClosuresMayThrow {
				throws = true
			}
			if call, ok := value.Interface().(ir.NodeFsFile); ok && call.MayThrow() {
				throws = true
			}
			if call, ok := value.Interface().(ir.NodeBufferCall); ok && call.MayThrow() {
				throws = true
			}
			if call, ok := value.Interface().(ir.ToFixed); ok && call.MayThrow() {
				throws = true
			}
			if call, ok := value.Interface().(ir.NumberFormat); ok && call.MayThrow() {
				throws = true
			}
			if call, ok := value.Interface().(ir.ArrayFill); ok && call.MayThrow() {
				throws = true
			}
			if call, ok := value.Interface().(ir.ArrayFrom); ok && call.MayThrow() {
				throws = true
			}
			// A string made past V8's longest (ir/string_throws.go).
			if isNode && lengths && ir.StringLengthMayThrow(reached) {
				throws = true
			}
			if call, ok := value.Interface().(ir.StringFromCodes); ok && call.MayThrow() {
				throws = true
			}
			if isNode && (program.RecordWriteMayThrow(reached) || program.FrozenWriteMayThrow(reached)) {
				throws = true
			}
			if call, ok := value.Interface().(ir.RegExpCall); ok && program.GlobalFlagMayThrow(call) {
				throws = true
			}
			// A read in its temporal dead zone, or a logical assignment's write, throws JavaScript's
			// ReferenceError (#bxmdk73).
			if isNode && program.DeadZoneMayThrow(reached) {
				throws = true
			}
			switch typed := value.Interface().(type) {
			case ir.Defined:
				if typed.Throws() {
					throws = true
				}
			case ir.PhantomMember:
				throws = throws || !typed.Optional
			case ir.BoundMethod:
				throws = throws || typed.Throws()
			case ir.ProcessCall:
				operation := typed.Operation
				throws = throws ||
					operation == "exit" ||
					operation == "setExitCode" ||
					operation == "cwd" ||
					operation == "chdir" ||
					operation == "measure"
			case ir.NodeHostCall:
				throws = throws || typed.Throws
			case ir.DynamicKeyedProperty:
				throws = throws || program.DynamicKeyedMayThrow(typed)
			case ir.Call:
				if program.CallMayThrow(typed) {
					throws = true
				}
			case ir.GeneratorNext:
				// A step runs the generator's body, which a throw can leave.
				if program.GeneratorNextMayThrow(typed) {
					throws = true
				}
			case ir.IteratorNext:
				// A hand-driven next steps a generator as GeneratorNext does.
				if program.IteratorNextMayThrow(typed) {
					throws = true
				}
			case ir.CallClosure, ir.ArrayMap, ir.ArrayVisit, ir.ArrayReduce, ir.ArrayFrom, ir.MapForEach:
				// A call through a function value, written out or made by the runtime's loop.
				closureCall, isExpression := typed.(ir.Expression)
				if !isExpression {
					// Invariant: every type this case names is an ir.Expression.
					panic(fmt.Sprintf("flow: %T is not an expression", typed))
				}
				if program.ClosureMayThrow(closureCall) {
					throws = true
				}
			case ir.ArraySort:
				if (typed.Callback != nil && program.ClosuresMayThrow) ||
					(typed.Callback == nil && program.Functions[typed.Comparator].MayThrow) {
					throws = true
				}
			}
			for index := 0; index < value.NumField(); index++ {
				walk(value.Field(index))
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				walk(value.Index(index))
			}
		}
	}
	walk(node)
	return throws
}
