package lower

import (
	"sort"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

type scanProgramShapeIndex struct {
	finder *scanCycleFinder
	groups []*programShape
	types  map[*checker.Type]*programShape
	cache  map[string][]cycleNode
}

func (index *scanProgramShapeIndex) shape(subjectType *checker.Type) *programShape {
	if shape := index.types[subjectType]; shape != nil {
		return shape
	}
	shape := &programShape{all: map[string]bool{}, required: map[string]bool{}}
	all, required := []string{}, []string{}
	for _, field := range index.finder.lowering.checker.GetPropertiesOfType(subjectType) {
		shape.all[field.Name()] = true
		all = append(all, field.Name())
		if field.Flags()&ast.SymbolFlagsOptional == 0 {
			shape.required[field.Name()] = true
			required = append(required, field.Name())
		}
	}
	sort.Strings(all)
	sort.Strings(required)
	shape.key = programShapeKey(all, required)
	index.types[subjectType] = shape
	return shape
}

func (index *scanProgramShapeIndex) relatedCandidates(subjectType *checker.Type) []cycleNode {
	shape := index.shape(subjectType)
	if candidates, known := index.cache[shape.key]; known {
		return candidates
	}
	candidates := []cycleNode{}
	for _, group := range index.groups {
		if programShapeSubset(shape.required, group.all) || programShapeSubset(group.required, shape.all) {
			candidates = append(candidates, group.candidates...)
		}
	}
	index.cache[shape.key] = candidates
	return candidates
}
