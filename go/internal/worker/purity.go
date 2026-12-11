package worker

import (
	"fmt"
	"reflect"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// CheckPure is the conservative seam for the forthcoming split analysis.
// Reflection visits new IR operands automatically, so an added expression cannot
// silently hide an I/O operation or global read from this interim check, and an
// expression with no case here must be ir.Inert, or it is refused: an operation
// added later, which could run code or reach the host, fails closed until it is
// reviewed (Compiler's and Adamic's ruling on #qk8rztp S2c-2b).
func CheckPure(program *ir.Program, function int, capabilities map[ir.SourcePosition]bool) error {
	visited := make(map[int]bool)
	var inspect func(int) error
	var walk func(reflect.Value) error
	inspect = func(index int) error {
		if visited[index] {
			return nil
		}
		visited[index] = true
		if capabilities[program.Functions[index].Position] {
			return fmt.Errorf("impure: holds workers:KvNamespace")
		}

		if walkError := walk(reflect.ValueOf(program.Functions[index].Body)); walkError != nil {
			function := program.Functions[index]
			position := function.Position
			return fmt.Errorf(
				"%s:%d:%d: %s: %w",
				position.File,
				position.Line,
				position.Column,
				function.Name,
				walkError,
			)
		}
		return nil
	}
	global := func(local int) error {
		if program.Locals[local].Global {
			return fmt.Errorf("accesses module global %s", program.Locals[local].Name)
		}
		return nil
	}
	walk = func(value reflect.Value) error {
		if !value.IsValid() {
			return nil
		}
		if value.CanInterface() {
			switch node := value.Interface().(type) {
			case ir.WriteLine:
				return fmt.Errorf("calls console")
			case ir.ReadTextFile, ir.ReadBinaryFile, ir.WriteTextFile, ir.ReadDirectory, ir.FileStatus,
				ir.ProgramArguments:
				return fmt.Errorf("calls adamic I/O (%T)", node)
			case ir.NodeFsFile:
				return fmt.Errorf("impure: host operation %s", node.Operation)
			case ir.NodeHostCall:
				return fmt.Errorf("impure: host operation %s.%s", node.Module, node.Member)
			case ir.ProcessCall:
				operation := "process." + node.Operation
				if node.Operation == "cwd" {
					operation = "host_cwd"
				}
				return fmt.Errorf("impure: host operation %s", operation)
			case ir.Read:
				return global(node.Local)
			case ir.Assign:
				if globalError := global(node.Local); globalError != nil {
					return globalError
				}
			case ir.Call:
				for _, target := range program.CallTargets(node) {
					if inspectError := inspect(target); inspectError != nil {
						return inspectError
					}
				}
			case ir.CallClosure, ir.ArrayMap, ir.ArrayVisit, ir.ArrayReduce, ir.ArrayFrom, ir.MapForEach, ir.ArraySort:
				expression, isExpression := node.(ir.Expression)
				if !isExpression {
					// Fails closed like an unreviewed operation: a body purity can't read is refused, never passed.
					return fmt.Errorf("compiler bug: %T is a closure call but not an ir.Expression", node)
				}
				targets := program.ClosureTargets(expression)
				if targets.Unknown {
					return fmt.Errorf("calls an unbounded function value")
				}
				for _, target := range targets.Functions {
					if inspectError := inspect(target); inspectError != nil {
						return inspectError
					}
				}
			case ir.GeneratorNext:
				// A step runs the body of the generator its frame was made by, whose call may be
				// outside what this inspects (a caller handed the frame in), so the body is
				// inspected here: every body of Functions, since any of them may have made the
				// frame, and one impure body makes the step impure (#qk8rztp S3c-2).
				for _, function := range node.Functions {
					if inspectError := inspect(function); inspectError != nil {
						return inspectError
					}
				}
			case ir.IteratorNext:
				// A hand-driven next() steps a generator as GeneratorNext does, and a collection's
				// iterator by the runtime's own next.
				if inspectError := inspect(node.Function); inspectError != nil {
					return inspectError
				}
			case ir.ObjectLiteral:
				// A spread runs every getter its source may own, the set lowering reads off the
				// accessor registry, never a test of the source's type (Memory's and Compiler's
				// ruling on #qk8rztp S2c-2b), so each must be pure.
				for _, getter := range node.SpreadGetters {
					if inspectError := inspect(getter); inspectError != nil {
						return inspectError
					}
				}
			case ir.RegExpCall:
				if node.Replacement != nil {
					return fmt.Errorf("calls an unbounded function value")
				}
			case ir.JsonEncode:
				// Lowering refuses an operand that bears a getter, so the encoding reads the
				// value's fields and runs nothing of the program's.
			default:
				if expression, isExpression := node.(ir.Expression); isExpression && !ir.Inert(expression) {
					return fmt.Errorf("impure: an operation no purity review names (%T)", node)
				}
			}
		}
		switch value.Kind() {
		case reflect.Interface, reflect.Pointer:
			if !value.IsNil() {
				return walk(value.Elem())
			}
		case reflect.Struct:
			for index := 0; index < value.NumField(); index++ {
				if walkError := walk(value.Field(index)); walkError != nil {
					return walkError
				}
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				if walkError := walk(value.Index(index)); walkError != nil {
					return walkError
				}
			}
		}
		return nil
	}
	if inspectError := inspect(function); inspectError != nil {
		return fmt.Errorf(
			"worker: refused Wasm function %w; fix: remove I/O and module-global access and use statically known callees",
			inspectError,
		)
	}
	return nil
}
