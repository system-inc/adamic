package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// expansiveGenerics refuses a generic instantiated without end once a lowering: the cached stop where this lowering
// has a cache, else its own walk (walkExpansiveGenerics). It needs no guard, as collectViewedElements'
// viewedElementsFresh is: the walk reads nothing of the lowering's but the checker and the program the key holds, and
// writes nothing of it, so a hit leaves the lowering as the walk would (#bmqm0k1).
func (lowering *lowering) expansiveGenerics(modules []*ast.SourceFile) error {
	if lowering.expansiveGenericsHeld == nil {
		return lowering.walkExpansiveGenerics(modules)
	}
	key := expansiveGenericsKey{checker: lowering.checker, program: lowering.program}
	if answer, found := lowering.expansiveGenericsHeld.answers[key]; found && slices.Equal(answer.modules, modules) {
		if expansiveGenericsCompare.Load() {
			lowering.expansiveGenericsCompared(answer)
		}
		return answer.stop
	}
	stop := lowering.walkExpansiveGenerics(modules)
	if lowering.expansiveGenericsHeld.answers == nil {
		lowering.expansiveGenericsHeld.answers = map[expansiveGenericsKey]expansiveGenericsAnswer{}
	}
	// Other modules for the same checker and program replace the held answer, as another entry replaces
	// moduleOrder's (#bmqm0k1).
	lowering.expansiveGenericsHeld.answers[key] = expansiveGenericsAnswer{modules: slices.Clone(modules), stop: stop}
	return stop
}

// expansiveGenericsCompared walks the program on a scratch copy of this lowering beside an answer taken from the
// cache, and panics where the walk's stop isn't the cached one. The walk writes nothing on the lowering today, so the
// copy only keeps this lowering out of reach of a walk that someday does, as inheritanceCompared's keeps this
// lowering's derivedAncestors (#bmqm0k1).
func (lowering *lowering) expansiveGenericsCompared(answer expansiveGenericsAnswer) {
	scratch := *lowering
	fresh := scratch.walkExpansiveGenerics(answer.modules)
	if !expansiveGenericsSame(answer.stop, fresh) {
		// Invariant: walkExpansiveGenerics reads only the modules' syntax and the symbols the checker gives them,
		// and the answer is the walk of the same modules over the same checker and program.
		panic(
			"expansive generics comparison (#bmqm0k1): the cached stop for this checker and program isn't a " +
				"fresh walk's; cached " +
				expansiveGenericsText(answer.stop) +
				", fresh " +
				expansiveGenericsText(fresh),
		)
	}
}
