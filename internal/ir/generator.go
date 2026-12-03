package ir

// Yield hands its value to the generator's consumer and suspends the body until the next
// GeneratorNext. It appears only as Evaluate{Yield}, a statement: a yield used as a value is not yet
// built, since what next(x) sends in is not modeled (#qk8rztp S5).
type Yield struct {
	Site  int // one-based source site, resolved by lowering only for diagnostics
	Value Expression
}

func (Yield) Type() Type { return 0 }

// GeneratorNext runs the generator Generator holds to its next yield and is the value yielded,
// owned. Once the body has finished, or a throw has left it, it is the zero value of Of and
// GeneratorDone says so; a throw leaves the pending exception set, which the caller tests first when
// any of Functions' ResumeMayThrow says one can. Functions are the generator functions the frame may
// have been made by: one, for a consumer of a direct call, or, in an iterable view's dispatch, every
// function whose generators the view's proof found feeding it, each yielding Of (#qk8rztp S3c-2). The
// step resumes through the frame's own code, so it never needs to know which of them made it.
// Generator is a Generator, or, in an iterable view's dispatch only, the Object-typed local the view
// holds, after IsGenerator said it is one (checkGeneratorRoads).
type GeneratorNext struct {
	Generator Expression
	Functions []int
	Of        Type
}

func (next GeneratorNext) Type() Type { return next.Of }

// IteratorNext is a hand-driven `x.next()` through an IterableIterator<T> parameter a generator
// feeds (#qk8rztp S2c-2b): the result object iterator.next() gives, owned by the caller, as Node's
// is, a fresh { value, done } each call. Iterator is the parameter's read, through the narrowing's
// Defined or not. A generator steps, and the value it yields, held as Of (a number, a boolean or a
// reference), is moved into the result; once its body has finished, or a throw has left it, the
// result is done. A collection's iterator, when Collection says one feeds the parameter too, runs its
// own next. Function is the one generator function whose frames reach it, whose ResumeMayThrow says
// whether the caller tests for a throw (IteratorNextMayThrow); natively a throw builds no result.
// Site is where the next is, which the loud default for anything else names. Lowering makes it only
// by rewriting the S2c-2a CallClosure over next once the origins are proven (lower/iterable_views.go).
type IteratorNext struct {
	Iterator   Expression
	Function   int
	Of         Type
	Collection bool
	Site       string
}

func (IteratorNext) Type() Type { return Object }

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

// IsGenerator is whether the object an iterable view holds is a generator, read from its heap kind,
// never its static type: the view's per-step dispatch (lower/iterable_views.go) steps one only by
// GeneratorNext and GeneratorDone.
type IsGenerator struct{ Value Expression }

func (IsGenerator) Type() Type { return Boolean }

// IsCollectionIterator is whether the object an iterable view holds is a Map's or a Set's library
// iterator, read from the runtime object itself, never its static type: the view's dispatch steps
// one only by the library iterator's own step (lower/library_map_set.go's libraryIteratorStep).
type IsCollectionIterator struct{ Value Expression }

func (IsCollectionIterator) Type() Type { return Boolean }

// IsMapOrSet is whether the object an iterable view holds is a Map or a Set, read from its heap kind,
// never its static type: the view's dispatch steps one only by a collection iterator it makes over it
// at the loop's start (lower/iterable_views.go, #8vcnjma). A Map and a Set share one heap kind
// natively, so which iterator is made is the view's proof's to say. An array has its own test,
// ArrayIsArray.
type IsMapOrSet struct{ Value Expression }

func (IsMapOrSet) Type() Type { return Boolean }

// GeneratorDone is whether the generator's last GeneratorNext found the body finished.
type GeneratorDone struct {
	Generator Expression
}

func (GeneratorDone) Type() Type { return Boolean }

// HasGenerators is a program with a generator function.
func (program *Program) HasGenerators() bool {
	for _, function := range program.Functions {
		if function.Generator {
			return true
		}
	}
	return false
}

// GeneratorNextMayThrow is a step that can leave a throw pending: one where a throw can leave the body
// of any function its frame may have been made by, since which one it was is known only at run time.
func (program *Program) GeneratorNextMayThrow(next GeneratorNext) bool {
	for _, function := range next.Functions {
		if program.Functions[function].ResumeMayThrow {
			return true
		}
	}
	return false
}

// IteratorNextMayThrow is a hand-driven next() that can leave a throw pending: one whose generator's
// body a throw can leave. A collection's iterator's next throws nothing.
func (program *Program) IteratorNextMayThrow(next IteratorNext) bool {
	return program.Functions[next.Function].ResumeMayThrow
}
