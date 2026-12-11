package ir

// IterableOf is a generator held where a slot typed Iterable<T> or IterableIterator<T> is, an
// object: the only door from a Generator value to an Object-typed slot (Compiler, on #qk8rztp S2c-1).
// It is a direct call's argument and nothing else (checkGeneratorRoads): a module function's Call,
// or since S3c-1 a nested callee's CallClosure bounded to one function (#qk8rztp S3c-1). It adds no
// retain or release of its own: the call's result is the caller's temporary, the callee borrows it,
// and the caller lets go of it after the call. Natively it is a pointer cast; on JavaScript, the
// value.
//
// Of says what Value is: zero for a generator, as above, or Map or Array for a built-in Map, Set or
// array handed into a program function's Iterable<T> parameter by the same door (#8vcnjma), which the
// parameter's one for-of steps by what the object is at run time (lower/iterable_views.go). Value is
// then whatever the argument lowered to, a read or a temporary, owned as any argument is.
type IterableOf struct {
	Value Expression
	Of    Type
	Site  int // one-based site, resolved by lowering only for diagnostics
}

func (IterableOf) Type() Type { return Object }

func (IterableOf) node() {}
