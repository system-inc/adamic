package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// rangeOperands answers whether a Union operand may be a range type's value: by the checker's type where the
// IR keeps one, a local's (localTypes), and otherwise by where the value came from, through the shared flow
// graph's sources (a parameter's arguments, a local's writes, a helper's returns), failing closed on any it
// can't place. A call of a function lowered from a declaration is judged by the return type it declares, and a
// field read by its name (rangeFieldNamed). A box and a literal made in place are their values: a slot's range
// type is answered where the slot is read, never where a value enters it. The graph is built at the first
// question that needs it.
type rangeOperands struct {
	lowering *lowering
	graph    *allocationFlowGraph
}

func (operands *rangeOperands) flow() *allocationFlowGraph {
	if operands.graph == nil {
		operands.graph = operands.lowering.flowGraph(operands.lowering.result)
	}
	return operands.graph
}

// held walks back from operand to what made it, and says whether any of it may be a range type's value.
func (operands *rangeOperands) held(operand ir.Expression) bool {
	queue := []ir.Expression{operand}
	visited := map[int]bool{}
	// sources queues a graph node's sources, and says true where the node may hold a value the graph can't
	// place, or has no source at all.
	sources := func(node int) bool {
		if visited[node] {
			return false
		}
		visited[node] = true
		graph := operands.flow()
		if _, unknown := graph.unknownAt(node); unknown || len(graph.sources[node]) == 0 {
			return true
		}
		queue = append(queue, graph.sources[node]...)
		return false
	}
	for len(queue) != 0 {
		next := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		switch queued := next.(type) {
		case nil:
			return true
		case ir.Read:
			if proven, typed := operands.lowering.localTypes[queued.Local]; typed {
				if operands.lowering.holdsRangeUnion(proven) {
					return true
				}
				for _, also := range operands.lowering.localAlso[queued.Local] {
					if operands.lowering.holdsRangeUnion(also) {
						return true
					}
				}
				continue
			}
			if sources(queued.Local + 1) {
				return true
			}
		case ir.Call:
			targets := operands.lowering.result.CallTargets(queued)
			if len(targets) == 0 {
				return true
			}
			for _, target := range targets {
				// A function lowered from a declaration gives back a value of the type it declares, whatever it
				// returns was held as before (a Box makes no type of its own), so that type answers; a helper
				// lowering made is followed to what it returns.
				if declaration := operands.lowering.functionNodes[target]; declaration != nil {
					if operands.lowering.holdsRangeUnion(operands.lowering.checker.GetReturnTypeOfSignature(
						operands.lowering.checker.GetSignatureFromDeclaration(declaration),
					)) {
						return true
					}
					continue
				}
				if sources(operands.flow().resultNode(target)) {
					return true
				}
			}
		case ir.CallClosure:
			targets := operands.lowering.result.ClosureTargets(queued)
			if targets.Unknown || len(targets.Functions) == 0 {
				return true
			}
			for _, target := range targets.Functions {
				if sources(operands.flow().resultNode(target)) {
					return true
				}
			}
		case ir.Box:
			// A box of an array may be the NodeArray a range type takes, so it counts, failing closed: a reader
			// that reads a layout raw and is handed a boxed array stops. Lower's condition on #hae423v: following
			// the box to its value would let a NodeArray-typed local's box past every such reader with no
			// witness. A reader that asks the kind (an in test, a dynamic read) never asks this. Any other box
			// holds its value as it was before a union slot took it, so it's followed.
			if queued.Value == nil || queued.Value.Type() == ir.Array {
				return true
			}
			queue = append(queue, queued.Value)
		case ir.Conditional:
			queue = append(queue, queued.WhenTrue, queued.WhenNot)
		case ir.Coalesce:
			queue = append(queue, queued.Value)
			if queued.Panic == nil {
				queue = append(queue, queued.Fallback)
			}
		case ir.Logical:
			queue = append(queue, queued.Left, queued.Right)
		case ir.Comma:
			queue = append(queue, queued.Right)
		case ir.Effects:
			queue = append(queue, queued.Result)
		case ir.Narrow:
			queue = append(queue, queued.Value)
		case ir.Unwrap:
			queue = append(queue, queued.Value)
		case ir.Defined:
			queue = append(queue, queued.Value)
		case ir.CheckedCast:
			queue = append(queue, queued.Value)
		case ir.Property:
			if operands.lowering.rangeFieldNamed(queued.Name) {
				return true
			}
		case ir.DynamicProperty:
			if operands.lowering.rangeFieldNamed(queued.Name) {
				return true
			}
		case ir.Undefined, ir.Null, ir.NumberConstant, ir.StringConstant, ir.BooleanConstant:
		case ir.ObjectLiteral, ir.ArrayLiteral:
			// A value made right here, an object or an array of its own type; a slot that takes it as a range
			// type is answered where the slot is read, as a box's is.
		default:
			// A value read out of storage the IR keeps no type for: an element, a map's or a record's value, a
			// dynamic key's read, a settled promise.
			return true
		}
	}
	return false
}
