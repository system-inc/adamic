package native

import (
	"fmt"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
)

// generatorFunction emits a generator (#qk8rztp S1c): its resume function, which runs the body
// from the frame's state to the next way out, its code record, and the function a call calls, which
// makes the frame and runs none of the body. The body is cut into regions at each yield, as an async
// function's is at each await, and its blocks are emitted by the same suspensionBlocks.
//
// The frame is runtime/generator.h's: every local and parameter in a cell, each counted cell owning
// its value or holding `NULL`, so finish and the drop walk need no state. A yield first hands over its
// value, owned, then kills every counted cell the resume never reads again (flow.LiveIn of the block
// it resumes at), so a suspended generator holds only what it will use. A cell the graph doesn't
// track (one an expression assigns) counts as live and is never killed. Unlike an async frame, no
// cell borrows another's value (asyncBorrowedSlots): its premise, that both slots survive every
// suspension, fails across a yield, whose kill set can release a source while its alias is live.
//
// A nested generator (#qk8rztp S3a) is a closure: it is called the way every closure is (adamic_code),
// through the carrier its call names, and its entry retains that carrier into the frame's self, so
// its resume reads its parent's cells through self->cells, as any closure's body does, at every step,
// however soon whatever made the carrier lets go of it.
func (nativeEmitter *emitter) generatorFunction(index int) string {
	function := &nativeEmitter.program.Functions[index]
	identity := stableName("fn", nativeEmitter.sourceReadable(index), nativeEmitter.functionKey(index, map[int]bool{}))
	graph := flow.Build(nativeEmitter.program, index)
	regions := flow.CutAsync(graph)
	if len(regions.Roots) == 0 || regions.Roots[0] != graph.Entry {
		// Invariant: flow.Build makes the entry its first block, and CutAsync lists roots in block order.
		panic("native: a generator's first region must start at its entry")
	}
	liveIn := flow.LiveIn(graph)
	var sourceLines map[*ir.Statement]ir.SourceLine
	if nativeEmitter.debug {
		sourceLines = asyncSourceLines(function.Body)
	}
	cells := slices.Clone(function.FrameEnvironment)
	nativeEmitter.asyncSlots = map[int]int{}
	nativeEmitter.asyncBorrows = map[int]bool{}
	for position, local := range cells {
		nativeEmitter.asyncSlots[local] = position
		nativeEmitter.program.Locals[local].Borrowed = false
		nativeEmitter.program.Locals[local].Counter = false
	}
	// A cell owns its value when it holds a reference; the walk and the kills read only this flag.
	counted := func(local int) bool {
		return nativeEmitter.program.Locals[local].IterationCell ||
			nativeEmitter.program.Locals[local].Type.IsReference()
	}
	nativeEmitter.function = function
	nativeEmitter.functionIndex = index
	nativeEmitter.indent = 1
	nativeEmitter.scopes = [][]string{nil}
	// Named as functionBody names a function, so a panic and a debugger read the .a name.
	name := function.Name
	if len(function.Source.Declaration) != 0 {
		name = function.Source.Declaration[len(function.Source.Declaration)-1]
	}
	if name == "" {
		name = "<anonymous>"
	}
	var out strings.Builder
	fmt.Fprintf(
		&out,
		"static void adamic_generator_resume_%s(adamic_generator *frame, adamic_value *yielded) {\n",
		identity,
	)
	// The resume runs on its consumer's stack, so it checks it as every emitted function does.
	nativeEmitter.line("%s;", stackCheck(name))
	if function.Closure {
		// The carrier, under the name every captured read and sibling call emits (cellReference,
		// ClosureSelf). A top-level generator declares none, so a read through one can't compile.
		nativeEmitter.line("adamic_closure *self = frame->self; (void)self;")
	}
	nativeEmitter.line("switch (frame->state) {")
	for state, root := range regions.Roots {
		nativeEmitter.line("case %d: goto adamic_generator_block_%d;", state, root)
	}
	nativeEmitter.line("default: adamic_unreachable();")
	nativeEmitter.line("}")
	nativeEmitter.suspensionBlocks(graph, regions, "adamic_generator_block", sourceLines, func(
		block *flow.BasicBlock,
		result ir.Expression,
		waiting string,
	) {
		switch terminal := block.Terminal.(type) {
		case *flow.Yield:
			if waiting == "" {
				// Invariant: lowering refuses a yield without a value, so a yield's block ends reading its value.
				panic("native: a yield with no value instruction")
			}
			of := function.Yields
			value := waiting
			if of.IsReference() {
				// Retained before any kill below can release the cell it was read from.
				value = nativeEmitter.kept(waiting)
			}
			nativeEmitter.line("*yielded = (adamic_value){.%s = %s};", member(of), slotted(of, value))
			live := liveIn[terminal.Next]
			for position, local := range cells {
				declared := nativeEmitter.program.Locals[local]
				if counted(local) &&
					!declared.Captured &&
					!declared.ExpressionAssigned &&
					!declared.Global &&
					!live[flow.DeclarationId(local+1)] {
					nativeEmitter.line("adamic_generator_kill(frame, %d);", position)
				}
			}
			nativeEmitter.end()
			nativeEmitter.line("frame->state = %d;", regions.Owner[terminal.Next])
			nativeEmitter.line("frame->status = adamic_generator_status_suspended;")
			nativeEmitter.line("return;")
		case *flow.Return:
			if result != nil {
				// Invariant: lowering refuses a generator's return with a value (lower/statements.go).
				panic("native: a generator returning a value")
			}
			nativeEmitter.end()
			// Nothing may follow finish but the return: finish releases self and the frame's cells, and
			// the resume's local self is borrowed from the frame (Memory's should on #qk8rztp S3a).
			nativeEmitter.line("adamic_generator_finish(frame); return;")
		case *flow.Throw:
			// finish releases frame->error, so the error leaves the frame first and is the pending
			// exception the step's caller tests.
			nativeEmitter.line("adamic_object *thrown = frame->error; frame->error = NULL;")
			// As at a return, nothing reads self or a cell after finish: setting the pending exception
			// from a local and returning is all that follows it.
			nativeEmitter.line("adamic_generator_finish(frame); adamic_thrown = thrown; return;")
		default:
			// Invariant: NormalizeAsync turns a generator's finally into selector branches and lowering refuses an
			// async generator, so only a yield, a return or a throw leaves; suspensionBlocks emits the rest.
			panic(fmt.Sprintf("native: unproved generator terminal %T", terminal))
		}
	})
	if nativeEmitter.debug {
		nativeEmitter.line(sourceLineReset)
	}
	out.WriteString(nativeEmitter.out.String())
	nativeEmitter.out.Reset()
	out.WriteString("}\n")
	fmt.Fprintf(
		&out,
		"static const adamic_generator_code adamic_generator_code_%s = {%s, adamic_generator_resume_%s};\n",
		identity,
		cString(name),
		identity,
	)
	fmt.Fprintf(
		&out,
		"static %s {\n %s;\n adamic_generator *frame = adamic_generator_new(%d, &adamic_generator_code_%s);\n",
		nativeEmitter.signature(index),
		stackCheck(name),
		len(cells),
		identity,
	)
	if function.Closure {
		// The frame's own reference: the caller's may be a temporary it lets go of before the first
		// step (Memory's must on #qk8rztp S3a).
		out.WriteString(" frame->self = adamic_retain(self); (void)arguments;\n")
		if nativeEmitter.program.PackedCountNeeded(index) {
			out.WriteString(" (void)argument_count;\n")
		}
	}
	for position, local := range cells {
		fmt.Fprintf(&out, " frame->cells[%d].references = %t;\n", position, counted(local))
	}
	for position, local := range function.Parameters {
		of := nativeEmitter.program.Locals[local].Type
		value := nativeEmitter.localName(local)
		if function.Closure {
			// Packed as a closure's arguments are, as an async closure's entry reads them.
			value = unslotted(of, fmt.Sprintf("arguments[%d].%s", position, member(of)))
			if nativeEmitter.program.PackedCountNeeded(index) {
				value = closureArgument(of, position)
			}
		}
		if of.IsReference() {
			// Every parameter is the frame's own, kept past the call that made it
			// (Adamic.md#concurrency.generator-frames).
			value = "adamic_retain(" + value + ")"
		}
		fmt.Fprintf(
			&out,
			" frame->cells[%d].value.%s = %s; frame->cells[%d].ready = true;\n",
			nativeEmitter.asyncSlots[local],
			member(of),
			slotted(of, value),
			nativeEmitter.asyncSlots[local],
		)
	}
	if function.Closure {
		out.WriteString(" return (adamic_value){.reference = frame};\n}\n")
	} else {
		out.WriteString(" return frame;\n}\n")
	}
	nativeEmitter.asyncSlots = nil
	nativeEmitter.asyncBorrows = nil
	nativeEmitter.function = nil
	nativeEmitter.scopes = nil
	return out.String()
}

// generatorNext emits a step: the resume runs to the next way out and its value comes back owned.
// When the body can throw, the pending exception is tested right after, before anything reads done.
func (nativeEmitter *emitter) generatorNext(next ir.GeneratorNext) string {
	generator := generatorPointer(next.Generator, nativeEmitter.value(next.Generator))
	step := fmt.Sprintf("adamic_generator_next(%s).%s", generator, member(next.Of))
	var result string
	if next.Of.IsReference() {
		result = nativeEmitter.own(next.Of, fmt.Sprintf("(%s)%s", cType(next.Of), step))
	} else {
		result = nativeEmitter.snapshot(next.Of, unslotted(next.Of, step))
	}
	if nativeEmitter.program.GeneratorNextMayThrow(next) {
		nativeEmitter.checkThrown()
	}
	return result
}

// iteratorNext emits a hand-driven next() through a view a generator feeds (ir.IteratorNext):
// runtime/generator.c's adamic_iterator_next steps a generator, or runs a collection's iterator's own
// next, and gives the result object owned, so it is the statement's temporary like any call's. A
// throw out of the body builds nothing and gives `NULL` (Memory's rule 3 on #qk8rztp S2c-2b), and the
// test right after takes the throw before anything reads the result; the ladder's release of that
// `NULL` temporary on the way out is a no-op. The yields' representation goes as its enum
// adamic_ir_type, which the helper turns into the result's slot and its byte, as collection_next's.
func (nativeEmitter *emitter) iteratorNext(next ir.IteratorNext) string {
	iterator := nativeEmitter.value(next.Iterator)
	result := nativeEmitter.own(
		ir.Object,
		fmt.Sprintf("adamic_iterator_next(%s, %s, %s)", iterator, irTypeName(next.Of), cString(next.Site)),
	)
	if nativeEmitter.program.IteratorNextMayThrow(next) {
		nativeEmitter.checkThrown()
	}
	return result
}

// irTypeName is a representation as the C name of its enum adamic_ir_type (adamic.h), which
// TestIrTypeTags holds to ir.TypeTags.
func irTypeName(of ir.Type) string {
	for name, tag := range ir.TypeTags() {
		if tag == of {
			return "adamic_ir_" + name
		}
	}
	// Invariant: TestIrTypeTags holds every representation the emitter names to a tag in ir.TypeTags.
	panic(fmt.Sprintf("native: a representation with no ir type tag (%d)", of))
}

// generatorMove is a stored generator's one read (#qk8rztp S2c-4-1): a read of a Generator local
// where a consumer takes the frame, as the value a for-of's own local is declared from or as
// IterableOf's value. Lowering reads a Generator local nowhere else but as a step's or a done test's
// operand (lower's checkGeneratorRoads), so the read's place says it is a move, with no IR of its
// own, and moveOut makes it at the read: the local is left `NULL` there, so its scope's release lets
// go of the frame only on a path that never reached the read.
func generatorMove(value ir.Expression) (ir.Read, bool) {
	read, isRead := value.(ir.Read)
	return read, isRead && read.Of == ir.Generator
}

// generatorPointer is a step's generator as the runtime takes it. An iterable view's dispatch steps
// the object it holds, which IsGenerator has just said is a generator (lower/iterable_views.go).
func generatorPointer(generator ir.Expression, value string) string {
	if generator.Type() == ir.Object {
		return "((adamic_generator *)" + value + ")"
	}
	return value
}
