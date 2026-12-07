package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// A generic that instantiates itself deeper at each step (Grow<T> { next?: Grow<Grow<T>> }, or
// G<T> { next?: G<T[]> }, or G<{ v: T }>) is a new type at every level, so a structural walk whose only
// stop is a set of the types it has seen never ends: collectViewedElements ran until Go's stack
// overflowed, and prepareUntaggedStructuralRead after it (#k031ey0). typeNesting counts as tsc's
// isDeeplyNestedType counts: types open on the walk's path that share a recursion identity (a
// reference's target, else an object type's symbol), each with a higher type id than the one before,
// since a deeper instantiation is created after the one it grows from. Past typeNestingLimit of them,
// enter says no, and each walk answers as it does wherever it can't see.
type typeNesting struct {
	open map[typeRecursionKey]typeNestingOpen
}

type typeNestingOpen struct {
	count  int
	lastId int
}

// typeRecursionKey is a type's recursion identity (typeRecursionIdentity): a reference's generic target, or else
// an object type's symbol, the other left nil.
type typeRecursionKey struct {
	target *checker.Type
	symbol *ast.Symbol
}

// typeNestingLimit is how many ever-newer types of one recursion identity may be open on a walk's path.
const typeNestingLimit = 5

// enter reports whether a walk may go into target, and leave closes it again; the walk calls leave
// when it comes back out, on every path.
func (nesting *typeNesting) enter(target *checker.Type) (ok bool, leave func()) {
	identity, identified := typeRecursionIdentity(target)
	if !identified {
		return true, typeNestingNothingOpened
	}
	if nesting.open == nil {
		nesting.open = map[typeRecursionKey]typeNestingOpen{}
	}
	before := nesting.open[identity]
	if int(target.Id()) <= before.lastId {
		return true, typeNestingNothingOpened
	}
	if before.count >= typeNestingLimit {
		return false, typeNestingNothingOpened
	}
	nesting.open[identity] = typeNestingOpen{count: before.count + 1, lastId: int(target.Id())}
	return true, func() { nesting.open[identity] = before }
}

// typeNestingNothingOpened is enter's leave where it opened nothing.
func typeNestingNothingOpened() {
	// enter added nothing to the walk's open types on this path, so there's nothing to close.
}

// typeRecursionIdentity is what tsc's isDeeplyNestedType calls a type's recursion identity: a
// reference's generic target, or an object type's symbol, which an instantiated anonymous type shares
// with every other instantiation of it, and false where it has none.
func typeRecursionIdentity(proven *checker.Type) (typeRecursionKey, bool) {
	if proven == nil || proven.Flags()&checker.TypeFlagsObject == 0 {
		return typeRecursionKey{}, false
	}
	if proven.ObjectFlags()&checker.ObjectFlagsReference != 0 && proven.Target() != nil {
		return typeRecursionKey{target: proven.Target()}, true
	}
	if symbol := proven.Symbol(); symbol != nil {
		return typeRecursionKey{symbol: symbol}, true
	}
	return typeRecursionKey{}, false
}
