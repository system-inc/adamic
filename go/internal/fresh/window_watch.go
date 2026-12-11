package fresh

import (
	"slices"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
)

// windowWatch is what the judging pass keeps of one allocation's window: its site once the
// allocation has run, the site's origin, and for each instruction and block it judged, the window's
// own facts. viewed is Confined's: each local a view's value reads, every read of which hands off what
// the local holds; a construction window has none.
type windowWatch struct {
	allocation *ir.Statement
	site       int
	origin     int
	viewed     map[int]bool

	facts        map[flow.InstructionId]*windowFact
	entryExposed map[flow.BlockId]bool
	exitExposed  map[flow.BlockId]bool
	judged       map[flow.BlockId]bool
}

func (watch *windowWatch) fact(id flow.InstructionId) *windowFact {
	fact := watch.facts[id]
	if fact == nil {
		fact = &windowFact{}
		watch.facts[id] = fact
	}
	return fact
}

// confined is whether the allocation's newest instance is made and nobody outside may hold it.
func (watch *windowWatch) confined(analysis *analysis) bool {
	return watch.site >= 0 && !analysis.state.exposed(newest(watch.site))
}

// entered and left keep, for a block the judging pass runs, whether the object is exposed as it
// enters and as it leaves (a suspension lets every local go after the last instruction).
func (watch *windowWatch) entered(analysis *analysis, block flow.BlockId) {
	if analysis.judging {
		watch.judged[block] = true
		watch.entryExposed[block] = !watch.confined(analysis)
	}
}

func (watch *windowWatch) left(analysis *analysis, block flow.BlockId) {
	if analysis.judging {
		watch.exitExposed[block] = !watch.confined(analysis)
	}
}

// ran notes an instruction that has run: the allocation names the object's site, the newest instance
// the local it defines holds and nothing else, and the judging pass keeps whether it's exposed after.
func (watch *windowWatch) ran(analysis *analysis, id flow.InstructionId) {
	instruction := analysis.graph.Instructions[id]
	if instruction.At == watch.allocation && instruction.Part == 0 {
		local := -1
		switch statement := (*instruction.At).(type) {
		case ir.Declare:
			local = statement.Local
		case ir.Assign:
			local = statement.Local
		case ir.AllocateEnvironment, ir.Block, ir.Break, ir.Continue, ir.Debugger, ir.Evaluate, ir.ForOf, ir.If,
			ir.Labeled, ir.Loop, ir.Panic, ir.Return, ir.SetIndex, ir.SetProperty, ir.SourceLine, ir.Switch, ir.Throw,
			ir.Try, ir.WriteLine:
			// Only a declaration or an assignment gives a local the object it makes, so any other leaves no local
			// to read.
		}
		if held, tracked := analysis.state.locals[local]; tracked && len(held.strong) == 1 {
			for made := range held.strong {
				if made > 0 && made == newest(siteOf(made)) {
					watch.site, watch.origin = siteOf(made), analysis.siteOrigin[siteOf(made)]
				}
			}
		}
		if analysis.judging {
			watch.fact(id).opens = true
		}
	}
	if analysis.judging {
		watch.fact(id).exposed = !watch.confined(analysis)
	}
}

// stored notes a field write the judging pass meets whose holder may be the confined object.
func (watch *windowWatch) stored(analysis *analysis, name string, holder value) {
	if !watch.confined(analysis) || !holder.strong[newest(watch.site)] {
		return
	}
	fact := watch.fact(analysis.instruction)
	fact.stores = append(
		fact.stores,
		windowStore{name: name, exact: analysis.statementWrite && len(holder.strong) == 1},
	)
}

// block runs one block's window from its state on entry, handing shown each state the object may be
// seen in: where an instruction or the block's end lets it be held outside, and at a return. A second
// allocation while the last instance is still open closes that one too, since an older instance can be
// seen later. It gives the state before the block's last instruction, for the handler a throw there
// reaches, and after the block.
func (watch *windowWatch) block(
	block *flow.BasicBlock,
	entry windowState,
	shown func(windowState),
) (windowState, windowState) {
	current, before := entry, entry
	for index, id := range block.Instructions {
		if index == len(block.Instructions)-1 {
			before = current
		}
		fact := watch.facts[id]
		if fact == nil {
			continue
		}
		if fact.opens {
			if current.open {
				shown(current)
			}
			current = windowState{reached: true, open: true, ordered: true}
		}
		for _, store := range fact.stores {
			current = current.stored(store)
		}
		if fact.exposed && current.open {
			shown(current)
			current = windowState{reached: true}
		}
	}
	if watch.exitExposed[block.Id] && current.open {
		shown(current)
		current = windowState{reached: true}
	}
	if _, returns := block.Terminal.(*flow.Return); returns && current.open {
		shown(current)
	}
	return before, current
}

// edges hands a block's window to each block after it, as the walk's flowOut hands its state: a
// handler takes either the state before the last instruction or after it. A successor the walk enters
// with the object exposed closes the window handed to it.
func (watch *windowWatch) edges(
	block *flow.BasicBlock,
	before, after windowState,
	shown func(windowState),
	visit func(flow.BlockId, windowState),
) {
	hand := func(successor flow.BlockId, handed windowState) {
		entered := handed
		if watch.entryExposed[successor] && handed.open {
			shown(handed)
			entered = windowState{reached: true}
		}
		visit(successor, entered)
	}
	if throws, ok := block.Terminal.(*flow.MayThrow); ok {
		hand(throws.Next, after)
		hand(throws.Handler, joinWindows(before, after))
		return
	}
	flow.EachSuccessor(block.Terminal, func(successor flow.BlockId) { hand(successor, after) })
}

// settle walks the window over the blocks the judging pass ran, to its fixed point, then once more
// keeping every state the object may be seen in, and reads the window from those.
func (watch *windowWatch) settle(graph *flow.Function) Window {
	window := Window{Written: map[string]bool{}, every: map[string]bool{}}
	for _, fact := range watch.facts {
		for _, store := range fact.stores {
			window.Written[store.name] = true
		}
	}
	in := map[flow.BlockId]windowState{}
	entered := map[flow.BlockId]bool{graph.Entry: true}
	ignore := func(windowState) {
		// The walk to the fixed point keeps no state the object may be seen in; the walk after it does.
	}
	changed := true
	for changed {
		changed = false
		for _, block := range graph.Blocks {
			if !entered[block.Id] || !watch.judged[block.Id] {
				continue
			}
			before, after := watch.block(block, in[block.Id], ignore)
			watch.edges(block, before, after, ignore, func(successor flow.BlockId, handed windowState) {
				joined := handed
				if entered[successor] {
					joined = joinWindows(in[successor], handed)
				}
				if !entered[successor] || !joined.equal(in[successor]) {
					in[successor], entered[successor] = joined, true
					changed = true
				}
			})
		}
	}
	var seen []windowState
	keep := func(state windowState) { seen = append(seen, state) }
	for _, block := range graph.Blocks {
		if !entered[block.Id] || !watch.judged[block.Id] {
			continue
		}
		before, after := watch.block(block, in[block.Id], keep)
		watch.edges(block, before, after, keep, func(flow.BlockId, windowState) {
			// The fixed point above settled what each block is handed, so this walk only keeps what is shown.
		})
	}
	if len(seen) == 0 {
		// Nothing lets the object be seen: no field is one every path shows.
		return window
	}
	for _, name := range seen[0].written {
		window.every[name] = true
	}
	window.Settled = seen[0].ordered
	for _, state := range seen[1:] {
		for name := range window.every {
			if !slices.Contains(state.written, name) {
				delete(window.every, name)
			}
		}
		window.Settled = window.Settled && state.ordered && slices.Equal(state.written, seen[0].written)
	}
	if window.Settled {
		window.Order = slices.Clone(seen[0].written)
	}
	return window
}
