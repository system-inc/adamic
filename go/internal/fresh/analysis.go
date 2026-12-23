package fresh

import (
	"fmt"
	"sort"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
)

// analysis is one function's interpretation.
type analysis struct {
	proof    *freshness
	function int
	graph    *flow.Function

	graphSites      map[int]bool
	classifiedSites map[int]bool
	sites           map[siteKey]int
	siteOrigin      []int

	// sitesOf is every site each instruction has made, so each is made recent before the instruction
	// runs, while nothing in it holds the old instance's name.
	sitesOf map[flow.InstructionId][]int

	// While an instruction is interpreted: the state, the instruction, how many allocations and
	// writes it has made so far, and whether writes are being judged (the last pass, at the fixed
	// point).
	state       *state
	instruction flow.InstructionId
	allocations int
	writeCount  int
	judging     bool

	// returnedLocal is the pseudo-local past the program's locals that holds what the function
	// returns, and iterables those after it, each the iterable of a for...of.
	returnedLocal int
	iterables     map[*ir.Statement]int

	// placeholders is set for a function in proof.direct: each parameter is a placeholder, and so is
	// what each field read from one reaches. terms names each, by its object (below zero).
	placeholders bool
	terms        []term
	termObjects  map[term]object

	// deferred is each write this function couldn't prove that its callers will judge: the write, and
	// the holder and value it may have, joined over every time it runs.
	deferred map[writeKey]*deferral

	// window is the proof's construction window, kept as the judging pass meets it. statementWrite is
	// set while a SetProperty statement stores, the one write that runs whenever its instruction does:
	// a store inside an expression (a short circuit's, a logical assignment's) may not.
	window         *windowWatch
	statementWrite bool
}

// placeholder is the object for a term, made the first time it's met.
func (analysis *analysis) placeholder(term term) object {
	if object, ok := analysis.termObjects[term]; ok {
		return object
	}
	analysis.terms = append(analysis.terms, term)
	object := object(-len(analysis.terms))
	analysis.termObjects[term] = object
	return object
}

// below is the placeholder for what a placeholder holds in a field: a parameter's field, then
// everything below that.
func (analysis *analysis) below(object object, field string) object {
	objectTerm := analysis.termOf(object)
	switch objectTerm.level {
	case 0:
		return analysis.placeholder(term{parameter: objectTerm.parameter, field: field, level: 1})
	case 1:
		return analysis.placeholder(term{parameter: objectTerm.parameter, field: objectTerm.field, level: 2})
	}
	return object
}

// termOf is a placeholder's term.
func (analysis *analysis) termOf(object object) term {
	return analysis.terms[-int(object)-1]
}

// load is what a field of the objects a value holds strongly may hold.
func (analysis *analysis) load(from value, field string) value {
	var loaded value
	for key := range from.strong {
		fields := analysis.state.heap[key]
		loaded.merge(fields[field])
		loaded.merge(fields[anyField])
		switch {
		case key < 0:
			// What the argument holds there, or anything below it.
			reached := analysis.below(key, field)
			loaded.addStrong(reached)
			loaded.addWeak(reached)
			if analysis.state.clobbered {
				loaded.merge(outsideValue())
			}
		case analysis.state.exposed(key):
			// Whoever is outside may have written anything outside there.
			loaded.merge(outsideValue())
		}
	}
	return loaded
}

// everything is what any field, element or entry of the objects a value holds strongly may hold.
func (analysis *analysis) everything(from value) value {
	var loaded value
	for key := range from.strong {
		for _, held := range analysis.state.heap[key] {
			loaded.merge(held)
		}
		switch {
		case key < 0:
			reached := analysis.below(key, anyField)
			loaded.addStrong(reached)
			loaded.addWeak(reached)
			if analysis.state.clobbered {
				loaded.merge(outsideValue())
			}
		case analysis.state.exposed(key):
			loaded.merge(outsideValue())
		}
	}
	return loaded
}

// flowOut hands a block's state to each block after it: a handler takes either the state before
// the instruction that threw or after it, since a call that throws never gives its variable a value.
func (analysis *analysis) flowOut(
	block *flow.BasicBlock,
	before *state,
	after *state,
	visit func(flow.BlockId, *state),
) {
	if throws, ok := block.Terminal.(*flow.MayThrow); ok {
		visit(throws.Next, after)
		handler := before.copy()
		handler.join(after)
		visit(throws.Handler, handler)
		return
	}
	flow.EachSuccessor(block.Terminal, func(successor flow.BlockId) { visit(successor, after) })
}

// block interprets a block from its state on entry: the state before its last instruction, and after.
func (analysis *analysis) block(block *flow.BasicBlock, entry *state) (*state, *state) {
	analysis.state = entry.copy()
	if analysis.window != nil {
		analysis.window.entered(analysis, block.Id)
	}
	before := analysis.state
	for index, id := range block.Instructions {
		if index == len(block.Instructions)-1 {
			before = analysis.state.copy()
		}
		analysis.run(id)
		if analysis.window != nil {
			analysis.window.ran(analysis, id)
		}
	}
	if flow.Suspends(block.Terminal) {
		// The environment owns these values, but confinement across queued work is unproved.
		for _, held := range analysis.state.locals {
			analysis.state.escape(held)
		}
		analysis.state.clobbered = true
	}
	if analysis.window != nil {
		analysis.window.left(analysis, block.Id)
	}
	return before, analysis.state
}

// run interprets one instruction.
func (analysis *analysis) run(id flow.InstructionId) {
	instruction := analysis.graph.Instructions[id]
	analysis.instruction, analysis.allocations, analysis.writeCount = id, 0, 0
	for _, site := range analysis.sitesOf[id] {
		analysis.state.recent(site)
	}
	switch statement := (*instruction.At).(type) {
	case ir.SetProperty:
		holder := analysis.value(statement.Object)
		held := analysis.value(statement.Value)
		analysis.statementWrite = true
		analysis.write(WriteField, statement.Site, statement.Name, holder, held, statement.Name)
		analysis.statementWrite = false
	case ir.SetIndex:
		holder := analysis.value(statement.Array)
		analysis.value(statement.Index)
		held := analysis.value(statement.Value)
		analysis.write(WriteElement, statement.Site, "", holder, held, elementKey)
	case ir.AllocateEnvironment:
		// Empty captured storage allocates no user value and changes no existing slot.
	case ir.Declare:
		analysis.define(statement.Local, analysis.value(statement.Value))
	case ir.Assign:
		analysis.define(statement.Local, analysis.value(statement.Value))
	case ir.Return:
		returned := analysis.value(statement.Value)
		held := analysis.state.locals[analysis.returnedLocal]
		held.merge(returned)
		analysis.state.locals[analysis.returnedLocal] = held
	case ir.Throw:
		analysis.state.escape(analysis.value(statement.Value))
	case ir.ForOf:
		iterable := analysis.iterable(instruction.At)
		if instruction.Part == 0 {
			analysis.state.locals[iterable] = analysis.value(statement.Iterable)
			break
		}
		elements := analysis.load(analysis.state.locals[iterable], elementKey)
		if statement.Pattern == nil {
			analysis.define(statement.Local, elements)
			break
		}
		for _, binding := range statement.Pattern {
			// A pair a map gives, or a tuple of the array's: what the element holds there.
			bound := elements.copy()
			bound.merge(analysis.load(elements, binding.Field))
			analysis.define(binding.Local, bound)
		}
	case ir.Try:
		// The catch begins by taking the error, which came from wherever it was thrown.
		if statement.CatchLocal >= 0 {
			analysis.define(statement.CatchLocal, outsideValue())
		}
	case ir.WriteLine, ir.Evaluate, ir.Panic, ir.If, ir.Loop, ir.Switch:
		// What they evaluate: a value written or discarded, a panic's message, a condition, a switch's
		// value or a case's test.
		analysis.value(instruction.Expression)
	default:
		// A statement added to the IR after this was written: it may write anything anywhere.
		analysis.unknown(fmt.Sprintf("%T", statement))
		analysis.value(instruction.Expression)
	}
}

// iterable is the pseudo-local holding what a for...of iterates, from its first part to its second.
func (analysis *analysis) iterable(at *ir.Statement) int {
	local, ok := analysis.iterables[at]
	if !ok {
		local = analysis.returnedLocal + 1 + len(analysis.iterables)
		analysis.iterables[at] = local
	}
	return local
}

// define gives a variable a value: a tracked one holds it from here on, and one a call can reach (a
// global, a captured variable) lets it escape.
func (analysis *analysis) define(local int, held value) {
	declared := analysis.proof.program.Locals[local]
	if !mutable(declared.Type) {
		return
	}
	if declared.Global || declared.Captured {
		analysis.state.escape(held)
		return
	}
	analysis.state.locals[local] = held
}

// write judges a write of held into the field (or elements) of holder, and makes it.
func (analysis *analysis) write(kind WriteKind, site int, name string, holder value, held value, field string) {
	key := writeKey{function: analysis.function, instruction: analysis.instruction, ordinal: analysis.writeCount}
	analysis.writeCount++
	if analysis.judging {
		write := Write{Kind: kind, Site: site, Name: name, Function: analysis.function, Proven: true}
		analysis.proof.record(key, write)
		analysis.judge(key, write, holder, held, "", analysis.state.exposed)
		if analysis.window != nil && kind == WriteField {
			analysis.window.stored(analysis, name, holder)
		}
	}
	for key := range holder.strong {
		analysis.state.storeInto(key, field, held)
	}
}

// judge decides a write here, or defers it to this function's callers: one this function can't
// prove alone may be proven where it's called, with what the caller knows of its arguments.
func (analysis *analysis) judge(
	key writeKey,
	write Write,
	holder value,
	held value,
	where string,
	exposed func(object) bool,
) {
	closes, why := analysis.state.closesWith(holder, held, exposed)
	if !closes {
		return
	}
	if analysis.placeholders {
		deferred := analysis.deferred[key]
		if deferred == nil {
			write.Why = why + where
			deferred = &deferral{write: write}
			analysis.deferred[key] = deferred
		}
		deferred.holder.merge(holder)
		deferred.stored.merge(held)
		return
	}
	analysis.proof.unproven(key, write, why+where)
}

// unknown records a write this pass can't judge: an IR node it doesn't know, nodeType its Go type as %T
// prints it.
func (analysis *analysis) unknown(nodeType string) {
	key := writeKey{function: analysis.function, instruction: analysis.instruction, ordinal: analysis.writeCount}
	analysis.writeCount++
	if analysis.judging {
		analysis.proof.writes[key] = &Write{
			Kind:     WriteUnknown,
			Function: analysis.function,
			Why:      nodeType + " is a node the cycle finder doesn't know",
		}
	}
}

// allocate is a new object made by this instruction: its next allocation's site, newest instance.
func (analysis *analysis) allocate() object {
	origin := analysis.proof.origin(
		originKey{function: analysis.function, instruction: analysis.instruction, ordinal: analysis.allocations},
	)
	analysis.allocations++
	return newest(analysis.site(origin))
}

// site is this instruction's site for an origin, made the first time it's met.
func (analysis *analysis) site(origin int) int {
	key := siteKey{instruction: analysis.instruction, origin: origin}
	site, ok := analysis.sites[key]
	if !ok {
		site = len(analysis.siteOrigin)
		analysis.sites[key] = site
		analysis.siteOrigin = append(analysis.siteOrigin, origin)
		analysis.sitesOf[analysis.instruction] = append(analysis.sitesOf[analysis.instruction], site)
	}
	return site
}

// fresh is a new object holding contents under field.
func (analysis *analysis) fresh(field string, contents value) value {
	made := analysis.allocate()
	if !contents.empty() {
		analysis.state.store(made, field, contents)
	}
	return value{strong: objects{made: true}}
}

// call is what a call does to what it's handed: everything escapes, and its result is outside.
func (analysis *analysis) call(operands []value, returns ir.Type) value {
	for _, operand := range operands {
		analysis.state.escape(operand)
	}
	// It may write anything it can reach into the parameters.
	analysis.state.clobbered = true
	if !mutable(returns) {
		return value{}
	}
	return outsideValue()
}

// value interprets an expression: its effects, and what its value may hold.
func (analysis *analysis) value(expression ir.Expression) value {
	if expression == nil {
		return value{}
	}
	if held, known := analysis.libraryLanguage(expression); known {
		return held
	}
	switch expression := expression.(type) {
	case ir.Await:
		return analysis.call([]value{analysis.value(expression.Value)}, expression.Of)
	case ir.Yield:
		// The consumer runs before the body goes on, and may do anything with what was handed over.
		return analysis.call([]value{analysis.value(expression.Value)}, 0)
	case ir.GeneratorNext:
		// The body runs, holding whatever the frame holds, and may hand back any of it.
		return analysis.call([]value{analysis.value(expression.Generator)}, expression.Of)
	case ir.IteratorNext:
		// As a step: the result the runtime builds holds what the frame yields.
		return analysis.call([]value{analysis.value(expression.Iterator)}, ir.Object)
	case ir.GeneratorDone:
		analysis.value(expression.Generator)
		return value{}
	case ir.IterableOf:
		// The generator itself, never a fresh object: no reuse or region plan may take its storage
		// as an object's (Memory, on #qk8rztp S2c-1).
		return analysis.value(expression.Value)
	case ir.IsGenerator:
		analysis.value(expression.Value)
		return value{}
	case ir.IsCollectionIterator:
		analysis.value(expression.Value)
		return value{}
	case ir.IsMapOrSet:
		analysis.value(expression.Value)
		return value{}
	case ir.IsRegExpGroups:
		analysis.value(expression.Value)
		return value{}
	case ir.ObjectTag:
		analysis.value(expression.Value)
		return value{}
	case ir.PromiseValue:
		return analysis.call([]value{analysis.value(expression.Value)}, ir.Promise)
	case ir.NumberConstant, ir.BooleanConstant, ir.StringConstant, ir.Undefined, ir.JsonNull, ir.Null:
		return value{}
	case ir.Read:
		declared := analysis.proof.program.Locals[expression.Local]
		if !mutable(declared.Type) {
			return value{}
		}
		if declared.Global || declared.Captured {
			return outsideValue()
		}
		held, ok := analysis.state.locals[expression.Local]
		if !ok {
			// Never given a value on any path here: a read the checker let through that this pass can't
			// place, so it's taken as the most it could be.
			return outsideValue()
		}
		if analysis.window != nil && analysis.window.viewed[expression.Local] {
			// A view made over what the local holds hands it out (Confined).
			analysis.state.escape(held)
		}
		return held.copy()
	case ir.Void:
		analysis.value(expression.Value)
		return value{}
	case ir.Comma:
		analysis.value(expression.Left)
		return analysis.value(expression.Right)
	case ir.Effects:
		for _, statement := range expression.Body {
			analysis.expressionEffect(statement)
		}
		return analysis.value(expression.Result)
	case ir.LogicalAssignment:
		result := analysis.value(expression.Read)
		analysis.value(expression.Key)
		before := analysis.state.copy()
		switch write := expression.Write.(type) {
		case ir.Assign:
			held := analysis.value(write.Value)
			result.merge(held)
			analysis.define(write.Local, held)
		case ir.SetProperty:
			holder := analysis.value(write.Object)
			held := analysis.value(write.Value)
			result.merge(held)
			if expression.Key != nil {
				for _, name := range expression.KeyNames {
					analysis.write(WriteField, write.Site, name, holder, held, name)
				}
			} else {
				analysis.write(WriteField, write.Site, write.Name, holder, held, write.Name)
			}
		case ir.SetIndex:
			holder := analysis.value(write.Array)
			analysis.value(write.Index)
			held := analysis.value(write.Value)
			result.merge(held)
			analysis.write(WriteElement, write.Site, "", holder, held, elementKey)
		case ir.AllocateEnvironment, ir.Block, ir.Break, ir.Continue, ir.Debugger, ir.Declare, ir.Evaluate, ir.ForOf,
			ir.If, ir.Labeled, ir.Loop, ir.Panic, ir.Return, ir.SourceLine, ir.Switch, ir.Throw, ir.Try, ir.WriteLine:
			// Lowering writes a logical assignment's target as a local, a property or an element, the three
			// cases above, so no other statement is ever its write.
		}
		analysis.state.join(before)
		return result
	case ir.Truthy:
		analysis.value(expression.Value)
		return value{}
	case ir.Logical:
		result := analysis.value(expression.Left)
		result.merge(analysis.value(expression.Right))
		return result
	case ir.Unary:
		analysis.value(expression.Operand)
		return value{}
	case ir.Binary:
		analysis.value(expression.Left)
		analysis.value(expression.Right)
		return value{}
	case ir.IsNull:
		analysis.value(expression.Value)
		return value{}
	case ir.RegExpNew:
		for _, argument := range expression.Arguments {
			analysis.value(argument)
		}
		// A literal's pattern is a compiled constant and a wildcard's is a string compiled at run time
		// (#1vng84t); either way the runtime object holds only immutable strings.
		return analysis.fresh(anyField, value{})
	case ir.RegExpCall:
		return analysis.regexCall(expression)
	case ir.RegExpProperty:
		analysis.value(expression.Array)
		if mutable(expression.Type()) {
			return outsideValue()
		}
		return value{}
	case ir.RegExpGroup:
		analysis.value(expression.Object)
		if mutable(expression.Type()) {
			return outsideValue()
		}
		return value{}
	case ir.JsonEncode:
		analysis.value(expression.Value)
		return value{}
	case ir.JsonStringify:
		// Lowering excludes toJSON and replacer callbacks; serialization only reads values.
		analysis.value(expression.Value)
		analysis.value(expression.Replacer)
		analysis.value(expression.Space)
		return value{}
	case ir.NumberToString:
		analysis.value(expression.Value)
		return value{}
	case ir.BooleanToString:
		analysis.value(expression.Value)
		return value{}
	case ir.Concat:
		for _, part := range expression.Parts {
			analysis.value(part)
		}
		return value{}
	case ir.Conditional:
		analysis.value(expression.Condition)
		result := analysis.value(expression.WhenTrue)
		result.merge(analysis.value(expression.WhenNot))
		return result
	case ir.Coalesce:
		result := analysis.value(expression.Value)
		result.merge(analysis.value(expression.Fallback))
		analysis.value(expression.Panic)
		return result
	case ir.Box:
		return analysis.value(expression.Value)
	case ir.Narrow:
		return analysis.value(expression.Value)
	case ir.ViewElement:
		array := analysis.value(expression.Array)
		analysis.value(expression.Index)
		return analysis.load(array, elementKey)
	case ir.PlaceholderUse:
		// A checked use forwards the value; it cannot create a reference or a write.
		return analysis.value(expression.Value)
	case ir.Unwrap:
		return analysis.value(expression.Value)
	case ir.Defined:
		return analysis.value(expression.Value)
	case ir.MaybeOf:
		return analysis.value(expression.Value)
	case ir.CheckedCast:
		result := analysis.value(expression.Value)
		for _, allowed := range expression.Allowed {
			analysis.value(allowed)
		}
		return result
	case ir.WeakOf:
		// A Weak keeps nothing: what it points at is held weakly.
		held := analysis.value(expression.Value)
		var weak value
		for key := range held.strong {
			weak.addWeak(key)
		}
		for key := range held.weak {
			weak.addWeak(key)
		}
		return weak
	case ir.WeakTarget:
		held := analysis.value(expression.Value)
		var target value
		for key := range held.weak {
			target.addStrong(key)
		}
		for key := range held.strong {
			target.addStrong(key)
		}
		return target
	case ir.FunctionLength:
		analysis.value(expression.Function)
		return value{}
	case ir.Length:
		analysis.value(expression.Array)
		return value{}
	case ir.MathCall:
		for _, argument := range expression.Arguments {
			analysis.value(argument)
		}
		return value{}
	case ir.RecordCoalesce:
		holder := analysis.value(expression.Record)
		analysis.value(expression.Key)
		result := analysis.value(expression.Value)
		analysis.write(WriteMapEntry, expression.Site, "", holder, result, elementKey)
		result.merge(analysis.load(holder, elementKey))
		return result
	case ir.RecordCall:
		return analysis.recordCall(expression)
	case ir.RecordLiteral:
		var entries value
		if expression.Spread != nil {
			entries.merge(analysis.load(analysis.value(expression.Spread), elementKey))
		}
		for _, entry := range expression.Entries {
			analysis.value(entry.Key)
			entries.merge(analysis.value(entry.Value))
		}
		return analysis.fresh(elementKey, entries)
	case ir.ObjectCall:
		return analysis.objectCall(expression)
	case ir.NumberCall:
		for _, argument := range expression.Arguments {
			analysis.value(argument)
		}
		return value{}
	case ir.ToFixed:
		analysis.value(expression.Value)
		analysis.value(expression.Digits)
		return value{}
	case ir.NumberFormat:
		analysis.value(expression.Value)
		analysis.value(expression.Argument)
		return value{}
	case ir.IsUndefined:
		analysis.value(expression.Value)
		return value{}
	case ir.MaybeToString:
		analysis.value(expression.Value)
		return value{}
	case ir.ArrayIsArray:
		analysis.value(expression.Value)
		return value{}
	case ir.RecordStorage:
		analysis.value(expression.Value)
		return value{}
	case ir.TypeOf:
		analysis.value(expression.Value)
		return value{}
	case ir.UnionToString:
		analysis.value(expression.Value)
		return value{}
	case ir.UnknownKind:
		analysis.value(expression.Value)
		return value{}
	case ir.OwnFunction:
		analysis.value(expression.Object)
		return value{}
	case ir.ErrorToString:
		analysis.value(expression.Value)
		return value{}
	case ir.ArrayOfScalars:
		analysis.value(expression.Array)
		return value{}
	case ir.JoinEnter:
		analysis.value(expression.Array)
		return value{}
	case ir.JoinLeave:
		return value{}
	case ir.StringLength:
		analysis.value(expression.Value)
		return value{}
	case ir.CharacterCodeAt:
		analysis.value(expression.Value)
		analysis.value(expression.Index)
		return value{}
	case ir.Utf8Length:
		analysis.value(expression.Text)
		return value{}
	case ir.Utf8At:
		analysis.value(expression.Text)
		analysis.value(expression.Index)
		return value{}
	case ir.StringFromCodes:
		// A new string, from numbers: nothing it reaches can hold a holder.
		for _, code := range expression.Codes {
			analysis.value(code)
		}
		if expression.Spread != nil {
			analysis.value(expression.Spread)
		}
		return value{}
	case ir.Trim:
		analysis.value(expression.Value)
		return value{}
	case ir.StringIndex:
		analysis.value(expression.Value)
		analysis.value(expression.Index)
		return value{}
	case ir.StringCall:
		analysis.value(expression.Value)
		for _, argument := range expression.Arguments {
			analysis.value(argument)
		}
		if expression.Type() == ir.Array {
			// split: a new array of strings.
			return analysis.fresh(elementKey, value{})
		}
		return value{}
	case ir.CodePoints:
		analysis.value(expression.Value)
		return analysis.fresh(elementKey, value{})
	case ir.ProgramArguments:
		return analysis.fresh(elementKey, value{})
	case ir.JsonDecode:
		analysis.value(expression.Text)
		// The decoded graph is fresh, but nesting is conservatively treated as outside.
		return outsideValue()
	case ir.ReadTextFile:
		analysis.value(expression.Path)
		return analysis.fresh(anyField, value{})
	case ir.ReadBinaryFile:
		analysis.value(expression.Path)
		return analysis.fresh(anyField, value{})
	case ir.WriteTextFile:
		analysis.value(expression.Path)
		analysis.value(expression.Text)
		return analysis.fresh(anyField, value{})
	case ir.MakeError:
		analysis.value(expression.Message)
		if expression.Name != nil {
			analysis.value(expression.Name)
		}
		return analysis.fresh(anyField, value{})
	case ir.ObjectLiteral:
		var copied value
		if expression.Spread != nil {
			source := analysis.value(expression.Spread)
			if expression.NoReuse {
				analysis.state.escape(source)
			}
			copied = analysis.everything(source)
		}
		all := append(append([]ir.Field{}, expression.Fields...), expression.Empty...)
		fields := make([]value, len(all))
		for index, field := range all {
			fields[index] = analysis.value(field.Value)
		}
		made := analysis.fresh(anyField, copied)
		analysis.tagOwnershipGraph(made, expression.GraphTypes, expression.ProgramRegion)
		for index, field := range all {
			if !fields[index].empty() {
				analysis.state.store(newestOf(made), field.Name, fields[index])
			}
		}
		return made
	case ir.ArrayLiteral:
		var elements value
		for index, element := range expression.Elements {
			held := analysis.value(element)
			if index < len(expression.Spread) && expression.Spread[index] {
				held = analysis.load(held, elementKey)
			}
			elements.merge(held)
		}
		made := analysis.fresh(elementKey, elements)
		analysis.tagOwnershipGraph(made, expression.GraphTypes, expression.ProgramRegion)
		return made
	case ir.StringIterator:
		return analysis.fresh(anyField, analysis.value(expression.Value))
	case ir.CollectionIterator:
		return analysis.fresh(anyField, analysis.value(expression.Collection))
	case ir.MapNew:
		var entries value
		for _, entry := range expression.Entries {
			entries.merge(analysis.value(entry[0]))
			entries.merge(analysis.value(entry[1]))
		}
		if expression.Pairs != nil {
			// Each pair's key and value: a tuple's fields, or another map's entries.
			pairs := analysis.load(analysis.value(expression.Pairs), elementKey)
			entries.merge(pairs)
			entries.merge(analysis.everything(pairs))
		}
		return analysis.fresh(elementKey, entries)
	case ir.MapKeys:
		return analysis.fresh(elementKey, analysis.load(analysis.value(expression.Map), elementKey))
	case ir.MapValues:
		return analysis.fresh(elementKey, analysis.load(analysis.value(expression.Map), elementKey))
	case ir.MapClear:
		analysis.value(expression.Map)
		return value{}
	case ir.MapForEach:
		return analysis.call([]value{analysis.value(expression.Map), analysis.value(expression.Callback)}, 0)
	case ir.ReadDirectory:
		analysis.value(expression.Path)
		return analysis.fresh(anyField, analysis.fresh(elementKey, value{}))
	case ir.ProcessCall:
		return analysis.call(analysis.operands(expression), expression.Type())
	case ir.NodeHostCall:
		return analysis.call(analysis.operands(expression), expression.Type())
	case ir.NodeFsFile:
		return analysis.nodeFileSystemFile(expression)
	case ir.FileStatus:
		analysis.value(expression.Path)
		return analysis.fresh(anyField, value{})
	case ir.IntlCollatorCompareValue:
		// A new collator's compare closure, which holds its locale's cell and nothing of the program's.
		analysis.value(expression.Collator)
		return analysis.fresh(anyField, value{})
	case ir.IntlCollatorNew:
		// A new collator, holding its locale, a string, and its compare, a closure the runtime made that
		// holds nothing of the program's.
		analysis.value(expression.Locale)
		return analysis.fresh(anyField, value{})
	case ir.SetNew:
		return analysis.fresh(elementKey, analysis.load(analysis.value(expression.Values), elementKey))
	case ir.SetValues:
		return analysis.fresh(elementKey, analysis.load(analysis.value(expression.Set), elementKey))
	case ir.MapEntries:
		contents := analysis.load(analysis.value(expression.Map), elementKey)
		pairs := analysis.fresh(anyField, contents)
		return analysis.fresh(elementKey, pairs)
	case ir.ArraySlice:
		elements := analysis.load(analysis.value(expression.Array), elementKey)
		for _, argument := range expression.Arguments {
			analysis.value(argument)
		}
		return analysis.fresh(elementKey, elements)
	case ir.ArrayConcat:
		elements := analysis.load(analysis.value(expression.Array), elementKey)
		for _, other := range expression.Others {
			elements.merge(analysis.load(analysis.value(other), elementKey))
		}
		return analysis.fresh(elementKey, elements)
	case ir.HasProperty:
		analysis.value(expression.Object)
		return value{}
	case ir.DynamicProperty:
		return analysis.load(analysis.value(expression.Object), expression.Name)
	case ir.DynamicKeyedProperty:
		if len(analysis.proof.program.DynamicKeyedGetterTargets(expression)) == 0 {
			// Preserve the existing opaque read summary outside getter dispatch.
			return analysis.call(analysis.operands(expression), expression.Type())
		}
		receiver := analysis.value(expression.Object)
		analysis.value(expression.Key)
		// A data result may alias any slot of the receiver. The getter's descriptor
		// call may retain the receiver and return an independently owned value.
		result := analysis.everything(receiver)
		result.merge(analysis.call([]value{receiver}, expression.Type()))
		return result
	case ir.HasAccessor:
		analysis.value(expression.Object)
		return value{}
	case ir.Property:
		return analysis.load(analysis.value(expression.Object), expression.Name)
	case ir.ArrayIndex:
		array := analysis.value(expression.Array)
		analysis.value(expression.Index)
		return analysis.load(array, elementKey)
	case ir.ArrayPop:
		return analysis.load(analysis.value(expression.Array), elementKey)
	case ir.ArraySearch:
		analysis.value(expression.Array)
		analysis.value(expression.Value)
		if expression.From != nil {
			analysis.value(expression.From)
		}
		return value{}
	case ir.ArrayJoin:
		analysis.value(expression.Array)
		analysis.value(expression.Separator)
		return value{}
	case ir.ArrayReverse:
		return analysis.value(expression.Array)
	case ir.ArrayPush:
		holder := analysis.value(expression.Array)
		held := analysis.value(expression.Value)
		analysis.write(WriteElement, expression.Site, "", holder, held, elementKey)
		return value{}
	case ir.ArrayFill:
		if expression.Array == nil {
			analysis.value(expression.Length)
			held := analysis.value(expression.Value)
			analysis.value(expression.Start)
			analysis.value(expression.End)
			return analysis.fresh(elementKey, held)
		}
		holder := analysis.value(expression.Array)
		held := analysis.value(expression.Value)
		analysis.value(expression.Start)
		analysis.value(expression.End)
		analysis.write(WriteElement, expression.Site, "", holder, held, elementKey)
		return holder
	case ir.ArraySplice:
		holder := analysis.value(expression.Array)
		analysis.value(expression.Start)
		analysis.value(expression.Count)
		var items value
		for _, item := range expression.Items {
			items.merge(analysis.value(item))
		}
		removed := analysis.load(holder, elementKey)
		if len(expression.Items) > 0 {
			analysis.write(WriteElement, expression.Site, "", holder, items, elementKey)
		}
		return analysis.fresh(elementKey, removed)
	case ir.MapGet:
		object := analysis.value(expression.Map)
		analysis.value(expression.Key)
		return analysis.load(object, elementKey)
	case ir.MapSet:
		holder := analysis.value(expression.Map)
		held := analysis.value(expression.Key)
		held.merge(analysis.value(expression.Value))
		analysis.write(WriteMapEntry, expression.Site, "", holder, held, elementKey)
		return holder
	case ir.MapHas:
		analysis.value(expression.Map)
		analysis.value(expression.Key)
		return value{}
	case ir.MapDelete:
		analysis.value(expression.Map)
		analysis.value(expression.Key)
		return value{}
	case ir.MapSize:
		analysis.value(expression.Map)
		return value{}
	case ir.HasOwn:
		analysis.value(expression.Object)
		analysis.value(expression.Key)
		return value{}
	case ir.SetAdd:
		holder := analysis.value(expression.Set)
		held := analysis.value(expression.Value)
		analysis.write(WriteSetElement, expression.Site, "", holder, held, elementKey)
		return holder
	case ir.WeakCollectionNew:
		// A new WeakMap or WeakSet, holding nothing yet.
		return analysis.fresh(elementKey, value{})
	case ir.WeakSetAdd:
		// The set keeps the key's weak handle, never the key: no strong write, so nothing a cycle could
		// run through, and no write site.
		holder := analysis.value(expression.Set)
		analysis.value(expression.Key)
		return holder
	case ir.WeakMapSet:
		// The entry holds the key's weak handle, never the key, so the key is no strong write: only the value
		// is written, an entry as a Map's set writes one (Lower's ask on #hcgy751). The values are numbers,
		// booleans and strings so far, which hold nothing a cycle could run through.
		holder := analysis.value(expression.Map)
		analysis.value(expression.Key)
		held := analysis.value(expression.Value)
		analysis.write(WriteMapEntry, expression.Site, "", holder, held, elementKey)
		return holder
	case ir.WeakMapGet:
		// A value the map holds, read as a Map's get reads one.
		object := analysis.value(expression.Map)
		analysis.value(expression.Key)
		return analysis.load(object, elementKey)
	case ir.WeakCollectionHas:
		analysis.value(expression.Collection)
		analysis.value(expression.Key)
		return value{}
	case ir.WeakCollectionDelete:
		analysis.value(expression.Collection)
		analysis.value(expression.Key)
		return value{}
	case ir.BoundMethod:
		operands := []value{analysis.value(expression.Object)}
		for _, fixed := range expression.Fixed {
			operands = append(operands, analysis.value(fixed))
		}
		return analysis.call(operands, ir.Closure)
	case ir.BoundClosure, ir.MakeClosure:
		// What a function value holds is its cells, and what's in a cell has escaped.
		return outsideValue()
	case ir.InstanceOf:
		analysis.value(expression.Value)
		return value{}
	case ir.Call:
		operands := []value{}
		for _, argument := range expression.Arguments {
			operands = append(operands, analysis.value(argument))
		}
		if analysis.proof.top ||
			analysis.proof.program.CallExpandsArguments(expression) ||
			expression.Returns == ir.Generator {
			// A generator's call keeps every argument in its frame for steps to come, which its
			// summary, made for a call that returns, can't say.
			return analysis.call(operands, expression.Returns)
		}
		before := analysis.state.copy()
		joined := before.copy()
		var result value
		for _, target := range analysis.proof.program.CallTargets(expression) {
			analysis.state = before.copy()
			if !analysis.proof.direct[target] {
				// Its parameters are outside to it, so it may keep them anywhere.
				analysis.call(operands, 0)
			}
			result.merge(analysis.made(target, analysis.proof.summaries[target], operands))
			joined.join(analysis.state)
		}
		analysis.state = joined
		if !mutable(expression.Returns) {
			return value{}
		}
		return result
	case ir.CallClosure:
		// Cells and structural receivers are outside this summary's model. The
		// union for any bounded target set, and for Unknown, is an arbitrary call.
		return analysis.call(analysis.operands(expression), expression.Returns)
	case ir.ParallelMap:
		items := analysis.value(expression.Items)
		work := analysis.value(expression.Work)
		if analysis.judging && analysis.proof.ownership && expression.Moved {
			analysis.proof.queries = append(analysis.proof.queries, analysis.transferAnswer(expression, items))
		}
		// Tasks have a separate effect proof; results may alias shared inputs.
		return analysis.call([]value{items, work}, ir.Array)
	case ir.ArrayMap:
		return analysis.call([]value{analysis.value(expression.Array), analysis.value(expression.Callback)}, ir.Array)
	case ir.ArrayVisit:
		return analysis.call(
			[]value{analysis.value(expression.Array), analysis.value(expression.Callback)},
			expression.Type(),
		)
	case ir.ArrayReduce:
		return analysis.call([]value{
			analysis.value(expression.Array),
			analysis.value(expression.Callback),
			analysis.value(expression.Initial),
		}, expression.Result)
	case ir.ArrayFrom:
		return analysis.call([]value{analysis.value(expression.Length), analysis.value(expression.Callback)}, ir.Array)
	case ir.ArraySort:
		// The comparator, a function or a function value, is handed the elements.
		array := analysis.value(expression.Array)
		analysis.call([]value{array, analysis.value(expression.Callback)}, 0)
		return array
	default:
		// Every other expression has no model here, and below it's taken as a call that may write anything.
	}
	// A node added to the IR after this was written: it may write anything anywhere, so it keeps every
	// slot refused, and it's taken as a call.
	analysis.unknown(fmt.Sprintf("%T", expression))
	return analysis.call(analysis.operands(expression), expression.Type())
}

// operands interprets every expression an IR node holds.
func (analysis *analysis) operands(expression ir.Expression) []value {
	var operands []value
	for _, operand := range expressionsIn(expression) {
		operands = append(operands, analysis.value(operand))
	}
	return operands
}

// made is a summarized call, replayed here: its fresh objects made anew, each the newest instance of
// this instruction's site for where it was first made; what it stored into its parameters stored
// into the arguments; what it let escape of them let escape; and the writes it left to its callers
// judged with what's known here. Its result is what it returns.
func (analysis *analysis) made(function int, callee *summary, arguments []value) value {
	if callee == nil {
		// Returns nothing yet, on the way to the fixed point.
		return value{}
	}
	instances := map[int]object{}
	for _, origin := range callee.origins() {
		instances[origin] = newest(analysis.site(origin))
	}
	// What had escaped before the call: while the callee runs, only code it can't see into could
	// tie what it was given to what had, and then anything escaped counts.
	before := objects{}
	for key := range analysis.state.escaped {
		before.add(key)
	}
	translate := func(held summaryValue) value {
		var made value
		for _, origin := range held.strong {
			if origin < 0 {
				made.addStrong(outside)
			} else {
				made.addStrong(instances[origin])
			}
		}
		for _, origin := range held.weak {
			if origin < 0 {
				made.addWeak(outside)
			} else {
				made.addWeak(instances[origin])
			}
		}
		for _, strongTerm := range held.strongTerms {
			argument := analysis.argument(strongTerm, arguments)
			made.merge(argument)
		}
		for _, weakTerm := range held.weakTerms {
			argument := analysis.argument(weakTerm, arguments)
			for key := range argument.strong {
				made.addWeak(key)
			}
			for key := range argument.weak {
				made.addWeak(key)
			}
		}
		return made
	}
	// Until nothing more is added: a store through one argument can change what another reaches,
	// when the caller passed the same object for both.
	for {
		escaped, leaked := len(analysis.state.escaped), len(analysis.state.leaked)
		changed := false
		for _, origin := range callee.origins() {
			for field, held := range callee.fields[origin] {
				changed = analysis.state.storeInto(instances[origin], field, translate(held)) || changed
			}
		}
		for _, edgeTerm := range callee.edgeTerms() {
			holders := translate(summaryValue{strongTerms: []term{edgeTerm}})
			for field, held := range callee.edges[edgeTerm] {
				stored := translate(held)
				for _, object := range holders.strong.sorted() {
					changed = analysis.state.storeInto(object, field, stored) || changed
				}
			}
		}
		for _, leak := range callee.leaks {
			analysis.state.escape(translate(summaryValue{strongTerms: []term{leak}}))
		}
		if !changed && escaped == len(analysis.state.escaped) && leaked == len(analysis.state.leaked) {
			break
		}
	}
	if callee.clobbers {
		analysis.state.clobbered = true
	}
	if analysis.judging {
		where := ", where " +
			analysis.proof.functionName(function) +
			" is called from " +
			analysis.proof.functionName(analysis.function)
		for _, key := range callee.deferredKeys() {
			deferred := callee.deferred[key]
			exposed := func(object object) bool {
				return object == outside ||
					object < 0 ||
					before[object] ||
					(callee.clobbers && analysis.state.exposed(object))
			}
			analysis.judge(key, deferred.write, translate(deferred.holder), translate(deferred.stored), where, exposed)
		}
	}
	return translate(callee.result)
}

// argument is what a placeholder of a callee's stands for here: the argument, or everything the
// argument reaches through the field, strongly or weakly.
func (analysis *analysis) argument(term term, arguments []value) value {
	if term.parameter >= len(arguments) {
		return outsideValue()
	}
	if term.level == 0 {
		return arguments[term.parameter].copy()
	}
	var start value
	if term.field == anyField {
		start = analysis.everything(arguments[term.parameter])
	} else {
		start = analysis.load(arguments[term.parameter], term.field)
	}
	if term.level == 1 {
		return start
	}
	start = analysis.everything(start)
	var reached value
	queue := append(start.strong.sorted(), start.weak.sorted()...)
	visited := objects{}
	for len(queue) > 0 {
		object := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if !visited.add(object) {
			continue
		}
		reached.addStrong(object)
		reached.addWeak(object)
		switch {
		case object < 0:
			// One of this function's own placeholders: everything below it too.
			queue = append(queue, analysis.below(analysis.below(object, anyField), anyField))
		case analysis.state.exposed(object):
			queue = append(queue, outside)
		}
		for _, held := range analysis.state.heap[object] {
			queue = append(queue, held.strong.sorted()...)
			queue = append(queue, held.weak.sorted()...)
		}
	}
	return reached
}

// summarize is the function's summary from the state it leaves in: each site's instances taken
// together by where they were first made, leaked if either has, and each placeholder as its term.
func (analysis *analysis) summarize(exit *state) *summary {
	leaked := func(object object) bool {
		if object == outside {
			return true
		}
		if object < 0 {
			return false
		}
		site := siteOf(object)
		return exit.leaked[newest(site)] || exit.leaked[older(site)]
	}
	collapse := func(held value) summaryValue {
		strong, weak := map[int]bool{}, map[int]bool{}
		made := summaryValue{}
		for key := range held.strong {
			switch {
			case key < 0:
				made.strongTerms = append(made.strongTerms, analysis.termOf(key))
			case leaked(key):
				strong[-1] = true
			default:
				strong[analysis.siteOrigin[siteOf(key)]] = true
			}
		}
		for key := range held.weak {
			switch {
			case key < 0:
				made.weakTerms = append(made.weakTerms, analysis.termOf(key))
			case leaked(key):
				weak[-1] = true
			default:
				weak[analysis.siteOrigin[siteOf(key)]] = true
			}
		}
		made.strong, made.weak = sortedKeys(strong), sortedKeys(weak)
		sortTerms(made.strongTerms)
		sortTerms(made.weakTerms)
		return made
	}
	made := &summary{
		fields:   map[int]map[string]summaryValue{},
		edges:    map[term]map[string]summaryValue{},
		deferred: map[writeKey]summaryDeferral{},
		clobbers: exit.clobbered,
	}
	returned := exit.locals[analysis.returnedLocal]
	made.result = collapse(returned)
	roots := []value{returned}
	for key, fields := range exit.heap {
		if key >= 0 {
			continue
		}
		term := analysis.termOf(key)
		made.edges[term] = map[string]summaryValue{}
		for field, held := range fields {
			made.edges[term][field] = collapse(held)
			roots = append(roots, held)
		}
	}
	for key := range exit.leaked {
		if key < 0 {
			made.leaks = append(made.leaks, analysis.termOf(key))
		}
	}
	sortTerms(made.leaks)
	for key, deferred := range analysis.deferred {
		made.deferred[key] = summaryDeferral{
			write:  deferred.write,
			holder: collapse(deferred.holder),
			stored: collapse(deferred.stored),
		}
		roots = append(roots, deferred.holder, deferred.stored)
	}
	// The fresh objects any of that reaches, and what each holds.
	gathered := map[int]map[string]value{}
	var queue []object
	for _, root := range roots {
		queue = append(queue, root.strong.sorted()...)
		queue = append(queue, root.weak.sorted()...)
	}
	visited := objects{}
	for len(queue) > 0 {
		object := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if object < 0 || leaked(object) || !visited.add(object) {
			continue
		}
		origin := analysis.siteOrigin[siteOf(object)]
		if gathered[origin] == nil {
			gathered[origin] = map[string]value{}
		}
		for field, held := range exit.heap[object] {
			mine := gathered[origin][field]
			mine.merge(held)
			gathered[origin][field] = mine
			queue = append(queue, held.strong.sorted()...)
			queue = append(queue, held.weak.sorted()...)
		}
	}
	for origin, fields := range gathered {
		made.fields[origin] = map[string]summaryValue{}
		for field, held := range fields {
			made.fields[origin][field] = collapse(held)
		}
	}
	return made
}

// expressionEffect interprets only effects that lowering admits inside expressions.
func (analysis *analysis) expressionEffect(statement ir.Statement) {
	switch statement := statement.(type) {
	case ir.Assign:
		analysis.define(statement.Local, analysis.value(statement.Value))
	case ir.Declare:
		analysis.define(statement.Local, analysis.value(statement.Value))
	case ir.Evaluate:
		analysis.value(statement.Value)
	case ir.WriteLine:
		analysis.value(statement.Value)
	case ir.Panic:
		analysis.value(statement.Message)
	case ir.SetProperty:
		holder := analysis.value(statement.Object)
		held := analysis.value(statement.Value)
		analysis.write(WriteField, statement.Site, statement.Name, holder, held, statement.Name)
	case ir.SetIndex:
		holder := analysis.value(statement.Array)
		analysis.value(statement.Index)
		held := analysis.value(statement.Value)
		analysis.write(WriteElement, statement.Site, "", holder, held, elementKey)
	case ir.If:
		analysis.value(statement.Condition)
		before := analysis.state.copy()
		for _, inner := range statement.Then {
			analysis.expressionEffect(inner)
		}
		then := analysis.state
		analysis.state = before
		for _, inner := range statement.Else {
			analysis.expressionEffect(inner)
		}
		analysis.state.join(then)
	case ir.Block:
		for _, inner := range statement.Body {
			analysis.expressionEffect(inner)
		}
	default:
		analysis.unknown(fmt.Sprintf("%T", statement))
	}
}

func (analysis *analysis) transferAnswer(move ir.ParallelMap, items value) TransferAnswer {
	result := TransferAnswer{
		Graph:       analysis.graph,
		Site:        move.Site,
		At:          analysis.graph.Instructions[analysis.instruction].At,
		Function:    analysis.function,
		Instruction: analysis.instruction,
		Owner:       -1,
	}
	read, ok := move.Items.(ir.Read)
	if !ok {
		result.Answer = OwnershipAnswer{Verdict: Unknown, Evidence: []string{"candidate is not an owned local"}}
		return result
	}
	result.Owner = read.Local
	snapshot := OwnershipSnapshot{Complete: !analysis.proof.top}
	all := objects{}
	for key, fields := range analysis.state.heap {
		all[key] = true
		for _, held := range fields {
			for target := range held.strong {
				all[target] = true
			}
			for target := range held.weak {
				all[target] = true
			}
		}
	}
	for _, held := range analysis.state.locals {
		for key := range held.strong {
			all[key] = true
		}
		for key := range held.weak {
			all[key] = true
		}
	}
	for key := range items.strong {
		all[key] = true
	}
	allocationInstructions := map[int]flow.InstructionId{}
	for key, site := range analysis.sites {
		allocationInstructions[site] = key.instruction
	}
	for key := range all {
		var allocation *ir.Statement
		var instruction flow.InstructionId
		if key > 0 {
			instruction = allocationInstructions[siteOf(key)]
			allocation = analysis.graph.Instructions[instruction].At
		}
		snapshot.Objects = append(snapshot.Objects, OwnershipObject{
			Id:                    int(key),
			AllocationInstruction: instruction,
			Allocation:            allocation,
			Unknown:               key <= 0 || key%2 == 0 || analysis.state.exposed(key),
		})
		for field, held := range analysis.state.heap[key] {
			label := "." + field
			if field == elementKey {
				label = "[]"
			}
			for to := range held.strong {
				snapshot.Edges = append(snapshot.Edges, OwnershipEdge{int(key), int(to), label, false})
			}
			for to := range held.weak {
				snapshot.Edges = append(snapshot.Edges, OwnershipEdge{int(key), int(to), label, true})
			}
		}
	}
	// The existing interpreter has no dynamic region inventory. Never pretend
	// graph type identities are runtime region identities.
	candidateReach := analysis.state.reach(items)
	for key := range candidateReach {
		if key > 0 && (!analysis.classifiedSites[siteOf(key)] || analysis.graphSites[siteOf(key)]) {
			snapshot.Complete = false
		}
	}
	for local, held := range analysis.state.locals {
		if local >= len(analysis.proof.program.Locals) {
			if !held.empty() {
				snapshot.Complete = false
			}
			continue
		}
		declared := analysis.proof.program.Locals[local]
		name := fmt.Sprintf("%s#%d", declared.Name, local)
		after, use := analysis.continuationUse(local)
		for key := range held.strong {
			snapshot.Roots = append(snapshot.Roots, OwnershipRoot{name, int(key), false, declared.Borrowed, after, use})
		}
		for key := range held.weak {
			snapshot.Roots = append(snapshot.Roots, OwnershipRoot{name, int(key), true, declared.Borrowed, after, use})
		}
	}
	sort.Slice(
		snapshot.Objects,
		func(left, right int) bool { return snapshot.Objects[left].Id < snapshot.Objects[right].Id },
	)
	sort.Slice(snapshot.Edges, func(left, right int) bool {
		x, y := snapshot.Edges[left], snapshot.Edges[right]
		if x.From != y.From {
			return x.From < y.From
		}
		if x.Label != y.Label {
			return x.Label < y.Label
		}
		if x.To != y.To {
			return x.To < y.To
		}
		return !x.Weak && y.Weak
	})
	result.Answer = QueryOwnership(
		snapshot,
		fmt.Sprintf("%s#%d", analysis.proof.program.Locals[read.Local].Name, read.Local),
	)
	return result
}

func (analysis *analysis) continuationUse(local int) (bool, flow.InstructionId) {
	type position struct {
		block flow.BlockId
		index int
	}
	var pending []position
	for _, block := range analysis.graph.Blocks {
		for index, id := range block.Instructions {
			if id == analysis.instruction {
				pending = append(pending, position{block.Id, index + 1})
			}
		}
	}
	seen := map[position]bool{}
	declaration := flow.DeclarationId(local + 1)
	for len(pending) > 0 {
		at := pending[0]
		pending = pending[1:]
		if seen[at] {
			continue
		}
		seen[at] = true
		block, _ := analysis.graph.Block(at.block)
		killed := false
		for index := at.index; index < len(block.Instructions); index++ {
			instruction := analysis.graph.Instructions[block.Instructions[index]]
			for _, use := range instruction.Uses {
				if analysis.graph.Identifiers[use.Identifier].Declaration == declaration {
					return true, instruction.Id
				}
			}
			for _, define := range instruction.Defines {
				if analysis.graph.Identifiers[define.Identifier].Declaration == declaration {
					killed = true
				}
			}
			if killed {
				if terminal, ok := block.Terminal.(*flow.MayThrow); ok && index == len(block.Instructions)-1 {
					pending = append(pending, position{terminal.Handler, 0})
				}
				break
			}
		}
		if !killed {
			flow.EachSuccessor(block.Terminal, func(next flow.BlockId) { pending = append(pending, position{next, 0}) })
		}
	}
	return false, 0
}

func (analysis *analysis) tagOwnershipGraph(made value, ids []int, program bool) {
	if !analysis.proof.ownership {
		return
	}
	for key := range made.strong {
		if key > 0 {
			analysis.classifiedSites[siteOf(key)] = true
			if program {
				analysis.graphSites[siteOf(key)] = true
			}
		}
	}
	for _, id := range ids {
		if analysis.proof.program.GraphTypes[id] {
			for key := range made.strong {
				if key > 0 {
					analysis.graphSites[siteOf(key)] = true
				}
			}
		}
	}
}
