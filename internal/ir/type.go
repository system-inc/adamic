package ir

// Type is a value's representation. The checker proved the TypeScript type; this is what's left of
// it at runtime.
type Type int

// IsMaybe reports whether a value of the type is one of Maybe's pairs.
func (irType Type) IsMaybe() bool {
	return irType == MaybeNumber || irType == MaybeBoolean
}

// Present is the type a Maybe pair holds when it's present, and any other type itself.
func (irType Type) Present() Type {
	switch irType {
	case MaybeNumber:
		return Number
	case MaybeBoolean:
		return Boolean
	}
	return irType
}

// IsReference reports whether a value of the type lives on the heap and is counted.
func (irType Type) IsReference() bool {
	return irType == String ||
		irType == Object ||
		irType == Array ||
		irType == Map ||
		irType == Record ||
		irType == Closure ||
		irType == Union ||
		irType == Weak ||
		irType == Promise ||
		irType == Generator ||
		irType == WeakCollection ||
		irType.IsTypedArray()
}

// IsTypedArray reports whether the counted value holds an unboxed numeric buffer.
func (irType Type) IsTypedArray() bool {
	return irType == Uint8Array || irType == Uint16Array || irType == Int32Array || irType == Float64Array
}
