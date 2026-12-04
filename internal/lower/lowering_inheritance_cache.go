package lower

import (
	"maps"
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// noteInheritance fills derivedAncestors once a lowering: a copy of the cached answer where this lowering has a
// cache, else its own walk (walkInheritance). It needs no guard, as collectViewedElements' viewedElementsFresh
// is: the walk reads nothing of the lowering's but the checker and the program the key holds, and writes
// derivedAncestors alone, whole, which a hit replaces as the walk would (#hjspb3b).
func (lowering *lowering) noteInheritance(modules []*ast.SourceFile) {
	if lowering.inheritance == nil {
		lowering.walkInheritance(modules)
		return
	}
	key := inheritanceKey{checker: lowering.checker, program: lowering.program}
	if answer, found := lowering.inheritance.answers[key]; found && slices.Equal(answer.modules, modules) {
		if inheritanceCompare.Load() {
			lowering.inheritanceCompared(answer)
		}
		// A clone, since a lowering holds its own map and every later lowering's copy comes from this one
		// (#hjspb3b).
		lowering.derivedAncestors = maps.Clone(answer.derivedAncestors)
		return
	}
	lowering.walkInheritance(modules)
	if lowering.inheritance.answers == nil {
		lowering.inheritance.answers = map[inheritanceKey]inheritanceAnswer{}
	}
	// Other modules for the same checker and program replace the held answer, as another entry replaces
	// moduleOrder's (#hjspb3b).
	lowering.inheritance.answers[key] = inheritanceAnswer{
		modules:          slices.Clone(modules),
		derivedAncestors: maps.Clone(lowering.derivedAncestors),
	}
}

// inheritanceCompared walks the program on a scratch copy of this lowering beside an answer taken from the cache,
// and panics where the walk's derivedAncestors isn't the cached one. The walk gives the copy a map of its own, so
// this lowering goes on from the cached answer, as it would without the comparison (#hjspb3b).
func (lowering *lowering) inheritanceCompared(answer inheritanceAnswer) {
	scratch := *lowering
	scratch.walkInheritance(answer.modules)
	if !maps.Equal(answer.derivedAncestors, scratch.derivedAncestors) {
		// Invariant: an answer is cached under the checker and program it was walked over, and the walk reads
		// nothing else, so a fresh walk finds the same ancestors; a difference is a cache keyed wrong.
		panic(
			"inheritance comparison (#hjspb3b): the cached answer for this checker and program isn't a fresh walk's; " +
				"derivedAncestors: only cached " +
				inheritanceOnly(answer.derivedAncestors, scratch.derivedAncestors) +
				", only fresh " +
				inheritanceOnly(scratch.derivedAncestors, answer.derivedAncestors),
		)
	}
}
