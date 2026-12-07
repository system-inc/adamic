package ir

// ObjectLiteral makes an object. With Spread, it's { ...Spread, fields }: a copy of Spread's
// object, whatever its shape, with Fields replaced (each one a field Spread's type has), or, with
// SpreadWith, a fresh object built from Spread's own keys and Fields.
//
// SpreadMaybeUndefined says Spread may be undefined, and then JavaScript's { ...undefined } is
// {}: the object made is Empty, each of the source type's fields the literal doesn't give, as
// undefined (what JavaScript reads from a field that isn't there), with Fields written into it.
type ObjectLiteral struct {
	ProgramRegion bool
	// Record uses counted own-key storage when indexed aliases can add fields.
	Record          bool
	GraphTypes      []int
	SpreadReadiness string
	// Class is the nominal class ID, or zero for a plain object.
	Class                int
	Spread               Expression
	Fields               []Field
	NoReuse              bool
	SpreadMaybeUndefined bool
	Empty                []Field

	// SpreadWith says a field can't land in the slot Spread brings for it: one of another kind than the
	// source's slot, one the source's type makes optional, or one it doesn't declare, which by width the
	// actual source may hold anyway (lower's spreadOverwrite, #k7g6f9h). Natively the object is then
	// adamic_object_spread_with's, whose shape is made at run time from the actual source's own keys,
	// each at its index, then each of Fields the source lacks, appended in the literal's order, every
	// slot the kind of the value that fills it, in Node's key order. Its layout is no static one, so
	// every field it holds is read by name. It is never the source taken over (NoReuse).
	SpreadWith bool

	// SpreadGetters are the getters a spread may run: natively the copy calls the getter of every
	// accessor its source's class chain owns (runtime/object.c's adamic_object_copy_checked), an
	// object literal's own accessors among them, which lowering registers as a class. It is a set
	// read off the accessor registry, never a test of the source's type, since a getter satisfies
	// a declared plain field (Memory's and Compiler's ruling on #qk8rztp S2c-2b): every getter on
	// the chain of every registered class whose instances are assignable to the type the spread
	// sees, and all of them where that type isn't known. Empty when no getter is registered.
	// SpreadSite is lowering's number for the type the spread sees, one-based, zero when unknown.
	SpreadGetters []int
	SpreadSite    int

	// Tuple is a tuple written out, [key, value]: natively an object whose fields are named "0",
	// "1" and on, as every tuple is, and in JavaScript an array, as the source's is. (What 0.2
	// lowers reads a tuple only by its fields, which an object answers the same way, new Map's
	// pairs included: ECMA-262 reads each by "0" and "1".)
	Tuple bool

	// Methods are, for the object a class's constructor makes, the class's methods, which a call
	// through an interface the class implements finds by name (Property.Method).
	Methods []Method
}

func (ObjectLiteral) Type() Type { return Object }

func (ObjectLiteral) node() {}
