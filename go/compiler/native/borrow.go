package native

import (
	"reflect"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// lendable reports whether a read of a value of this type can be lent: a reference, held as a
// pointer. A union holds its reference inside a box, and stays counted.
func lendable(valueType ir.Type) bool {
	return valueType.IsReference() && valueType != ir.Union
}

// consumes reports whether an expression is a consumer whose operands it can lend: pure, done with
// its operands when it's evaluated (not handing one on as its own value, as a conditional or ??
// does), and with every operand pure.
//
// Every pure operation whose value is one of its operands, as it is (a narrowing, a cast, a box),
// must be on the list below: on pure's list without being here, it lends the read it hands on, and
// its parent keeps that uncounted pointer while a later operand frees it (ir.Defined, once pure,
// did: borrow_defined_lent.a). TestPassThroughsAreNotConsumers holds every pure kind to a decision.
func consumes(expression ir.Expression) bool {
	switch expression.(type) {
	case ir.Read, ir.Conditional, ir.Coalesce, ir.Box, ir.Narrow, ir.Unwrap, ir.CheckedCast, ir.MaybeOf, ir.Defined,
		ir.Undefined, ir.NumberConstant, ir.BooleanConstant, ir.StringConstant:
		return false
	default:
		// Every other expression is done with its operands once evaluated, so it consumes them when pure.
	}
	return pure(expression)
}

// pure reports whether evaluating an expression can't write a variable, a field, an element or a
// map, call code, or free anything a statement holds: a fixed list of the IR's operations, whatever
// they're made of being pure too. Anything not on the list, an operation added later included, is
// not pure.
func pure(expression ir.Expression) bool {
	if !pureKind(expression) {
		return false
	}
	operands := true
	eachOperand(expression, func(operand ir.Expression) {
		if !pure(operand) {
			operands = false
		}
	})
	return operands
}

// pureKind reports whether an expression's own operation is on pure's list, whatever its operands.
func pureKind(expression ir.Expression) bool {
	switch expression.(type) {
	case ir.NumberConstant, ir.BooleanConstant, ir.StringConstant, ir.Read, ir.Undefined,
		ir.Unary, ir.Binary, ir.NumberToString, ir.BooleanToString, ir.Concat, ir.FunctionLength, ir.Length,
		ir.StringLength,
		ir.CharacterCodeAt, ir.StringIndex, ir.ArrayIndex, ir.Property, ir.MapGet, ir.MapHas, ir.MapSize, ir.HasOwn,
		ir.IsUndefined, ir.Unwrap, ir.MaybeOf, ir.Box, ir.Narrow, ir.TypeOf, ir.Conditional, ir.Coalesce,
		ir.MathCall, ir.NumberCall, ir.ToFixed, ir.NumberFormat, ir.Trim, ir.StringCall, ir.CodePoints,
		ir.ArraySearch, ir.ViewElement, ir.CheckedCast, ir.UnionToString, ir.MaybeToString, ir.Defined, ir.InstanceOf,
		// A weak collection's lookups read its table and the key's handle, and write neither. Its delete
		// isn't here: removing an entry writes the table and lets go of the handle, as MapDelete isn't; nor
		// is a WeakMap's set, which keeps the key's handle and the value (region_plan.go's escape reads that).
		ir.WeakCollectionHas, ir.WeakMapGet:
	default:
		return false
	}
	return true
}

// eachOperand visits the expressions an IR node holds directly.
func eachOperand(expression ir.Expression, visit func(ir.Expression)) {
	var each func(value reflect.Value)
	each = func(value reflect.Value) {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() {
				return
			}
			if operand, ok := value.Interface().(ir.Expression); ok {
				visit(operand)
				return
			}
			each(value.Elem())
		case reflect.Struct:
			for index := 0; index < value.NumField(); index++ {
				each(value.Field(index))
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				each(value.Index(index))
			}
		}
	}
	each(reflect.ValueOf(expression))
}

// chainRoot follows strong field loads only. A weak handle is not an owner of its
// target, so a weak read deliberately ends the chain. Names conservatively match
// every holder: the native IR does not retain the checker's related-holder types.
//
// Mutates: names collects each field the chain loads, for chainUnchanged to hold against every write.
func chainRoot(expression ir.Expression, names map[string]bool) (int, bool) {
	switch expression := expression.(type) {
	case ir.Property:
		if expression.Method || expression.Optional || expression.Object.Type() == ir.Weak {
			return 0, false
		}
		names[expression.Name] = true
		return chainRoot(expression.Object, names)
	case ir.Defined:
		return chainRoot(expression.Value, names)
	case ir.Read:
		return expression.Local, true
	default:
		// Every other expression ends the chain with no local at its root.
	}
	return 0, false
}

// chainUnchanged proves fields remain held throughout a scope and every call it
// can make. Visiting a recursive target once suffices: all its statements are
// checked, not just the path returning to the call. Unknown callbacks refuse.
func chainUnchanged(program *ir.Program, body []ir.Statement, names map[string]bool) bool {
	seen := map[int]bool{}
	safe := true
	var statements func([]ir.Statement)
	target := func(index int) {
		if safe && !seen[index] {
			seen[index] = true
			statements(program.Functions[index].Body)
		}
	}
	statements = func(body []ir.Statement) {
		for _, statement := range body {
			if !safe {
				return
			}
			if write, ok := statement.(ir.SetProperty); ok && names[write.Name] {
				safe = false
			}
			walkStatement(statement, func(expression ir.Expression) {
				if !safe {
					return
				}
				switch expression := expression.(type) {
				case ir.Call:
					for _, index := range program.CallTargets(expression) {
						target(index)
					}
				case ir.CallClosure, ir.ArrayMap, ir.ArrayVisit, ir.ArrayReduce, ir.ArrayFrom, ir.MapForEach,
					ir.ArraySort:
					targets := program.ClosureTargets(expression)
					if targets.Unknown {
						safe = false
					}
					for _, index := range targets.Functions {
						target(index)
					}
				case ir.ObjectLiteral:
					if expression.Spread != nil {
						safe = false
					}
				case ir.ArrayLiteral, ir.ArrayPush, ir.MakeClosure, ir.MakeError:
					// These operations do not remove fields. Their operands are walked too.
				default:
					if !pureKind(expression) {
						safe = false
					}
				}
			}, statements)
		}
	}
	statements(body)
	return safe
}
