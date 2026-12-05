package lower

import (
	"maps"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// collectViewedElements runs the view key's pre-pass once a lowering: a copy of the cached answer where this
// lowering may take one, else its own walk (walkViewedElements).
func (lowering *lowering) collectViewedElements(modules []*ast.SourceFile) error {
	if lowering.viewedElements == nil || !lowering.viewedElementsFresh() {
		return lowering.walkViewedElements(modules)
	}
	key := viewedElementsKey{checker: lowering.checker, program: lowering.program}
	if answer, found := lowering.viewedElements.answers[key]; found && slices.Equal(answer.modules, modules) {
		if viewedElementsCompare.Load() {
			lowering.viewedElementsCompared(answer)
		}
		lowering.moduleOrdered = viewedElementsOrdering(answer.moduleOrdered)
		lowering.moduleOrders = answer.moduleOrders
		lowering.cyclicModules = answer.cyclicModules
		// Clones, since a lowering writes its own maps and every later lowering's copy comes from these.
		lowering.provenModuleReads = maps.Clone(answer.provenModuleReads)
		lowering.entriesRecords = maps.Clone(answer.entriesRecords)
		return viewedElementsStop(answer.stop)
	}
	stop := lowering.walkViewedElements(modules)
	if lowering.viewedElements.answers == nil {
		lowering.viewedElements.answers = map[viewedElementsKey]viewedElementsAnswer{}
	}
	// Other modules for the same checker and program replace the held answer, as another entry replaces
	// moduleOrder's.
	lowering.viewedElements.answers[key] = lowering.viewedElementsTaken(modules, stop)
	return stop
}

// viewedElementsFresh is whether everything the walk reads or writes on the lowering is at a fresh lowering's
// zero, so its answer is the checker's and the program's alone and a hit's copies replace nothing.
func (lowering *lowering) viewedElementsFresh() bool {
	// concrete instantiates every type the walk asks about through a type mapper.
	return lowering.typeMapper == nil &&
		// representationReason answers a generic's type parameters from its substitution.
		len(lowering.substitution) == 0 &&
		// slotType answers a kept slot before the checker's contextual type.
		len(lowering.slots.explicit) == 0 &&
		// intersectionViewFamily answers past its depth bound by how many intersections are being described.
		lowering.intersectionViewDepth == 0 &&
		// The walk fills a lowering's own element key, which the cache doesn't hold.
		lowering.elementKey == nil &&
		// A held module order answers moduleOrder without its side effects, and a hit would replace it, as it
		// would each of these others the walk writes.
		lowering.moduleOrdered == nil &&
		lowering.moduleOrders == 0 &&
		!lowering.cyclicModules &&
		lowering.provenModuleReads == nil &&
		// entriesRecordLiteral answers from its memo, and a hit would replace the memo.
		lowering.entriesRecords == nil &&
		// objectIntersection ends a field that holds an intersection already being proven.
		len(lowering.objectIntersections) == 0
}

// viewedElementsTaken is this lowering's answer as the walk over modules left it, in copies, so nothing the
// lowering writes later reaches the answer.
func (lowering *lowering) viewedElementsTaken(modules []*ast.SourceFile, stop error) viewedElementsAnswer {
	return viewedElementsAnswer{
		modules:           slices.Clone(modules),
		stop:              viewedElementsStop(stop),
		moduleOrdered:     viewedElementsOrdering(lowering.moduleOrdered),
		moduleOrders:      lowering.moduleOrders,
		cyclicModules:     lowering.cyclicModules,
		provenModuleReads: maps.Clone(lowering.provenModuleReads),
		entriesRecords:    maps.Clone(lowering.entriesRecords),
	}
}

// viewedElementsCompared walks the program on a scratch copy of this lowering beside an answer taken from the
// cache, and panics where the walk's answer isn't the cached one. The guards hold every field the walk writes at
// its zero, so the copy's walk writes none of this lowering's, which goes on from the cached answer, as it would
// without the comparison.
func (lowering *lowering) viewedElementsCompared(answer viewedElementsAnswer) {
	scratch := *lowering
	stop := scratch.walkViewedElements(answer.modules)
	if differences := viewedElementsDifferences(answer, &scratch, stop); len(differences) != 0 {
		// Invariant: the guards hold every field walkViewedElements reads at its zero, so a walk of the same modules
		// over the same checker and program gives the answer the cache holds.
		panic(
			"viewed elements comparison (#hjspb3b): the cached answer for this checker and program " +
				"isn't a fresh walk's; " +
				strings.Join(differences, "; "),
		)
	}
}
