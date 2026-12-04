package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

type predicateFalseSearch struct {
	flow      *predicateFalseFlow
	reference *ast.Node
	declared  *checker.Type
	key       string
	index     map[*ast.FlowNode]int
	low       map[*ast.FlowNode]int
	partial   map[*ast.FlowNode]*predicateFalseStep
	stack     []*ast.FlowNode
	stacked   map[*ast.FlowNode]bool
}

func (search *predicateFalseSearch) memo(flow *ast.FlowNode) predicateFalseKey {
	return predicateFalseKey{flow: flow, reference: search.key, declared: search.declared}
}

func (search *predicateFalseSearch) visit(flow *ast.FlowNode) *predicateFalseStep {
	search.index[flow] = len(search.index)
	search.low[flow] = search.index[flow]
	search.stack = append(search.stack, flow)
	search.stacked[flow] = true
	step, next := search.step(flow)
	for _, antecedent := range next {
		if antecedent == nil {
			continue
		}
		if done, finished := search.flow.steps[search.memo(antecedent)]; finished {
			step = predicateFalseFirst(step, done)
			continue
		}
		if _, visited := search.index[antecedent]; !visited {
			step = predicateFalseFirst(step, search.visit(antecedent))
			search.low[flow] = min(search.low[flow], search.low[antecedent])
		} else if search.stacked[antecedent] {
			search.low[flow] = min(search.low[flow], search.index[antecedent])
		}
	}
	search.partial[flow] = step
	if search.low[flow] != search.index[flow] {
		return step
	}
	// flow roots a cycle, or stands alone: each member's answer is all of theirs together.
	start := len(search.stack) - 1
	for search.stack[start] != flow {
		start--
	}
	members := search.stack[start:]
	for _, member := range members {
		step = predicateFalseFirst(step, search.partial[member])
	}
	for _, member := range members {
		search.flow.steps[search.memo(member)] = step
		search.stacked[member] = false
	}
	search.stack = search.stack[:start]
	return step
}

// step is what flow itself says, and the antecedents a path back goes on to.
func (search *predicateFalseSearch) step(flow *ast.FlowNode) (*predicateFalseStep, []*ast.FlowNode) {
	switch {
	case flow.Flags&ast.FlowFlagsUnreachable != 0:
		return nil, nil
	case flow.Flags&ast.FlowFlagsStart != 0:
		// As the checker does, a name, or this inside an arrow, carries narrowing in from the
		// function around it, so a closure made after `if (!test(n)) return` reads the outer step.
		// A hoisted declaration's start has no node, and nothing reaches it from outside.
		reference := search.reference
		if flow.Node != nil && (reference == nil ||
			reference.Kind == ast.KindIdentifier ||
			(reference.Kind == ast.KindThisKeyword && ast.IsArrowFunction(flow.Node))) {
			if outer := flow.Node.FlowNodeData(); outer != nil {
				return nil, []*ast.FlowNode{outer.FlowNode}
			}
		}
		return nil, nil
	case flow.Flags&ast.FlowFlagsAssignment != 0:
		// An assignment to the reference, or to what it's read off, ends what narrowed it before.
		// A compound one reads what came before it.
		if search.reference != nil &&
			(predicateMatchingReference(search.flow.lowering.checker, search.reference, flow.Node) &&
				!predicateCompoundAssignment(flow.Node) ||
				enumTagContainsReference(search.flow.lowering.checker, search.reference, flow.Node)) {
			return nil, nil
		}
		return nil, []*ast.FlowNode{flow.Antecedent}
	case flow.Flags&(ast.FlowFlagsCondition|ast.FlowFlagsSwitchClause) != 0:
		call := search.flow.condition(flow)
		if call != nil && search.narrows(flow, call) {
			return &predicateFalseStep{call: call}, []*ast.FlowNode{flow.Antecedent}
		}
		return nil, []*ast.FlowNode{flow.Antecedent}
	case flow.Flags&(ast.FlowFlagsCall|ast.FlowFlagsArrayMutation|ast.FlowFlagsReduceLabel) != 0:
		// A call narrows only by an assertion, its true direction; a reduce label's target is
		// walked whole where the label is reached.
		return nil, []*ast.FlowNode{flow.Antecedent}
	case flow.Flags&ast.FlowFlagsLabel != 0:
		next := []*ast.FlowNode{}
		for list := flow.Antecedents; list != nil; list = list.Next {
			next = append(next, list.Flow)
		}
		return nil, next
	}
	return &predicateFalseStep{unknown: flow}, nil
}

// narrows is whether the step at flow changes the reference's type, judged against the type
// flowing into it: a false side equal to what came in believes nothing (Compiler's refinement). The
// reading about any reference counts every step. this has no declared type to read here, so it
// counts a step whose call reads this.
func (search *predicateFalseSearch) narrows(flow *ast.FlowNode, call *ast.Node) bool {
	switch {
	case search.reference == nil:
		return true
	case search.declared == nil:
		return predicateFalseReadsThis(call)
	}
	before := predicateFlowType(
		search.flow.lowering.checker,
		search.reference,
		search.declared,
		search.declared,
		nil,
		flow.Antecedent,
	)
	after := predicateFlowType(
		search.flow.lowering.checker,
		search.reference,
		search.declared,
		search.declared,
		nil,
		flow,
	)
	return !checker.Checker_isTypeIdenticalTo(search.flow.lowering.checker, before, after)
}
