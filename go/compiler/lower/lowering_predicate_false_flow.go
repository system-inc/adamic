package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// predicateFalseReads stops at the first read in module that the checker narrowed on the false side
// of a call through a predicate value.
func (lowering *lowering) predicateFalseReads(module *ast.SourceFile) error {
	if lowering.predicateFalse == nil {
		lowering.predicateFalse = &predicateFalseFlow{
			lowering: lowering,
			steps:    map[predicateFalseKey]*predicateFalseStep{},
			calls:    map[*ast.FlowNode]*ast.Node{},
			checked:  map[*ast.Node]bool{},
		}
		lowering.predicateFalse.live = lowering.predicateFalse.escapes()
	}
	if !lowering.predicateFalse.live {
		return nil
	}
	var found error
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if found != nil {
			return true
		}
		if lowering.firstLinkTrapped[node] {
			// A first-link lowering's trapped unit is past judging (first_link_refusals.go).
			return false
		}
		found = lowering.predicateFalse.read(node)
		if found == nil {
			node.ForEachChild(visit)
		}
		return found != nil
	}
	module.AsNode().ForEachChild(visit)
	return found
}

// predicateValued is whether a value of type `subjectType` can be called as a type predicate: some call
// signature of it, or of a union or intersection member, carries one.
func (lowering *lowering) predicateValued(subjectType *checker.Type) bool {
	if subjectType.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range subjectType.Types() {
			if lowering.predicateValued(member) {
				return true
			}
		}
	}
	for _, signature := range lowering.checker.GetSignaturesOfType(subjectType, checker.SignatureKindCall) {
		if predicateOfSignature(lowering.checker, signature) != nil {
			return true
		}
	}
	return false
}
