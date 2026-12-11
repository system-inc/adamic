package fresh

import (
	"slices"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
)

// freshness is the whole program's proof.
type freshness struct {
	ownership bool
	queries   []TransferAnswer
	program   *ir.Program
	summaries map[int]*summary
	origins   map[originKey]int
	writes    map[writeKey]*Write

	// top is set once summaries are given up on: every call's result is outside, every argument
	// escapes, and nothing is deferred.
	top bool

	// direct is each function only ever called by ir.Call, with no parameter a closure captures:
	// its parameters are placeholders, and what it can't prove is judged where it's called.
	direct map[int]bool

	// window is the construction window ConstructionWindow watches, nil for every other proof.
	window *windowWatch
}

func (proof *freshness) writeResults() []Write {
	keys := make([]writeKey, 0, len(proof.writes))
	for key := range proof.writes {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(left, right writeKey) int {
		if left.function != right.function {
			return left.function - right.function
		}
		if left.instruction != right.instruction {
			return int(left.instruction) - int(right.instruction)
		}
		return left.ordinal - right.ordinal
	})
	writes := []Write{}
	for _, key := range keys {
		writes = append(writes, *proof.writes[key])
	}
	return writes
}

// analyze interprets a function to its fixed point, judges its writes, and returns its summary.
func (proof *freshness) analyze(function int, graph *flow.Function) *summary {
	analysis := &analysis{
		proof:       proof,
		function:    function,
		graph:       graph,
		sites:       map[siteKey]int{},
		sitesOf:     map[flow.InstructionId][]int{},
		iterables:   map[*ir.Statement]int{},
		termObjects: map[term]object{},
		deferred:    map[writeKey]*deferral{},
		window:      proof.window,
	}
	if proof.ownership {
		analysis.graphSites = map[int]bool{}
		analysis.classifiedSites = map[int]bool{}
	}
	analysis.returnedLocal = len(proof.program.Locals)
	analysis.placeholders = function >= 0 && proof.direct[function] && !proof.top
	entry := newState()
	if function >= 0 {
		for index, local := range proof.program.Functions[function].Parameters {
			declared := proof.program.Locals[local]
			if !mutable(declared.Type) || declared.Captured {
				continue
			}
			if analysis.placeholders {
				parameter := analysis.placeholder(term{parameter: index})
				entry.locals[local] = value{strong: objects{parameter: true}, weak: objects{parameter: true}}
			} else {
				entry.locals[local] = outsideValue()
			}
		}
	}
	in := map[flow.BlockId]*state{graph.Entry: entry}
	position := map[flow.BlockId]int{}
	for index, block := range graph.Blocks {
		position[block.Id] = index
	}
	pending := map[flow.BlockId]bool{graph.Entry: true}
	for len(pending) > 0 {
		// The earliest pending block in reverse postorder, so a loop's body is walked before its exit.
		var block *flow.BasicBlock
		for id := range pending {
			candidate, _ := graph.Block(id)
			if block == nil || position[candidate.Id] < position[block.Id] {
				block = candidate
			}
		}
		delete(pending, block.Id)
		before, after := analysis.block(block, in[block.Id])
		analysis.flowOut(block, before, after, func(successor flow.BlockId, out *state) {
			if in[successor] == nil {
				in[successor] = out.copy()
				pending[successor] = true
			} else if in[successor].join(out) {
				pending[successor] = true
			}
		})
	}
	// At the fixed point, once more, judging every write, and joining the states the function
	// leaves by.
	analysis.judging = true
	exit := newState()
	exited := false
	for _, block := range graph.Blocks {
		if in[block.Id] == nil {
			continue
		}
		_, after := analysis.block(block, in[block.Id])
		switch block.Terminal.(type) {
		case *flow.Return, *flow.Throw:
			// Leaving, either way: what it did on the way is its callers' to know.
			exit.join(after)
			exited = true
		case *flow.Goto, *flow.If, *flow.Unreachable, *flow.MayThrow, *flow.Choose, *flow.Suspend, *flow.Yield:
			// Each goes on to another block of the function, or is never reached, so none leaves it.
		}
	}
	if function < 0 || !exited {
		// Never leaving, its callers never judge what it deferred.
		for key, deferred := range analysis.deferred {
			analysis.proof.unproven(
				key,
				deferred.write,
				deferred.write.Why+", in a function that never returns or throws",
			)
		}
		return nil
	}
	return analysis.summarize(exit)
}

// record notes a write the first time it's met in a round, proven until something says otherwise.
func (proof *freshness) record(key writeKey, write Write) *Write {
	recorded := proof.writes[key]
	if recorded == nil {
		first := write
		recorded = &first
		recorded.Proven, recorded.Why = true, ""
		proof.writes[key] = recorded
	}
	return recorded
}

// unproven marks a write as one that may close a cycle, keeping the first reason found.
func (proof *freshness) unproven(key writeKey, write Write, why string) {
	recorded := proof.record(key, write)
	if recorded.Proven {
		recorded.Proven, recorded.Why = false, why
	}
}

func (proof *freshness) origin(key originKey) int {
	origin, ok := proof.origins[key]
	if !ok {
		origin = len(proof.origins)
		proof.origins[key] = origin
	}
	return origin
}

func (proof *freshness) functionName(function int) string {
	if function < 0 {
		return "the top level"
	}
	return proof.program.Functions[function].Name
}
