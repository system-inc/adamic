// Functions and declarations moved unchanged from emit.go.
package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
)

func (nativeEmitter *emitter) functionName(function int) string {
	if nativeEmitter.functionNames == nil {
		nativeEmitter.functionNames = map[int]string{}
	}
	if name, ok := nativeEmitter.functionNames[function]; ok {
		return name
	}
	name := nativeEmitter.namedFunction(function)
	nativeEmitter.functionNames[function] = name
	return name
}

func (nativeEmitter *emitter) signature(function int) string {
	declared := nativeEmitter.program.Functions[function]
	if declared.Closure {
		// Every closure's code is called the same way (adamic_code): its arguments and result as
		// adamic_value, whatever their types.
		count := ""
		if nativeEmitter.program.PackedCountNeeded(function) {
			count = ", size_t argument_count"
		}
		return fmt.Sprintf(
			"adamic_value %s(adamic_closure *self, adamic_value *arguments%s)",
			nativeEmitter.functionName(function),
			count,
		)
	}
	returns := "void"
	if declared.Returns != 0 {
		returns = cType(declared.Returns)
	}
	parameters := []string{}
	name := nativeEmitter.functionName(function)
	if nativeEmitter.inRegion {
		// The version that makes its result in the region it's handed, never `NULL` (region_plan.go).
		parameters = append(parameters, "adamic_region *region")
		name = nativeEmitter.regionFunctionName(function)
	}
	for _, parameter := range declared.Parameters {
		parameters = append(
			parameters,
			cType(nativeEmitter.program.Locals[parameter].Type)+" "+nativeEmitter.localName(parameter),
		)
	}
	if declared.ArgumentsCount != 0 {
		parameters = append(parameters, "double "+nativeEmitter.localName(declared.ArgumentsCount-1))
	}
	if len(parameters) == 0 {
		parameters = append(parameters, "void")
	}
	return fmt.Sprintf("%s %s(%s)", returns, name, strings.Join(parameters, ", "))
}

// stackCheck is a function's stack guard, naming the function in its overflow panic. The macro
// joins a short name to its message as literals; a message past a C literal's limit is written
// whole, as bytes (cString), since the preprocessor cannot join those.
func stackCheck(name string) string {
	if message := "RangeError: Maximum call stack size exceeded in " + name; len(message) > longestLiteral {
		return "ADAMIC_CHECK_STACK_MESSAGE(" + cString(message) + ")"
	}
	return "ADAMIC_CHECK_STACK_NAMED(" + cString(name) + ")"
}

// functionBody emits a function's body. A string parameter is retained on entry and released on
// every way out, like any local, so a function may reassign it without touching its caller's.
func (nativeEmitter *emitter) functionBody(function ir.Function) {
	// emitting is the emitter's own copy of function, which its statements read through nativeEmitter.function.
	emitting := function
	nativeEmitter.function = &emitting
	nativeEmitter.functionDepth = len(nativeEmitter.scopes)
	nativeEmitter.scopes = append(nativeEmitter.scopes, nil)
	// Recursion that runs out of stack panics, as Node's does, rather than crashing (stack.c). The
	// panic names the source declaration, not the instance, so instances sharing a stable symbol
	// emit one body (emit.go).
	name := function.Name
	if len(function.Source.Declaration) != 0 {
		name = function.Source.Declaration[len(function.Source.Declaration)-1]
	}
	if name == "" {
		name = "<anonymous>"
	}
	nativeEmitter.line("%s;", stackCheck(name))
	if function.ArgumentsCount != 0 && !function.Closure {
		nativeEmitter.line("(void)%s;", nativeEmitter.localName(function.ArgumentsCount-1))
	}
	if function.Closure {
		nativeEmitter.line("(void)self;")
		if nativeEmitter.program.PackedCountNeeded(nativeEmitter.functionIndex) {
			nativeEmitter.line("(void)argument_count;")
		}
		nativeEmitter.line("(void)arguments;")
		if function.ArgumentsCount != 0 {
			count := "(double)argument_count"
			if function.Receiver {
				count += " - 1"
			}
			nativeEmitter.line("double %s = %s;", nativeEmitter.localName(function.ArgumentsCount-1), count)
			nativeEmitter.line("(void)%s;", nativeEmitter.localName(function.ArgumentsCount-1))
		}
		for index, parameter := range function.Parameters {
			local := nativeEmitter.program.Locals[parameter]
			if function.RestElement != 0 && index == len(function.Parameters)-1 {
				slot := nativeEmitter.program.RestArgumentSlots[ir.FunctionRestArguments(function)]
				if function.Receiver {
					slot++
				}
				nativeEmitter.line(
					"adamic_array *%s = arguments[%d].reference;",
					nativeEmitter.localName(parameter),
					slot,
				)
				continue
			}
			value := unslotted(local.Type, fmt.Sprintf("arguments[%d].%s", index, member(local.Type)))
			if nativeEmitter.program.PackedCountNeeded(nativeEmitter.functionIndex) {
				value = closureArgument(local.Type, index)
			}
			if local.Type.IsReference() {
				value = fmt.Sprintf("(%s)%s", cType(local.Type), value)
			}
			if nativeEmitter.program.PackedCountNeeded(nativeEmitter.functionIndex) &&
				(local.Type.IsMaybe() || local.Type.IsReference()) {
				value = fmt.Sprintf("(argument_count > %d ? %s : %s)", index, value, absent(local.Type))
			}
			nativeEmitter.line("%s %s = %s;", cType(local.Type), nativeEmitter.localName(parameter), value)
		}
	}
	for index := range function.Body {
		if _, ok := function.Body[index].(ir.AllocateEnvironment); ok {
			nativeEmitter.allocateEnvironment(&function.Body[index])
		}
	}
	for _, parameter := range function.Parameters {
		local := nativeEmitter.program.Locals[parameter]
		if local.Captured {
			if local.EnvironmentCell && local.Type.IsReference() && local.Borrowed {
				// Invariant: lowering's borrow runs once every environment cell is made, and never marks a parameter
				// a cell holds borrowed, since the cell owns it.
				panic(fmt.Sprintf("native: a store into the borrowed parameter %s", local.Name))
			}
			// The cell owns the incoming value. No independent raw parameter survives entry.
			nativeEmitter.makeCell(
				parameter,
				nativeEmitter.localName(parameter),
				nativeEmitter.reuse.consumed[parameter],
			)
			continue
		}
		switch {
		case nativeEmitter.reuse.consumed[parameter]:
			// Its caller handed over a reference (reuse.go): it's the callee's to let go of.
			nativeEmitter.hold(nativeEmitter.localName(parameter))
		case nativeEmitter.program.Locals[parameter].Type.IsReference() &&
			!nativeEmitter.program.Locals[parameter].Borrowed:
			// A borrowed parameter is its caller's, kept alive for the whole call.
			nativeEmitter.line("adamic_retain(%s);", nativeEmitter.localName(parameter))
			nativeEmitter.hold(nativeEmitter.localName(parameter))
		}
	}
	for index := range function.Body {
		nativeEmitter.statementAt(&function.Body[index])
	}
	if function.Returns == 0 {
		nativeEmitter.releaseScopes(nativeEmitter.functionDepth)
		if function.Closure {
			nativeEmitter.line("return (adamic_value){.number = 0};")
		}
	} else {
		// Lowering records every permitted implicit return in the IR. C cannot always see
		// that all paths return; reaching this guard still means an IR exit was lost.
		nativeEmitter.line("adamic_unreachable();")
	}
	if nativeEmitter.debug {
		nativeEmitter.line(sourceLineReset)
	}
	nativeEmitter.scopes = nativeEmitter.scopes[:nativeEmitter.functionDepth]
	nativeEmitter.function = nil
}

func (nativeEmitter *emitter) returnStatement(statement ir.Return) {
	if statement.Value == nil {
		nativeEmitter.end()
		nativeEmitter.finallies(0)
		nativeEmitter.releaseScopes(nativeEmitter.functionDepth)
		if nativeEmitter.function != nil && nativeEmitter.function.Closure {
			nativeEmitter.line("return (adamic_value){.number = 0};")
		} else {
			nativeEmitter.line("return;")
		}
		return
	}
	value := ""
	if nativeEmitter.function != nil && nativeEmitter.inRegion {
		// A function that returns fresh makes what it returns in the region it was handed (region_plan.go).
		if literal, isLiteral := statement.Value.(ir.ObjectLiteral); isLiteral && literal.Spread == nil {
			nativeEmitter.regionLiteralDepth = nativeEmitter.depth + 1
		}
		value = nativeEmitter.handRegion(statement.Value, "region")
		if read, ok := statement.Value.(ir.Read); ok {
			if local, known := nativeEmitter.regions.classObjects[nativeEmitter.functionIndex]; known &&
				local == read.Local {
				nativeEmitter.regionValues[value] = true
			}
		}
		nativeEmitter.regionLiteralDepth = 0
	} else {
		value = nativeEmitter.value(statement.Value)
	}
	result := nativeEmitter.temporary()
	if statement.Value.Type().IsReference() && !nativeEmitter.regionValues[value] {
		held := statement.Value.Type()
		if _, isUndefined := statement.Value.(ir.Undefined); isUndefined &&
			nativeEmitter.function != nil &&
			nativeEmitter.function.Returns.IsReference() {
			// undefined is a null pointer of whatever reference the function returns, a string's
			// among them, not the object pointer it's typed as alone.
			held = nativeEmitter.function.Returns
		}
		nativeEmitter.line("%s %s = %s;", cType(held), result, nativeEmitter.kept(value))
	} else {
		nativeEmitter.line("%s %s = %s;", cType(statement.Value.Type()), result, value)
	}
	nativeEmitter.end()
	if len(nativeEmitter.handlers) > 0 {
		// Every finally open runs before the function returns. The result waits in a scope of its
		// own, so a throw from a finally, which replaces the return, lets go of it.
		held := []string{}
		if statement.Value.Type().IsReference() {
			held = append(held, result)
		}
		nativeEmitter.scopes = append(nativeEmitter.scopes, held)
		nativeEmitter.finallies(0)
		nativeEmitter.scopes = nativeEmitter.scopes[:len(nativeEmitter.scopes)-1]
	}
	nativeEmitter.releaseScopes(nativeEmitter.functionDepth)
	if nativeEmitter.function != nil && nativeEmitter.function.Closure {
		nativeEmitter.line(
			"return (adamic_value){.%s = %s};",
			member(statement.Value.Type()),
			slotted(statement.Value.Type(), result),
		)
	} else {
		nativeEmitter.line("return %s;", result)
	}
}

// arguments evaluates a call's arguments in order, each fitted to its parameter: a number or undefined
// made number | undefined's two words. An optional parameter the call leaves out gets undefined. This
// is done here, not in lowering, since only here is every function's signature known: lowering may
// meet a call before the function it calls.
func (nativeEmitter *emitter) arguments(call ir.Call) []string {
	function := nativeEmitter.program.Functions[call.Function]
	if len(call.Spread) != 0 {
		return nativeEmitter.spreadArguments(call)
	}
	if function.RestElement != 0 && !call.RestPacked {
		actual := len(call.Arguments)
		if function.Receiver {
			actual--
		}
		fixed := len(function.Parameters) - 1
		tail := []ir.Expression{}
		if len(call.Arguments) > fixed {
			tail = call.Arguments[fixed:]
		}
		rest := ir.ArrayLiteral{
			Element:    function.RestElement,
			Elements:   tail,
			GraphTypes: nativeEmitter.program.RestGraphTypes[ir.FunctionRestArguments(function)],
		}
		copy := call
		copy.Arguments = append([]ir.Expression{}, call.Arguments[:min(fixed, len(call.Arguments))]...)
		for len(copy.Arguments) < fixed {
			copy.Arguments = append(copy.Arguments, ir.Undefined{})
		}
		copy.Arguments = append(copy.Arguments, rest)
		copy.RestPacked = true
		copy.ArgumentCount = ir.NumberConstant{Value: float64(actual)}
		return nativeEmitter.arguments(copy)
	}
	parameters := nativeEmitter.program.Functions[call.Function].Parameters
	arguments := make([]string, 0, len(parameters))
	handed := []string{}
	defer func() { nativeEmitter.handedOver(handed) }()
	for index, argument := range call.Arguments {
		if index >= len(parameters) {
			nativeEmitter.value(argument) // Extra arguments still run, before the call.
			continue
		}
		if nativeEmitter.reuse.callConsumes(nativeEmitter.program, call, index) {
			value := nativeEmitter.handOver(argument)
			handed = append(handed, value)
			arguments = append(arguments, value)
			continue
		}
		value := ""
		if lent, ok := nativeEmitter.lentArgument(call, index); ok {
			value = lent
		} else if nativeEmitter.statementRegion != "" && !nativeEmitter.regions.callEscapes(call, index) {
			// A parameter that flows nowhere: a fresh value handed to it lives in the statement's region.
			value = nativeEmitter.handRegion(argument, "&"+nativeEmitter.statementRegion)
		} else {
			value = nativeEmitter.value(argument)
		}
		if index < len(parameters) && nativeEmitter.program.Locals[parameters[index]].Type.IsMaybe() {
			of := nativeEmitter.program.Locals[parameters[index]].Type
			if _, isUndefined := argument.(ir.Undefined); isUndefined {
				value = zero(of)
			} else if argument.Type() == of.Present() {
				value = maybe(of, value)
			}
		}
		if index < len(parameters) &&
			(nativeEmitter.program.Locals[parameters[index]].Type == ir.Union ||
				nativeEmitter.program.Locals[parameters[index]].Type == ir.Weak) &&
			argument.Type() != nativeEmitter.program.Locals[parameters[index]].Type {
			// A number, a boolean or a reference where a union goes, boxed here, where the signature
			// is known; a reference where a Weak goes, its handle.
			takes := nativeEmitter.program.Locals[parameters[index]].Type
			boxed, fresh := converted(argument.Type(), takes, value)
			if _, null := argument.(ir.Null); null && takes == ir.Union {
				boxed, fresh = "&adamic_null", false
			}
			if fresh {
				boxed = nativeEmitter.own(takes, boxed)
			}
			value = boxed
		}
		if index < len(parameters) {
			arguments = append(arguments, value)
		} else {
			nativeEmitter.line("(void)%s;", value)
		}
	}
	for _, parameter := range parameters[min(len(call.Arguments), len(parameters)):] {
		arguments = append(arguments, absent(nativeEmitter.program.Locals[parameter].Type))
	}
	if function.ArgumentsCount != 0 {
		count := fmt.Sprint(len(call.Arguments))
		if function.Receiver {
			count = fmt.Sprint(len(call.Arguments) - 1)
		}
		if call.ArgumentCount != nil {
			count = nativeEmitter.value(call.ArgumentCount)
		}
		if call.ForwardCount {
			count = nativeEmitter.localName(nativeEmitter.function.ArgumentsCount - 1)
		}
		arguments = append(arguments, count)
	}
	return arguments
}

// callThrough calls a function value: closure, or for a call through an interface (ir.Property's
// Method), the receiver's own function value or its class's method, found before the arguments are
// evaluated, as JavaScript reads object.name first.
func (nativeEmitter *emitter) callThrough(expression ir.CallClosure, closure string, receiver string) string {
	// functionValue is closure, or the function value the receiver's lookup finds in its place.
	functionValue := closure
	method := ""
	exactCount := false
	// What a void call releases of its result: closureArm where it calls closure (or the proven
	// method), methodArm where the object's class's method ran instead.
	closureArm, methodArm := ir.DiscardNothing, ir.DiscardNothing
	if expression.Returns == 0 {
		closureArm = nativeEmitter.program.ClosureDiscard(expression)
		if expression.Bound {
			methodArm = nativeEmitter.program.MethodDiscard(expression)
		}
	}
	if receiver != "" {
		// A narrowed or asserted callee's check is made on what the lookup finds, in its own words,
		// before the arguments run (ir.MethodCallee). A class's proven method is always there.
		property, check, _ := ir.MethodCallee(expression.Closure)
		if function, known := nativeEmitter.exactReceiverMethod(property.Object, property.Name); known {
			// Keep the interface adapter's borrowed-input convention and the same
			// exception and result handling, but call its proven method directly.
			method = nativeEmitter.methodThunk(function)
			exactCount = nativeEmitter.program.PackedCountNeeded(function)
			if expression.Returns == 0 {
				closureArm = nativeEmitter.program.ReturnsDiscard([]int{function})
			}
		} else {
			if expression.Returns == 0 {
				methodArm = nativeEmitter.program.MethodDiscard(expression)
			}
			method = nativeEmitter.temporary()
			if nativeEmitter.program.ClosureConventionNeeded() {
				nativeEmitter.line("adamic_method_entry %s = {0};", method)
			} else {
				nativeEmitter.line("adamic_method %s = NULL;", method)
			}
			if property.View != "" {
				if expression.Optional {
					// Invariant: lowering stops an optional call through a checked view (unemittableCheckedViewRead).
					panic("compiler bug: an optional call through a checked view")
				}
				property.Method = false
				var checked bool
				functionValue, checked = readUnionViewAt(nativeEmitter, property, receiver)
				if !checked {
					// Invariant: lowering's readiness keeps a method's view only where certifiedUntaggedCallableRead
					// holds of its contract, a certified callable or a union of them, which readUnionViewAt reads.
					panic("compiler bug: unavailable callable view read")
				}
				if check != nil {
					nativeEmitter.checkMethodCallee(check, functionValue+" == NULL")
				}
			} else {
				functionValue = nativeEmitter.own(ir.Closure, fmt.Sprintf(
					"adamic_retain(adamic_object_callee(%s, %s, &%s, &%s))",
					receiver,
					cString(property.Name),
					nativeEmitter.cache(),
					method,
				))
				if expression.Optional {
					// The call's ?. tests what the lookup finds, a checked callee's own check (a Defined or a
					// non-null assertion) included, as Node's o.m?.() does.
					return nativeEmitter.optionalCallThrough(
						expression,
						functionValue,
						receiver,
						method,
						closureArm,
						methodArm,
					)
				}
				if check != nil {
					nativeEmitter.checkMethodCallee(
						check,
						fmt.Sprintf("%s == NULL && !(%s)", functionValue, nativeEmitter.methodPresent(method)),
					)
				} else {
					const missing = "compiler bug: a method the checker proved is there is missing"
					nativeEmitter.line(
						"if (%s == NULL && !(%s)) adamic_panic(%s, %d);",
						functionValue,
						nativeEmitter.methodPresent(method),
						cString(missing),
						len(missing),
					)
				}
			}
		}
	} else if expression.Optional {
		// callback?.(...) on a function value that may be undefined (ir.CallClosure's Optional).
		if expression.Bound || expression.Direct > 0 {
			// Invariant: a bound call's target and a sibling's code are always there, so lowering makes neither
			// optional.
			panic("compiler bug: an optional call of a bound target or a sibling's code")
		}
		// closure may be C that reads where the value lives, a global's retained read or a field's, so
		// it's read once, here, and the test and the call both read the copy. The copy borrows: what
		// closure names already holds it for the call. A call lends its callee nothing (borrow.go's value
		// and consumes: a CallClosure isn't a consumer), so a captured cell's read is retained into a
		// temporary the statement owns (emitter_locals.go's read, the cell's adamic_retain), and a global's
		// or an expression-assigned local's too, and an argument that writes the place, a clear() setting
		// cb = undefined, lets go of the place's count, not this one.
		callee := nativeEmitter.temporary()
		nativeEmitter.line("%s %s = %s;", cType(ir.Closure), callee, functionValue)
		return nativeEmitter.optionalCallThrough(expression, callee, receiver, method, closureArm, methodArm)
	}
	return nativeEmitter.calledThrough(expression, functionValue, receiver, method, exactCount, closureArm, methodArm)
}

// optionalCallThrough is an optional call once its callee is read, the one read of it: object.name?.(...)
// once the object's function value or method is looked up, or callback?.(...) on a function value, method
// "" there. It's undefined where there's nothing to call (no field or method by that name, a field holding
// undefined, or a function value that is undefined), with the arguments not evaluated, as JavaScript's
// chain stops there, and otherwise the call of what it found.
func (nativeEmitter *emitter) optionalCallThrough(
	expression ir.CallClosure,
	closure, receiver, method string,
	closureArm, methodArm ir.Discard,
) string {
	text, value, owned := nativeEmitter.asideWith(func() string {
		return nativeEmitter.calledThrough(expression, closure, receiver, method, false, closureArm, methodArm)
	})
	result := "0"
	if expression.Returns != 0 {
		// Undefined: `NULL` for a reference, which zero isn't for a string.
		undefined := "NULL"
		if !expression.Returns.IsReference() {
			undefined = zero(expression.Returns)
		}
		result = nativeEmitter.temporary()
		nativeEmitter.line("%s %s = %s;", cType(expression.Returns), result, undefined)
	}
	if method == "" {
		// A function value alone: there's no method to look for.
		nativeEmitter.line("if (%s != NULL) {", closure)
	} else {
		nativeEmitter.line("if (%s != NULL || %s) {", closure, nativeEmitter.methodPresent(method))
	}
	nativeEmitter.out.WriteString(text)
	nativeEmitter.indent++
	switch {
	case expression.Returns == 0:
	case expression.Returns.IsReference():
		nativeEmitter.line("%s = %s;", result, retained(value))
	default:
		nativeEmitter.line("%s = %s;", result, value)
	}
	for index := len(owned) - 1; index >= 0; index-- {
		nativeEmitter.line("adamic_release(%s);", owned[index])
	}
	nativeEmitter.indent--
	nativeEmitter.line("}")
	if expression.Returns.IsReference() {
		nativeEmitter.owned = append(nativeEmitter.owned, result)
	}
	return result
}

// calledThrough is callThrough once what it calls is found: closure, or through an interface the
// receiver's own function value (closure, `NULL` where its class's method, method, runs instead), or
// the proven method alone (method, called with its count where exactCount says so).
func (nativeEmitter *emitter) calledThrough(
	expression ir.CallClosure,
	closure, receiver, method string,
	exactCount bool,
	closureArm, methodArm ir.Discard,
) string {
	var packed string
	var count string
	// A bare field's call through a checked callable view packs by the view's signature. A narrowed
	// one packs as the plain road did before it took this one (#0bxc4jh), as lowering's spread stop
	// asks only of a bare field.
	if property, ok := expression.Closure.(ir.Property); ok && property.View != "" {
		packed, count = nativeEmitter.checkedCallableArguments(expression, closure)
	} else {
		packed, count = nativeEmitter.closureArguments(expression)
	}
	call := nativeEmitter.packedClosureCall(expression, closure, packed, count)
	if expression.Bound {
		call = fmt.Sprintf(
			"adamic_bound_closure_call(self, %s, %s, %d)",
			packed,
			count,
			nativeEmitter.packedArgumentSize(expression),
		)
	}
	processHost, stdoutHandle := false, false
	walkExpressions(nativeEmitter.program, func(value ir.Expression) {
		if host, ok := value.(ir.ProcessCall); ok {
			processHost = processHost || host.Operation == "performance"
			stdoutHandle = stdoutHandle || host.Operation == "handle"
		}
	})

	if expression.Direct > 0 {
		target := expression.Direct - 1
		extra := ""
		if nativeEmitter.program.PackedCountNeeded(target) {
			extra = ", " + count
		}
		call = fmt.Sprintf("%s(%s, %s%s)", nativeEmitter.functionName(target), closure, packed, extra)
	}
	if receiver != "" {
		if closure == "" {
			if exactCount {
				if closure == "" {
					call = fmt.Sprintf("%s(%s, %s, %s)", method, receiver, packed, count)
				}
			} else if nativeEmitter.program.ClosureConventionNeeded() && closure != "" {
				call = fmt.Sprintf("%s.code(%s, %s)", method, receiver, packed)
			} else {
				call = fmt.Sprintf("%s(%s, %s)", method, receiver, packed)
			}
		} else {
			methodCall := fmt.Sprintf("%s(%s, %s)", method, receiver, packed)
			if nativeEmitter.program.ClosureReceiversNeeded() {
				call = fmt.Sprintf(
					"adamic_closure_receiver_call(%s, %s, %s, %s, %d)",
					closure,
					receiver,
					packed,
					count,
					nativeEmitter.packedArgumentSize(expression),
				)
				if nativeEmitter.program.PackedCountNeededFromCall(expression) {
					methodCall = fmt.Sprintf("adamic_method_call(%s, %s, %s, %s)", method, receiver, packed, count)
				} else if nativeEmitter.program.ClosureConventionNeeded() {
					methodCall = fmt.Sprintf("%s.code(%s, %s)", method, receiver, packed)
				}
			}
			if nativeEmitter.program.ClosureConventionNeeded() {
				if nativeEmitter.program.PackedCountNeededFromCall(expression) {
					methodCall = fmt.Sprintf("adamic_method_call(%s, %s, %s, %s)", method, receiver, packed, count)
				} else {
					methodCall = fmt.Sprintf("%s.code(%s, %s)", method, receiver, packed)
				}
			}
			if stdoutHandle && expression.Direct == 0 && !expression.Bound {
				// stdout's handle's setBlocking throws Illegal invocation called any way but off the
				// handle, as Node's does; this call has its object, so the closure is known by its
				// address and blocks off the handle alone (node_process.c, #0bxc4jh). Only a program
				// that reads the handle has the test, so every other program's C is as it was.
				call = fmt.Sprintf(
					"(adamic_node_stdout_handle_method(%s) ? adamic_node_stdout_handle_call(%s, %s, %s) : %s)",
					closure,
					closure,
					receiver,
					packed,
					call,
				)
			}
			call = fmt.Sprintf("(%s != NULL ? %s : %s)", closure, call, methodCall)
		}
	}

	// Preserve user closures' counted and receiver conventions in mixed programs.
	// Only the five runtime performance closures use padding and void-view cleanup.
	if processHost && closure != "" && expression.Direct == 0 {
		call = fmt.Sprintf(
			"(adamic_node_performance_method(%s) ? adamic_node_performance_invoke(%s, %s, %s, %t) : %s)",
			closure,
			closure,
			packed,
			count,
			expression.Returns == 0,
			call,
		)
	}

	if expression.Returns == 0 && expression.BoundName != "" {
		result := nativeEmitter.temporary()
		nativeEmitter.line("adamic_value %s = %s;", result, call)
		nativeEmitter.line("(void)%s;", result)
		if nativeEmitter.program.ClosureMayThrow(expression) {
			nativeEmitter.checkThrown()
		}
		nativeEmitter.line("if (%s != NULL) {", closure)
		nativeEmitter.line("%s", nativeEmitter.discard(closureArm, closure, result))
		nativeEmitter.line("} else {")
		nativeEmitter.line("%s", nativeEmitter.discard(methodArm, "", result))
		nativeEmitter.line("}")
		return "0"
	}
	if expression.Returns == 0 && !nativeEmitter.discarding(closureArm) && !nativeEmitter.discarding(methodArm) {
		nativeEmitter.line("%s;", call)
		if nativeEmitter.program.ClosureMayThrow(expression) {
			nativeEmitter.checkThrown()
		}
		return "0"
	}
	if expression.Returns == 0 {
		// A void call's result is released, never read: its function value may hold one that
		// returns a value, a reference owned as every closure's result is. A throw gives back a zero
		// value and leaves before the release.
		result := nativeEmitter.temporary()
		nativeEmitter.line("adamic_value %s = %s;", result, call)
		nativeEmitter.closureThrown()
		if receiver == "" || closure == "" {
			// A function value, or the proven method alone.
			nativeEmitter.line("%s", nativeEmitter.discard(closureArm, closure, result))
			return "0"
		}
		// Whichever arm ran: closure is `NULL` where the class's method did.
		if nativeEmitter.discarding(closureArm) {
			nativeEmitter.line("if (%s != NULL) {", closure)
			nativeEmitter.line("\t%s", nativeEmitter.discard(closureArm, closure, result))
			if nativeEmitter.discarding(methodArm) {
				nativeEmitter.line("} else {")
				nativeEmitter.line("\t%s", nativeEmitter.discard(methodArm, "", result))
			}
			nativeEmitter.line("}")
		} else {
			nativeEmitter.line("if (%s == NULL) {", closure)
			nativeEmitter.line("\t%s", nativeEmitter.discard(methodArm, "", result))
			nativeEmitter.line("}")
		}
		return "0"
	}
	result := nativeEmitter.temporary()
	nativeEmitter.line("adamic_value %s = %s;", result, call)
	// A throw gives back a zero value, nothing to let go.
	if nativeEmitter.program.ClosureMayThrow(expression) {
		nativeEmitter.checkThrown()
	}
	if expression.Returns == ir.Union {
		return nativeEmitter.callableUnionResult(result, closure, method)
	}
	if expression.Returns.IsReference() {
		// A closure's result comes back owned.
		return nativeEmitter.own(expression.Returns, fmt.Sprintf("(%s)%s.reference", cType(expression.Returns), result))
	}
	return nativeEmitter.snapshot(
		expression.Returns,
		unslotted(expression.Returns, result+"."+member(expression.Returns)),
	)
}

// checkMethodCallee makes check, the one ir.MethodCallee found around a method callee, where absent, a
// C condition, says the lookup found nothing: a Defined's TypeError or panic (checkDefinedWhen), or a
// non-null assertion's panic in its own words, as coalesce (emitter_branches.go) makes it.
func (nativeEmitter *emitter) checkMethodCallee(check ir.Expression, absent string) {
	switch check := check.(type) {
	case ir.Defined:
		nativeEmitter.checkDefinedWhen(absent, check.Message)
	case ir.Coalesce:
		text, message, _ := nativeEmitter.aside(check.Panic)
		nativeEmitter.line("if (%s) {", absent)
		nativeEmitter.out.WriteString(text)
		nativeEmitter.line("\tadamic_panic((%s)->bytes, (%s)->length);", message, message)
		nativeEmitter.line("}")
	default:
		// Invariant: ir.MethodCallee hands back a check only as a Defined or a Coalesce, and its callers pass none it
		// gave as nil.
		panic(fmt.Sprintf("compiler bug: a method callee checked by %T", check))
	}
}

// discarding reports whether a void call has something of its result to let go of (discard).
func (nativeEmitter *emitter) discarding(discard ir.Discard) bool {
	return discard == ir.DiscardReference ||
		discard == ir.DiscardFlagged && nativeEmitter.closureDiscards ||
		discard == ir.DiscardMixed
}

// discard is the C that lets go of result, what a void call gave back, as ir.Discard says: released,
// never read. closure is the function value called, whose own discard field says where the call's
// targets are Unknown or disagree. ADAMIC_CLOSURE_DISCARDS is off only where no such call is made or
// no closure made returns a reference, so such a call's result then holds nothing.
func (nativeEmitter *emitter) discard(discard ir.Discard, closure, result string) string {
	switch discard {
	case ir.DiscardReference:
		return fmt.Sprintf("adamic_release(%s.reference);", result)
	case ir.DiscardFlagged:
		if nativeEmitter.closureDiscards {
			return fmt.Sprintf("adamic_closure_discard(%s, %s);", closure, result)
		}
	case ir.DiscardMixed:
		// Invariant: lowering says not yet to such a call (voidDiscards), so it never reaches the emitter.
		panic("native: a void call whose targets disagree on releasing their result")
	}
	return ""
}

// closureDiscard stores in a closure just made how a void call that can't know its function lets go
// of its result: by the made function's Returns, whose adamic_value member the type alone fixes.
// adamic_closure_new stores nothing to let go; a canonical closure takes its discard as it's made.
func (nativeEmitter *emitter) closureDiscard(closure string, function int) {
	if discard := nativeEmitter.discardOf(function); nativeEmitter.closureDiscards && discard != "adamic_discard_none" {
		nativeEmitter.line("%s->discard = %s;", closure, discard)
	}
}

// discardOf is the adamic_discard a closure of function is made with.
func (nativeEmitter *emitter) discardOf(function int) string {
	if nativeEmitter.program.Functions[function].Returns.IsReference() {
		return "adamic_discard_reference"
	}
	return "adamic_discard_none"
}

func (nativeEmitter *emitter) methodPresent(method string) string {
	if nativeEmitter.program.ClosureConventionNeeded() {
		return "(" + method + ".counted ? " + method + ".counted_code != NULL : " + method + ".code != NULL)"
	}
	return method + " != NULL"
}
