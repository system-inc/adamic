package native

import (
	"fmt"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func (nativeEmitter *emitter) makeClosure(expression ir.MakeClosure, bound bool, graphTypes []int) string {
	target := nativeEmitter.program.Functions[expression.Function]
	environment := target.Environment
	if !bound && target.NestedParent > 0 {
		identity := nativeEmitter.program.Functions[target.NestedParent-1].FrameIdentity
		if identity > 0 {
			cells := make([]string, 0, len(environment))
			for _, local := range environment {
				cells = append(cells, nativeEmitter.cellReference(local))
			}
			constructor := "adamic_closure_canonical"
			if nativeEmitter.program.PackedCountNeeded(expression.Function) {
				constructor = "adamic_counted_closure_canonical"
			}
			if target.GraphClosure {
				constructor += "_graph"
			}
			discard := ""
			if nativeEmitter.closureDiscards {
				// Stored once, where the closure is made, not on each return of the cached one.
				discard = ", " + nativeEmitter.discardOf(expression.Function)
			}
			closure := nativeEmitter.own(ir.Closure, fmt.Sprintf(
				"%s(%s, %s, %d, (adamic_cell *const[]){%s}%s)",
				constructor,
				nativeEmitter.cellReference(identity-1),
				nativeEmitter.functionName(expression.Function),
				len(environment),
				strings.Join(cells, ", "),
				discard,
			))
			nativeEmitter.line("%s->source_length = %d;", closure, target.SourceLength)
			return closure
		}
	}
	constructor := "adamic_closure_new"
	if bound {
		constructor = "adamic_bound_closure_new"
	}
	if nativeEmitter.program.PackedCountNeeded(expression.Function) {
		constructor = "adamic_counted_closure_new"
		if bound {
			constructor = "adamic_counted_bound_closure_new"
		}
	}
	closure := nativeEmitter.own(
		ir.Closure,
		fmt.Sprintf("%s(%s, %d)", constructor, nativeEmitter.functionName(expression.Function), len(environment)),
	)
	nativeEmitter.line("%s->source_length = %d;", closure, target.SourceLength)
	if nativeEmitter.program.Functions[expression.Function].Receiver {
		nativeEmitter.line("%s->receiver = true;", closure)
	}
	nativeEmitter.closureDiscard(closure, expression.Function)
	nativeEmitter.adoptGraph(
		closure,
		fmt.Sprintf(
			"sizeof *%s + %d * sizeof(adamic_cell *)",
			closure,
			len(environment),
		),
		(target.GraphClosure || nativeEmitter.graphTypes(graphTypes)) &&
			!expression.ProgramRegion &&
			!target.ProgramRegion,
	)
	nativeEmitter.adoptProgram(
		closure,
		fmt.Sprintf("sizeof *%s + %d * sizeof %s->cells[0]", closure, len(environment), closure),
		expression.ProgramRegion || target.ProgramRegion,
	)
	for index, local := range environment {
		nativeEmitter.line(
			"%s->cells[%d] = %s;",
			closure,
			index,
			nativeEmitter.heldReferenceIn(closure, nativeEmitter.cellReference(local)),
		)
	}
	return closure
}

// Lookup precedes every fixed argument. The own closure is held independently
// of the object, so replacing its field cannot retarget an existing binding.
func (nativeEmitter *emitter) boundMethod(expression ir.BoundMethod) string {
	object := nativeEmitter.snapshot(ir.Object, nativeEmitter.value(expression.Object))
	method := nativeEmitter.temporary()
	if nativeEmitter.program.ClosureConventionNeeded() {
		nativeEmitter.line("adamic_method_entry %s = {0};", method)
	} else {
		nativeEmitter.line("adamic_method_entry %s = NULL;", method)
	}
	target := nativeEmitter.own(ir.Closure, fmt.Sprintf(
		"adamic_retain(adamic_object_callee(%s, %s, &%s, &%s))",
		object,
		cString(expression.Name),
		nativeEmitter.cache(),
		method,
	))
	if expression.Optional {
		// A nullable union distinguishes null from undefined with the shared sentinel.
		nativeEmitter.line(
			"if ((adamic_heap *)%s == &adamic_null) { adamic_release(%s); %s = NULL; }",
			target,
			target,
			target,
		)
	}
	makeValue := func() string {
		arguments := []string{target, object}
		for _, fixed := range expression.Fixed {
			arguments = append(arguments, nativeEmitter.value(fixed))
		}
		result := nativeEmitter.own(
			ir.Closure,
			fmt.Sprintf("%s(%s)", nativeEmitter.functionName(expression.Factory), strings.Join(arguments, ", ")),
		)
		nativeEmitter.line(
			"if (%s != NULL) %s->source_length = %s->source_length > %d ? %s->source_length - %d : 0;",
			target,
			result,
			target,
			len(expression.Fixed),
			target,
			len(expression.Fixed),
		)
		if nativeEmitter.program.ClosureConventionNeeded() {
			nativeEmitter.line("%s->bound_method_storage.counted = %s.counted;", result, method)
			nativeEmitter.line("if (%s.counted) {", method)
			nativeEmitter.line("%s->bound_method_storage.counted_code = %s.counted_code;", result, method)
			nativeEmitter.line("} else {")
			nativeEmitter.line("%s->bound_method_storage.code = %s.code;", result, method)
			nativeEmitter.line("}")
		} else {
			nativeEmitter.line("%s->bound_method_storage.counted = false;", result)
			nativeEmitter.line("%s->bound_method_storage.code = %s;", result, method)
		}
		return result
	}
	if !expression.Optional {
		// A non-optional bind of a method the receiver doesn't hold, such as a spread's copy seen as a type
		// declaring one, found nothing: no closure and no method code. It throws here, before any fixed
		// argument runs, what Node throws reading bind off undefined, a TypeError a catch takes (#8vptg16),
		// rather than leave the bound closure a null code pointer to call (#1k4z29h). Lowering and the flow
		// graph count it as a throw (ir.BoundMethod's Throws).
		nativeEmitter.checkDefinedWhen(
			fmt.Sprintf("%s == NULL && !(%s)", target, nativeEmitter.methodPresent(method)),
			bindAbsentMessage,
		)
		return makeValue()
	}
	text, value, owned := nativeEmitter.asideWith(makeValue)
	result := nativeEmitter.temporary()
	nativeEmitter.line("adamic_closure *%s = NULL;", result)
	present := nativeEmitter.methodPresent(method)
	nativeEmitter.line("if (%s != NULL || %s) {", target, present)
	nativeEmitter.out.WriteString(text)
	nativeEmitter.line("%s = %s;", result, retained(value))
	for index := len(owned) - 1; index >= 0; index-- {
		nativeEmitter.line("adamic_release(%s);", owned[index])
	}
	nativeEmitter.line("}")
	nativeEmitter.owned = append(nativeEmitter.owned, result)
	return result
}
