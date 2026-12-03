package native

import (
	"maps"
	"reflect"

	"github.com/system-inc/adamic/internal/ir"
)

// Regions, the arenas of docs/memory.md (#272q6cv): a statement that makes values nothing reaches
// after it gets a region, and they're allocated in it and let go of together when it ends
// (runtime/region.c), instead of one malloc and one free each.
//
// Three facts decide it, each a fixed point over the program's functions:
//
//   - A function returns fresh when every value it returns is an object literal made in the return
//     itself (no spread), undefined, or what a call to a function that returns fresh returns. Such a
//     function has a second version taking a hidden region parameter: the literal its return makes
//     is allocated in it, and the calls whose results become that literal's fields, or its return,
//     are handed it on, to their own region versions. Every other call it makes is to a heap
//     version. That's Tofte and Talpin's region polymorphism:
//     which region a value lives in is the caller's to say, never a global's.
//   - A parameter flows nowhere when nothing the function does with it, or with a value read out of
//     it (a field, a field's field), lets it outlive the call: it's only read, tested, compared, and
//     handed to parameters that flow nowhere themselves. Stored, returned, assigned, captured, handed
//     to a closure or to anything else, it escapes.
//   - A statement gets a region when it hands what a call to a function that returns fresh returns
//     straight to a parameter that flows nowhere, as total += check(build(depth)) does: that value
//     and everything made into it are dead when the statement ends, and the region with them.
type regionPlan struct {
	// fresh are the functions that take a region.
	fresh map[int]bool

	// referenceWrites is conservative: an operation/callee may write a reference after allocation.
	referenceWrites map[int]bool

	// flows says, per function and parameter position, whether that parameter escapes (true) or
	// flows nowhere (false). A position not in it escapes.
	escapes map[int]map[int]bool

	// statements are the statements that get a region.
	statements           map[*ir.Statement]bool
	program              *ir.Program
	classObjects         map[int]int
	environments         map[*ir.Statement]environmentPlacement
	environmentArguments map[int]map[int]bool
	asyncLocals          map[int]bool
	cleanups             map[string]string
}

func planRegions(program *ir.Program) *regionPlan {
	plan := &regionPlan{
		fresh:                map[int]bool{},
		referenceWrites:      map[int]bool{},
		escapes:              map[int]map[int]bool{},
		statements:           map[*ir.Statement]bool{},
		program:              program,
		classObjects:         map[int]int{},
		environments:         map[*ir.Statement]environmentPlacement{},
		environmentArguments: map[int]map[int]bool{},
		cleanups:             map[string]string{},
	}
	// Escape: start from every object parameter of a named function flowing nowhere, and mark any
	// that escapes, until none changes. A suspending function's parameters escape from the start: its
	// body runs on past the call that handed them over (a generator's from its first next, an async
	// one's past its first await), long after the caller's statement region has ended (#kha2ea0).
	for index, function := range program.Functions {
		plan.escapes[index] = map[int]bool{}
		for position, parameter := range function.Parameters {
			local := program.Locals[parameter]
			plan.escapes[index][position] = function.Closure ||
				function.Suspends() ||
				local.Captured ||
				local.ExpressionAssigned ||
				local.Type != ir.Object ||
				function.Foreign != nil
		}
	}
	for changed := true; changed; {
		changed = false
		for index, function := range program.Functions {
			for position, parameter := range function.Parameters {
				if !plan.escapes[index][position] && plan.escaping(function.Body, parameter) {
					plan.escapes[index][position] = true
					changed = true
				}
			}
		}
	}
	plan.planEnvironments()
	// Fresh: start from every named function returning an object, and take away any that returns
	// something else, until none changes.
	for index, function := range program.Functions {
		if !function.Closure && function.RestElement == 0 && function.Returns == ir.Object && function.Foreign == nil {
			plan.fresh[index] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for index := range plan.fresh {
			if !plan.returnsFresh(program, index) {
				delete(plan.fresh, index)
				changed = true
			}
		}
	}
	// A nonescaping consumer may still replace a regional object's reference field. It has no
	// hidden region argument, so force cleanup before calling any consumer that may do that.
	for changed := true; changed; {
		changed = false
		for index, function := range program.Functions {
			if !plan.referenceWrites[index] && plan.writesReferences(function.Body) {
				plan.referenceWrites[index] = true
				changed = true
			}
		}
	}
	var statements func([]ir.Statement)
	statements = func(list []ir.Statement) {
		for index := range list {
			switch statement := list[index].(type) {
			case ir.Assign, ir.Declare, ir.Evaluate, ir.WriteLine:
				if plan.feedsRegion(statement) {
					plan.statements[&list[index]] = true
				}
			case ir.AllocateEnvironment, ir.Block, ir.Break, ir.Continue, ir.Debugger, ir.ForOf, ir.If,
				ir.Labeled, ir.Loop, ir.Panic, ir.Return, ir.SetIndex, ir.SetProperty, ir.SourceLine,
				ir.Switch, ir.Throw, ir.Try:
				// None gets a region: a region spans a statement that runs straight through and keeps
				// nothing, and each of these holds a body (walked below), leaves, or writes into storage
				// that outlives it.
			}
			walkStatement(list[index], func(ir.Expression) {
				// Only the statement lists matter here, and feedsRegion reads a statement's expressions itself.
			}, statements)
		}
	}
	for index := range program.Functions {
		// A suspending body's statements get no region: its locals live in frame cells, and whether a
		// region may span a statement there is left to a later step (#kha2ea0, Memory's rule 2).
		if program.Functions[index].Suspends() {
			continue
		}
		statements(program.Functions[index].Body)
	}
	// Main never suspends: a top-level await moves its body into an async module function
	// (flow.NormalizeAsync, which leaves Main nil), and a yield lives only in a generator function.
	statements(program.Main)
	return plan
}

// returnsFresh reports whether every value a function returns is fresh, as the plan stands.
func (plan *regionPlan) returnsFresh(program *ir.Program, function int) bool {
	// Class allocators return their declared object after initialization. Its identity and
	// fields stay in that allocation; it may use a region only if no other path exposes it.
	for _, class := range program.Classes {
		if class.Constructor != function {
			continue
		}
		body := program.Functions[function].Body
		if len(body) < 2 {
			return false
		}
		declaration, ok := body[0].(ir.Declare)
		if !ok {
			return false
		}
		literal, ok := declaration.Value.(ir.ObjectLiteral)
		if !ok || literal.Class == 0 || program.Classes[literal.Class-1].Graph || literal.ProgramRegion {
			return false
		}
		returned, ok := body[len(body)-1].(ir.Return)
		if !ok {
			return false
		}
		read, ok := returned.Value.(ir.Read)
		if !ok || read.Local != declaration.Local {
			return false
		}
		// A closure that captures the object (this, in the source) holds it through a cell that
		// escaping doesn't follow, since MakeClosure names only its function: keep it on the heap, as
		// a captured parameter is (planRegions).
		if program.Locals[declaration.Local].Captured || plan.escaping(body[1:len(body)-1], declaration.Local) {
			return false
		}
		plan.classObjects[function] = declaration.Local
		return true
	}
	fresh := true
	var statements func([]ir.Statement)
	statements = func(list []ir.Statement) {
		for _, statement := range list {
			if returned, ok := statement.(ir.Return); ok && !plan.freshValue(returned.Value) {
				fresh = false
			}
			walkStatement(statement, func(ir.Expression) {
				// Only the statement lists matter here: a return's value is read above, where it's met.
			}, statements)
		}
	}
	statements(program.Functions[function].Body)
	return fresh
}

// freshValue reports whether a returned value is one a region can hold: an object literal made right
// there, undefined, or what a function that returns fresh returns.
func (plan *regionPlan) freshValue(value ir.Expression) bool {
	switch value := value.(type) {
	case ir.ObjectLiteral:
		return !value.ProgramRegion && value.Spread == nil && !plan.program.IsGraph(value.GraphTypes)
	case ir.Undefined:
		return true
	case ir.Call:
		return plan.regionTarget(value) >= 0
	case ir.IterableOf:
		// A generator seen as an object: its storage is a frame, never an object a region can hold.
		return false
	}
	return false
}

// escaping reports whether a parameter, or anything read out of it, can outlive the call, as the
// plan stands.
func (plan *regionPlan) escaping(body []ir.Statement, parameter int) bool {
	escaped := false
	// derived reports whether an expression's value may be the parameter's object or something read
	// out of it, and marks the escape when such a value is used for more than looking at.
	var derived func(expression ir.Expression) bool
	derived = func(expression ir.Expression) bool {
		switch expression := expression.(type) {
		case nil:
			return false
		case ir.Read:
			return expression.Local == parameter
		case ir.Property:
			// A number or a boolean read off the parameter is a copy, and can't carry the object out: the
			// object is looked at, and the value is no part of it (#1jch5ez). A string field is held by
			// reference and may be in the object's region, so it stays derived.
			if derived(expression.Object) {
				switch expression.Of {
				case ir.Number, ir.Boolean, ir.MaybeNumber, ir.MaybeBoolean:
					return false
				}
				return true
			}
			return false
		case ir.Narrow:
			return derived(expression.Value)
		case ir.Defined:
			// A check that the value is there, and the value itself.
			return derived(expression.Value)
		case ir.Unwrap:
			return derived(expression.Value)
		case ir.CheckedCast:
			for _, allowed := range expression.Allowed {
				derived(allowed)
			}
			return derived(expression.Value)
		case ir.Call:
			for position, argument := range expression.Arguments {
				if derived(argument) && plan.callEscapes(expression, position) {
					escaped = true
				}
			}
			return false
		}
		// Anything else may hold on to an operand unless it's a consumer, done with its operands once
		// it's evaluated (borrow.go): a comparison, a test for undefined, a length.
		operands := false
		eachOperand(expression, func(operand ir.Expression) {
			if derived(operand) {
				operands = true
			}
		})
		if operands && !consumes(expression) {
			escaped = true
		}
		return false
	}
	var statements func([]ir.Statement)
	statements = func(list []ir.Statement) {
		for _, statement := range list {
			switch statement := statement.(type) {
			case ir.SetProperty:
				// Writing into the parameter's object is looking at it; writing it, or something read out
				// of it, anywhere is letting it go.
				derived(statement.Object)
				if derived(statement.Value) {
					escaped = true
				}
				continue
			case ir.SetIndex:
				derived(statement.Array)
				derived(statement.Index)
				if derived(statement.Value) {
					escaped = true
				}
				continue
			case ir.AllocateEnvironment, ir.Assign, ir.Block, ir.Break, ir.Continue, ir.Debugger, ir.Declare,
				ir.Evaluate, ir.ForOf, ir.If, ir.Labeled, ir.Loop, ir.Panic, ir.Return, ir.SourceLine,
				ir.Switch, ir.Throw, ir.Try, ir.WriteLine:
				// Read below, as every statement but a write into an object or an array is.
			}
			// Every expression a statement holds directly is its own: a value derived from the
			// parameter there is declared, assigned, returned, printed or iterated, and escapes. A
			// condition is a boolean, which can't be.
			walkStatement(statement, func(ir.Expression) {
				// Only the statement lists matter here: eachOperandOfStatement reads the statement's own below.
			}, statements)
			eachOperandOfStatement(statement, func(expression ir.Expression) {
				if derived(expression) {
					escaped = true
				}
			})
		}
	}
	statements(body)
	return escaped
}

// feedsRegion reports whether a statement hands what a fresh function returns straight to a
// parameter that flows nowhere: the statement's region holds it.
func (plan *regionPlan) feedsRegion(statement ir.Statement) bool {
	feeds := false
	walk(statement, func(expression ir.Expression) {
		if call, ok := expression.(ir.Call); ok {
			for position, argument := range call.Arguments {
				if inner, isCall := argument.(ir.Call); isCall &&
					plan.regionTarget(inner) >= 0 &&
					!plan.callEscapes(call, position) {
					feeds = true
				}
			}
		}
	})
	return feeds
}

// eachOperandOfStatement visits the expressions a statement holds directly: its own, not those of
// the statements it holds, and not what's inside them.
func eachOperandOfStatement(statement ir.Statement, visit func(ir.Expression)) {
	var each func(value reflect.Value)
	each = func(value reflect.Value) {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() {
				return
			}
			if expression, ok := value.Interface().(ir.Expression); ok {
				visit(expression)
				return
			}
			each(value.Elem())
		case reflect.Struct:
			for index := 0; index < value.NumField(); index++ {
				each(value.Field(index))
			}
		case reflect.Slice:
			if _, nested := value.Interface().([]ir.Statement); nested {
				return
			}
			for index := 0; index < value.Len(); index++ {
				each(value.Index(index))
			}
		}
	}
	each(reflect.ValueOf(statement))
}

// regionVariants is the versions a function is emitted in: every function on the heap, and a
// function that returns fresh again in a region. The region version is handed a region that is never
// `NULL`, so it knows which of its values are in it, and holds those without counting (regionValue);
// the heap version is the function as it was before regions.
func (nativeEmitter *emitter) regionVariants(function int) []bool {
	if nativeEmitter.regions.fresh[function] {
		return []bool{false, true}
	}
	return []bool{false}
}

// regionFunctionName is the C name of a fresh function's region version.
func (nativeEmitter *emitter) regionFunctionName(function int) string {
	return nativeEmitter.functionName(function) + "_in"
}

// regionFor is the region a call to a function that takes one is handed: the one its parent said
// (a statement's region, or the function's own), or none, and then it's the heap version's call.
func (nativeEmitter *emitter) regionFor(call ir.Call) string {
	if nativeEmitter.regions.regionTarget(call) < 0 || nativeEmitter.depth != nativeEmitter.regionCallDepth {
		return ""
	}
	return nativeEmitter.regionCallArgument
}

// regionValue puts an object made in a region in a temporary the statement doesn't own: immortal
// until its region ends, it takes no retain and no release, held in a field or returned.
func (nativeEmitter *emitter) regionValue(value string) string {
	name := nativeEmitter.temporary()
	nativeEmitter.line("adamic_object *%s = %s;", name, value)
	if nativeEmitter.regionValues == nil {
		nativeEmitter.regionValues = map[string]bool{}
	}
	nativeEmitter.regionValues[name] = true
	return name
}

// handRegion evaluates an expression with a region for it, when it's a call to a function that
// takes one; anything else is evaluated as it would be.
func (nativeEmitter *emitter) handRegion(expression ir.Expression, region string) string {
	call, isCall := expression.(ir.Call)
	if region == "" || !isCall || nativeEmitter.regions.regionTarget(call) < 0 {
		return nativeEmitter.value(expression)
	}
	outerDepth, outerArgument := nativeEmitter.regionCallDepth, nativeEmitter.regionCallArgument
	nativeEmitter.regionCallDepth, nativeEmitter.regionCallArgument = nativeEmitter.depth+1, region
	value := nativeEmitter.value(expression)
	nativeEmitter.regionCallDepth, nativeEmitter.regionCallArgument = outerDepth, outerArgument
	return value
}

// regionStatement emits a statement that gets a region: the region before it, and its end after.
func (nativeEmitter *emitter) regionStatement(at *ir.Statement) bool {
	if !nativeEmitter.regions.statements[at] {
		return false
	}
	region := nativeEmitter.temporary()
	nativeEmitter.line("adamic_region %s = ADAMIC_REGION;", region)
	if nativeEmitter.regions.writesReferences([]ir.Statement{*at}) {
		nativeEmitter.line("%s.holds_outside = true;", region)
	}
	outer := nativeEmitter.statementRegion
	nativeEmitter.statementRegion = region
	nativeEmitter.statement(*at)
	nativeEmitter.statementRegion = outer
	nativeEmitter.line("adamic_region_end(&%s);", region)
	return true
}

// Every possible implementation must finish with the argument before its region can end.
func (plan *regionPlan) callEscapes(call ir.Call, position int) bool {
	if plan.program.CallExpandsArguments(call) {
		return true
	}
	targets := plan.program.CallTargets(call)
	if len(targets) == 0 {
		return true
	}
	for _, target := range targets {
		escapes, known := plan.escapes[target][position]
		if !known || escapes {
			return true
		}
	}
	return false
}

// regionTarget selects a variant only when there is one proven target and the
// call uses the direct `ABI`. Virtual tables contain heap variants, even when all
// targets return fresh, so virtual calls stay on the counted heap.
func (plan *regionPlan) regionTarget(call ir.Call) int {
	targets := plan.program.CallTargets(call)
	if call.Virtual != 0 || plan.program.CallExpandsArguments(call) || len(targets) != 1 || !plan.fresh[targets[0]] {
		return -1
	}
	return targets[0]
}

// writesReferences is deliberately broader than a parameter-specific mutation summary. Reads and
// plain literals are safe; reference stores, opaque operations (callbacks included), and calls
// that transitively contain either require cleanup. Newly added operations fall back to cleanup.
func (plan *regionPlan) writesReferences(body []ir.Statement) bool {
	writes := false
	var statements func([]ir.Statement)
	statements = func(list []ir.Statement) {
		for _, statement := range list {
			if store, ok := statement.(ir.SetProperty); ok && store.Value.Type().IsReference() {
				writes = true
			}
			walkStatement(statement, func(expression ir.Expression) {
				switch expression := expression.(type) {
				case ir.Call:
					targets := plan.program.CallTargets(expression)
					if len(targets) == 0 {
						writes = true
					}
					for _, target := range targets {
						writes = writes || plan.referenceWrites[target]
					}
				case ir.ObjectLiteral, ir.MakeClosure:
					// These allocate new values; their operands are visited separately.
				default:
					writes = writes || !pureKind(expression)
				}
			}, statements)
		}
	}
	statements(body)
	return writes
}

// Environment placement is one decision for the explicit entry allocation, never
// a decision for an individual slot. Unknown operations keep the counted heap.
type environmentPlacement uint8

const (
	environmentHeap environmentPlacement = iota
	environmentStack
	environmentRegion
)

// Keep at most 64 slots on the stack (about 2.6 KB on amd64). Larger fixed
// layouts use a region owned by this call. The IR has no variable layouts yet.
const stackEnvironmentSlots = 64

func (plan *regionPlan) planEnvironments() {
	plan.asyncLocals = map[int]bool{}
	for local, binding := range plan.program.Locals {
		if !binding.Global &&
			binding.Function >= 0 &&
			binding.Function < len(plan.program.Functions) &&
			plan.program.Functions[binding.Function].Suspends() {
			plan.asyncLocals[local] = true
		}
	}
	for index, function := range plan.program.Functions {
		plan.environmentArguments[index] = map[int]bool{}
		for position, parameter := range function.Parameters {
			// Captured parameters can be forwarded through a closure not visible at
			// this call site. They remain conservative even if the closure is local.
			plan.environmentArguments[index][position] = function.Suspends() || plan.program.Locals[parameter].Captured
		}
	}
	for changed := true; changed; {
		changed = false
		for index, function := range plan.program.Functions {
			for position, parameter := range function.Parameters {
				if !plan.environmentArguments[index][position] &&
					plan.environmentEscapes(nil, map[int]bool{parameter: true}, [][]ir.Statement{function.Body}) {
					plan.environmentArguments[index][position] = true
					changed = true
				}
			}
		}
	}
	bodies := [][]ir.Statement{plan.program.Main}
	for _, function := range plan.program.Functions {
		bodies = append(bodies, function.Body)
	}
	for _, function := range plan.program.Functions {
		// Suspended cells are owned by the counted async frame.
		if function.Suspends() {
			continue
		}
		for index := range function.Body {
			site := &function.Body[index]
			allocation, ok := (*site).(ir.AllocateEnvironment)
			if !ok {
				continue
			}
			cells := map[int]bool{}
			graph := false
			for _, local := range allocation.Cells {
				cells[local] = true
				graph = graph || plan.program.Locals[local].GraphCell || plan.program.Locals[local].ProgramRegion
			}
			if graph || plan.environmentEscapes(cells, map[int]bool{}, bodies) {
				continue
			}
			placement := environmentStack
			if len(allocation.Cells) > stackEnvironmentSlots {
				placement = environmentRegion
			}
			plan.environments[site] = placement
		}
	}
}

func (plan *regionPlan) environmentCallEscapes(targets ir.FunctionTargets, position int) bool {
	if targets.Unknown || len(targets.Functions) == 0 {
		return true
	}
	for _, target := range targets.Functions {
		escapes, known := plan.environmentArguments[target][position]
		if !known || escapes {
			return true
		}
	}
	return false
}

// This monotone taint proof follows closure values through aliases and captures.
// Cells identify the storage being proved; reading a slot's value does not itself
// expose that storage. Making a closure retaining the slot does. We scan all
// bodies because a forwarded ancestor slot can escape from a nested helper.
// Stores into containers are deliberately escapes even for local containers.
func (plan *regionPlan) environmentEscapes(cells, aliases map[int]bool, bodies [][]ir.Statement) bool {
	escaped, changed := false, true
	// aliased grows from aliases, the caller's seeds, as the proof finds more locals the cells reach.
	aliased := maps.Clone(aliases)
	var derived func(ir.Expression) bool
	derived = func(expression ir.Expression) bool {
		switch expression := expression.(type) {
		case nil:
			return false
		case ir.Read:
			return aliased[expression.Local]
		case ir.ClosureSelf:
			// A named function expression can return or store its current carrier.
			// No caller-specific self identity is represented in this proof.
			return len(cells) != 0
		case ir.BoundClosure:
			return derived(ir.MakeClosure{Function: expression.Function})
		case ir.MakeClosure:
			for _, local := range plan.program.Functions[expression.Function].Environment {
				if cells[local] || aliased[local] {
					return true
				}
			}
			return false
		case ir.Call:
			for position, argument := range expression.Arguments {
				// Virtual callees stay outside the call-storage proof even when all known overrides borrow.
				if derived(argument) && (expression.Virtual != 0 ||
					plan.program.CallExpandsArguments(expression) ||
					plan.environmentCallEscapes(
						ir.FunctionTargets{Functions: plan.program.CallTargets(expression)},
						position,
					)) {
					escaped = true
				}
			}
			return false
		case ir.CallClosure:
			// Visit the callee for evaluation effects without inspecting its target
			// field. Calling a carrier synchronously does not retain the carrier.
			eachOperand(expression, func(operand ir.Expression) { derived(operand) })
			targets := plan.program.ClosureTargets(expression)
			// An async callee retains self in its frame. Unknown void calls can
			// also be async: a promise-returning function may be used as void.
			if derived(expression.Closure) && plan.environmentCalleeEscapes(targets, expression.Returns) {
				escaped = true
			}
			for position, argument := range expression.Arguments {
				if derived(argument) &&
					(len(expression.Spread) != 0 || plan.environmentCallEscapes(targets, position)) {
					escaped = true
				}
			}
			return false
		case ir.ArrayMap, ir.ArrayVisit, ir.ArraySort, ir.ArrayReduce, ir.ArrayFrom, ir.MapForEach:
			targets := plan.program.ClosureTargets(expression)
			// These runtime loops borrow the callback for the duration of the
			// operation. Their implementation never keeps it. Other operands may
			// be handed to user code or retained by the result, so keep them out.
			var callback ir.Expression
			operands := []ir.Expression{}
			switch call := expression.(type) {
			case ir.ArrayMap:
				callback = call.Callback
				operands = append(operands, call.Array)
			case ir.ArrayVisit:
				callback = call.Callback
				operands = append(operands, call.Array)
			case ir.ArraySort:
				callback = call.Callback
				operands = append(operands, call.Array)
			case ir.ArrayReduce:
				callback = call.Callback
				operands = append(operands, call.Array, call.Initial)
			case ir.ArrayFrom:
				callback = call.Callback
				operands = append(operands, call.Length)
			case ir.MapForEach:
				callback = call.Callback
				operands = append(operands, call.Map)
			}
			if derived(callback) && plan.environmentCalleeEscapes(targets, 0) {
				escaped = true
			}
			for _, operand := range operands {
				if derived(operand) {
					escaped = true
				}
			}
			return false
		case ir.Defined:
			return derived(expression.Value)
		case ir.Narrow:
			return derived(expression.Value)
		case ir.Unwrap:
			return derived(expression.Value)
		case ir.Box:
			return derived(expression.Value)
		case ir.MaybeOf:
			return derived(expression.Value)
		case ir.Conditional:
			derived(expression.Condition)
			left, right := derived(expression.WhenTrue), derived(expression.WhenNot)
			return left || right
		case ir.Coalesce:
			derived(expression.Panic)
			left, right := derived(expression.Value), derived(expression.Fallback)
			return left || right
		}
		operands := false
		eachOperand(expression, func(operand ir.Expression) {
			if derived(operand) {
				operands = true
			}
		})
		if operands && !consumes(expression) {
			escaped = true
		}
		// A consumer returns a primitive independent of its operands. Other
		// reference results may still carry the taint (property/element reads).
		return operands && expression.Type().IsReference()
	}
	var statements func([]ir.Statement)
	statements = func(body []ir.Statement) {
		for _, statement := range body {
			switch statement := statement.(type) {
			case ir.Declare:
				if derived(statement.Value) {
					if plan.asyncLocals[statement.Local] ||
						plan.program.Locals[statement.Local].Global ||
						plan.program.Locals[statement.Local].Captured {
						escaped = true
					}
					if !aliased[statement.Local] {
						aliased[statement.Local] = true
						changed = true
					}
				}
			case ir.Assign:
				if derived(statement.Value) {
					if plan.asyncLocals[statement.Local] ||
						plan.program.Locals[statement.Local].Global ||
						plan.program.Locals[statement.Local].Captured {
						escaped = true
					}
					if !aliased[statement.Local] {
						aliased[statement.Local] = true
						changed = true
					}
				}
			case ir.Evaluate:
				derived(statement.Value)
			case ir.AllocateEnvironment:
			default:
				eachOperandOfStatement(statement, func(value ir.Expression) {
					if derived(value) {
						escaped = true
					}
				})
			}
			walkStatement(statement, func(ir.Expression) {
				// Only the statement lists matter here: the cases above read the statement's own expressions.
			}, statements)
		}
	}
	for changed && !escaped {
		changed = false
		for _, body := range bodies {
			statements(body)
		}
	}
	return escaped
}

// Async entry keeps its carrier after the call returns. Unknown calls with a
// non-void result outside Promise and Union cannot use the async `ABI`.
func (plan *regionPlan) environmentCalleeEscapes(targets ir.FunctionTargets, returns ir.Type) bool {
	if (targets.Unknown || len(targets.Functions) == 0) &&
		(returns == 0 || returns == ir.Promise || returns == ir.Union) {
		return true
	}
	for _, target := range targets.Functions {
		if plan.program.Functions[target].Suspends() {
			return true
		}
	}
	return false
}
