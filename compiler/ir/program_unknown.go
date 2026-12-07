package ir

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

// UnknownElementRepresentationStop is the whole run-time NotYet both backends say when a read of an unknown[]
// element with no target meets a slot it can't decode honestly: a tuple, which natively can't answer
// Array.isArray or length as Node does, or a representation the reader doesn't know. It's a backstop: lowering
// stops a tuple in an element's reach at the handoff (unknownElementView), and a scalar array never reaches the
// read (#v6st7tf, lifted by #jkq7srk).
const UnknownElementRepresentationStop = "an unknown[] element in a representation that isn't read yet (#v6st7tf)"
