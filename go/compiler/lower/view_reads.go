package lower

import (
	"github.com/system-inc/adamic/go/compiler/ir"
	"reflect"
)

// viewRead is what an IR expression does with an object operand it holds, for checked views. A
// value a view admitted stays a checked value under every type it's later seen as (Adamic's rule on
// #80cs7rz), so each expression that can hold one either checks it, reads none of its fields, or is
// NotYet where it may hold one. view_reads_test.go finds every expression type in go/compiler/ir's
// source with an operand and fails on one viewReadOf doesn't class, so a new one can't be forgotten.
type viewRead uint8

const (
	// viewReadChecks reads each field it reads through a check: the view's, at a checked
	// receiver's field read, or the run time's against the declared type.
	viewReadChecks viewRead = iota + 1
	// viewReadsNoField reads no field of an object operand: it moves, compares or tests the
	// reference, or reads only what no view claims.
	viewReadsNoField
	// viewReadNotYet reads fields raw, so it's NotYet where its operand may hold a value from a
	// view's entry, failing closed on unknown reach: the widened read and the whole-object
	// readers (checkViewWidenedReads, checkViewCopies).
	viewReadNotYet
)

// viewReadOf is the one table: each IR expression with an operand, by its class, which the
// post-lowering passes read. Zero is an expression nobody has classed.
func viewReadOf(program *ir.Program, expression ir.Expression) viewRead {
	if road, known := viewArrayRoads[reflect.TypeOf(expression)]; known && !road.handout && !road.noElement {
		return viewReadNotYet
	}
	switch read := expression.(type) {
	case ir.ArrayMap:
		if read.ElementCheck != nil {
			return viewReadChecks
		}
		return viewReadsNoField
	case ir.ArrayVisit:
		if read.ElementCheck != nil {
			return viewReadChecks
		}
		return viewReadsNoField
	case ir.ArrayReduce:
		if read.ElementCheck != nil {
			return viewReadChecks
		}
		return viewReadsNoField
	case ir.ArrayLiteral:
		for _, spread := range read.Spread {
			if spread {
				return viewReadNotYet
			}
		}
		return viewReadsNoField
	default:
		// Every other expression is classed by its kind alone, in the switch below.
	}
	switch read := expression.(type) {
	case ir.Property:
		if program.CheckedRead(read) {
			return viewReadChecks
		}
		return viewReadNotYet
	case ir.ObjectLiteral:
		if read.Spread != nil {
			return viewReadNotYet
		}
		return viewReadsNoField
	case ir.ObjectCall:
		switch read.Method {
		case "assign":
			return viewReadNotYet
		case "values", "entries":
			for _, argument := range read.Arguments {
				if argument.Type() == ir.Array {
					return viewReadNotYet
				}
			}
			// Unchecked, the operand is a literal's own const binding (enumerationProven), whose
			// fields no cast claimed.
			if read.Checked {
				return viewReadChecks
			}
		}
		return viewReadsNoField
	case ir.BoundMethod, ir.JsonEncode:
		return viewReadNotYet
	case ir.JsonStringify:
		if read.Value != nil && read.Value.Type() == ir.Array {
			return viewReadNotYet
		}
		return viewReadsNoField
	case ir.CollectionIterator:
		if read.Collection != nil && read.Collection.Type() == ir.Array {
			return viewReadNotYet
		}
		return viewReadsNoField
	case ir.CheckedCast, ir.DynamicProperty, ir.ViewElement:
		return viewReadChecks
	case ir.DynamicKeyedProperty:
		// As DynamicProperty: what it reads, it reads by the allocation's own runtime shape and
		// gives as a tagged union, never by a type's claim; a getter it calls is a class's, and a
		// view's entry is a plain object with none.
		return viewReadChecks
	case ir.ArrayConcat, ir.ArrayFill, ir.ArrayFrom, ir.ArrayIndex, ir.ArrayIsArray, ir.ArrayJoin, ir.ArrayLiteral,
		ir.ArrayMap, ir.ArrayOfScalars, ir.ArrayPop, ir.ArrayPush, ir.ArrayReduce, ir.ArrayReverse, ir.ArraySearch,
		ir.ArraySlice, ir.ArraySort, ir.ArraySplice, ir.ArrayVisit, ir.Await, ir.Binary, ir.BooleanToString, ir.Box,
		ir.Call, ir.CallClosure, ir.CharacterCodeAt, ir.Coalesce, ir.CodePoints, ir.Comma, ir.Concat, ir.Conditional,
		ir.Defined, ir.Effects, ir.ErrorToString, ir.FileStatus, ir.GeneratorDone, ir.GeneratorNext, ir.HasAccessor,
		ir.HasOwn, ir.HasProperty, ir.InstanceOf, ir.IntlCollatorCompareValue, ir.IntlCollatorNew,
		ir.IsCollectionIterator, ir.IsGenerator, ir.IsMapOrSet, ir.IsNull, ir.IsRegExpGroups, ir.IsUndefined,
		ir.ObjectTag, ir.IterableOf, ir.IteratorNext, ir.JsonDecode, ir.JoinEnter, ir.FunctionLength, ir.Length,
		ir.Logical, ir.LogicalAssignment, ir.MakeError, ir.MapClear, ir.MapDelete, ir.MapEntries, ir.MapForEach,
		ir.MapGet, ir.MapHas, ir.MapKeys, ir.MapNew, ir.MapSet, ir.MapSize, ir.MapValues, ir.MathCall, ir.MaybeOf,
		ir.MaybeToString, ir.Narrow, ir.NodeBufferCall, ir.NodeFsFile, ir.NodeHostCall, ir.NumberCall, ir.NumberFormat,
		ir.NumberToString, ir.ObjectKeys, ir.OwnFunction, ir.ParallelMap, ir.PhantomMember, ir.PlaceholderUse,
		ir.ProcessCall, ir.PromiseValue, ir.ReadBinaryFile, ir.ReadDirectory, ir.ReadTextFile, ir.RecordCall,
		ir.RecordCoalesce, ir.RecordLiteral, ir.RecordStorage, ir.RegExpCall, ir.RegExpGroup, ir.RegExpNew,
		ir.RegExpProperty, ir.SetAdd, ir.SetNew, ir.SetValues, ir.StringCall, ir.StringFromCodes, ir.StringIndex,
		ir.StringIterator, ir.StringLength,
		ir.ToFixed, ir.Trim, ir.Truthy, ir.TypeOf, ir.TypedArrayFill, ir.TypedArrayNew, ir.TypedArraySet,
		ir.TypedArraySort, ir.TypedArraySubarray, ir.Unary, ir.UnionToString, ir.UnknownKind, ir.Unwrap, ir.Utf8At,
		ir.Utf8Length, ir.Void, ir.WeakCollectionDelete, ir.WeakCollectionHas, ir.WeakCollectionNew, ir.WeakMapGet,
		ir.WeakMapSet, ir.WeakOf, ir.WeakSetAdd, ir.WeakTarget, ir.WriteTextFile, ir.Yield:
		return viewReadsNoField
	default:
		// Every other expression is one nobody has classed, which zero says.
	}
	return 0
}
