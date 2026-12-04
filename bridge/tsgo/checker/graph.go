package checker

import (
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

type graph struct {
	program *Program
	checker *checker.Checker
	records []typeRecord
	seen    map[*checker.Type]bool
	names   bool
}

func (graph *graph) id(subjectType *checker.Type) uint64 {
	if subjectType == nil {
		return 0
	}
	id := graph.program.typeIds[subjectType]
	if id == 0 {
		id = uint64(len(graph.program.typeIds)) + 1
		if id > (1<<53)-1 {
			// Invariant: an identity is one more than the types already numbered, each a live checker type in memory,
			// and no program holds anywhere near 2^53 of them.
			panic("type identity space exhausted")
		}
		graph.program.typeIds[subjectType] = id
		graph.program.typesById = append(graph.program.typesById, subjectType)
	}
	return id
}

func (graph *graph) add(subjectType *checker.Type) uint64 {
	id := graph.id(subjectType)
	if subjectType == nil || graph.seen[subjectType] {
		return id
	}
	graph.seen[subjectType] = true
	// Reserve before descending so recursive references terminate.
	index := len(graph.records)
	graph.records = append(graph.records, typeRecord{})
	record := typeRecord{id: id, flags: uint64(subjectType.Flags()), tupleFlags: -1}
	if graph.names {
		record.name = graph.checker.TypeToString(subjectType)
	}
	record.errorType = subjectType.Flags()&checker.TypeFlagsIntrinsic != 0 &&
		subjectType.AsIntrinsicType().IntrinsicName() == "error"
	if checker.IsNonDeferredTypeReference(subjectType) {
		record.target = graph.id(subjectType.Target())
		for _, argument := range checker.Checker_getTypeArguments(graph.checker, subjectType) {
			record.arguments = append(record.arguments, graph.add(argument))
		}
	}
	if subjectType.Flags()&checker.TypeFlagsUnionOrIntersection != 0 {
		for _, part := range subjectType.Types() {
			record.parts = append(record.parts, graph.add(part))
		}
	}
	record.array = checker.Checker_isArrayType(graph.checker, subjectType)
	if checker.IsTupleType(subjectType) {
		record.tupleFlags = int(checker.TupleType_combinedFlags(subjectType.TargetTupleType()))
	}
	// Only type parameters need a constraint in the wire graph. Rest parameters
	// select their constrained root in Inspect before an index type is requested.
	if subjectType.Flags()&checker.TypeFlagsTypeParameter != 0 {
		record.constraint = graph.add(checker.Checker_getBaseConstraintOfType(graph.checker, subjectType))
	}
	graph.records[index] = record
	return id
}

func (graph *graph) write(out *fields) {
	out.number(uint64(len(graph.records)))
	for _, record := range graph.records {
		out.number(record.id)
		out.number(record.flags)
		out.text(record.name)
		out.yes(record.errorType)
		out.number(record.target)
		out.yes(record.array)
		out.text(strconv.Itoa(record.tupleFlags))
		out.number(record.constraint)
		out.number(record.element)
		out.ids(record.parts)
		out.ids(record.arguments)
	}
}
