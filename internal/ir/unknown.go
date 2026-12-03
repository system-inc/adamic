package ir

// HasProperty observes presence, including inherited names, without reading a value.
type HasProperty struct {
	Object Expression
	Name   string
}

func (HasProperty) Type() Type { return Boolean }

// DynamicProperty reads a runtime-tagged value. Its type remains unknown until narrowed.
type DynamicProperty struct {
	Object Expression
	Name   string
}

func (DynamicProperty) Type() Type { return Union }

// DynamicKeyedProperty dispatches a read by runtime shape and name. Reflect marks
// Reflect.get(Object(v), k, v), where the gate proves the target and receiver are the same
// value. The getter is called with that receiver. The descriptor helper transfers an owned
// getter result or retains a borrowed field for the caller. Readonly views keep their syntax guard.
type DynamicKeyedProperty struct {
	Object  Expression
	Key     Expression
	Reflect bool
}

func (DynamicKeyedProperty) Type() Type { return Union }

// DynamicKeyedGetterTargets bounds the callees of the runtime descriptor lookup. Static class
// and object literal accessors stop before dispatch. A string constant can only select its name.
func (program *Program) DynamicKeyedGetterTargets(read DynamicKeyedProperty) []int {
	if !read.Reflect {
		return nil
	}
	key, constant := read.Key.(StringConstant)
	var targets []int
	for _, class := range program.Classes {
		if class.Static || class.Literal {
			continue
		}
		for _, accessor := range class.Accessors {
			if accessor.Getter >= 0 && (!constant || accessor.Name == program.Strings[key.Index]) {
				targets = append(targets, accessor.Getter)
			}
		}
	}
	return targets
}

func (program *Program) DynamicKeyedMayThrow(read DynamicKeyedProperty) bool {
	for _, target := range program.DynamicKeyedGetterTargets(read) {
		if program.Functions[target].MayThrow {
			return true
		}
	}
	return false
}

// UnknownKind is what String(Value) needs to know of an unknown to dispatch it (lower/to_primitive.go):
// one of the UnknownKind numbers below, numbered once here for lowering and both backends. It reads
// only the value's own tags, and never calls.
type UnknownKind struct{ Value Expression }

func (UnknownKind) Type() Type { return Number }

// The numbers UnknownKind answers, in the order native's adamic_union_kind lists them. A tuple is an
// array on the JavaScript backend, so the two share UnknownArray, and a record is a plain object
// there, so it shares UnknownObject.
const (
	UnknownUndefined = iota
	UnknownNull
	UnknownNumber
	UnknownBoolean
	UnknownString
	UnknownError
	UnknownInstance
	UnknownStaticClass
	UnknownObject
	UnknownArray
	UnknownFunction
	UnknownCollection
	UnknownTypedArray
	UnknownOther
)

// OwnFunction is whether Object, an object UnknownKind called UnknownObject, has an own property
// Name holding a function, as ToPrimitive asks of toString and valueOf before it calls one. A
// property that's there and holds anything else isn't one, as ToPrimitive skips it.
type OwnFunction struct {
	Object Expression
	Name   string
}

func (OwnFunction) Type() Type { return Boolean }

// ErrorToString is Error.prototype.toString of Value, an Error UnknownKind called UnknownError: its
// name and message joined by ": ", or whichever one isn't empty. A Node-coded host error's is its
// class's own toString, name [code]: message (adamic_error_to_string). The string is new, owned.
type ErrorToString struct{ Value Expression }

func (ErrorToString) Type() Type { return String }

// ArrayOfScalars is whether Array, an array UnknownKind called UnknownArray, has elements, every one a
// number, a boolean, null or undefined, and either a number or a boolean among them or only undefined.
// String's join stops on one as not yet: natively an array of numbers or booleans, or of number |
// undefined, holds them unboxed, its elements saying nothing of their kind, so the one test both
// backends make alike is by the elements, and such an array always passes it when it has any. A null
// is always boxed, so [null, undefined] fails it and joins.
type ArrayOfScalars struct{ Array Expression }

func (ArrayOfScalars) Type() Type { return Boolean }

// JoinEnter is V8's join stack, which String(Array) pushes Array onto before joining its elements:
// false, pushing nothing, when Array is already on it, a join of itself under way, which joins as "".
// Only identity is kept, never a count, since the join's own caller keeps Array alive throughout.
type JoinEnter struct{ Array Expression }

func (JoinEnter) Type() Type { return Boolean }

// JoinLeave pops the array the innermost JoinEnter pushed, however its join ends, a throw included.
type JoinLeave struct{}

func (JoinLeave) Type() Type { return 0 }

// UnknownElementRepresentationStop is the whole run-time NotYet both backends say when a read of an unknown[]
// element with no target meets a slot it can't decode honestly: a tuple, which natively can't answer
// Array.isArray or length as Node does, or a representation the reader doesn't know. It's a backstop: lowering
// stops a tuple in an element's reach at the handoff (unknownElementView), and a scalar array never reaches the
// read (#v6st7tf, lifted by #jkq7srk).
const UnknownElementRepresentationStop = "an unknown[] element in a representation that isn't read yet (#v6st7tf)"
