// Checker facts for the native type-aware rules. No lint predicates live here.
package checker

import "github.com/microsoft/TypeScript/tsc/shim/checker"

// Only immutable AST locations are indexed. Checker facts are recomputed on
// every request, and the index belongs to this program's source-file identity.
type nodeRange struct {
	start, end uint64
}

type typeRecord struct {
	id, flags, target, constraint, element uint64
	name                                   string
	errorType, array                       bool
	tupleFlags                             int
	parts, arguments                       []uint64
}

func constrained(typeChecker *checker.Checker, subjectType *checker.Type) *checker.Type {
	if bound := checker.Checker_getBaseConstraintOfType(typeChecker, subjectType); bound != nil {
		return bound
	}
	return subjectType
}
