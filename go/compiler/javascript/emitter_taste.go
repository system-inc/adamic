package javascript

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
)

func (javascriptEmitter *emitter) logicalAssignment(expression ir.LogicalAssignment) string {
	var target string
	var right string
	switch write := expression.Write.(type) {
	case ir.Assign:
		target, right = javascriptEmitter.variable(write.Local), javascriptEmitter.value(write.Value)
	case ir.SetProperty:
		if expression.Key == nil &&
			javascriptEmitter.program.CheckedField(write.ViewReceiverTypeId, write.Name) &&
			!write.Define &&
			!write.Uninitialized {
			return javascriptEmitter.viewedLogicalAssignment(expression, write)
		}
		if javascriptEmitter.program.StaticsAdmittedReceiver(write.ViewReceiverTypeId) {
			return javascriptEmitter.guardedLogicalAssignment(expression, write)
		}
		target, right = javascriptEmitter.value(write.Object), javascriptEmitter.value(write.Value)
		if expression.Key != nil {
			target += "[" + javascriptEmitter.value(expression.Key) + "]"
		} else {
			target += "[" + quote(write.Name) + "]"
		}
	case ir.SetIndex:
		target, right = javascriptEmitter.value(write.Array)+
			"["+
			javascriptEmitter.value(write.Index)+
			"]", javascriptEmitter.value(write.Value)
	default:
		// Invariant: lowering makes a logical assignment's write only as an Assign, a SetProperty or a SetIndex.
		panic(fmt.Sprintf("javascript: no logical assignment for %T", expression.Write))
	}
	result := "(" + target + " " + expression.Operator + " " + right + ")"
	if write, ok := expression.Write.(ir.Assign); ok && write.Checked {
		result = fmt.Sprintf(
			"(%s ? %s : adamicUnready(%s))",
			readyName(write.Local),
			result,
			quote(javascriptEmitter.program.Locals[write.Local].Name),
		)
	}
	return result
}

// viewedLogicalAssignment reads and writes the field through a checked view, as a plain read and = through
// it do: the receiver once, then the checked read, and the right side and the checked write only when
// the operator takes the write.
func (javascriptEmitter *emitter) viewedLogicalAssignment(
	expression ir.LogicalAssignment,
	write ir.SetProperty,
) string {
	read, isProperty := expression.Read.(ir.Property)
	if !isProperty || read.View == "" {
		// Invariant: lowering pairs a write through a checked view with its read through the same view, a Property.
		panic("compiler bug: a logical assignment through a checked view without its checked read")
	}
	receiver, current, value := javascriptEmitter.temporary(), javascriptEmitter.temporary(),
		javascriptEmitter.temporary()
	kept := map[string]string{
		"&&=": "!" + current,
		"||=": current,
		"??=": current + " !== null && " + current + " !== undefined",
	}[expression.Operator]
	return fmt.Sprintf(
		"((%s) => { const %s = %s; if (%s) return %s; const %s = %s; %s; return %s; })(%s)",
		receiver,
		current,
		javascriptEmitter.checkedViewFieldAt(read, receiver),
		kept,
		current,
		value,
		javascriptEmitter.value(write.Value),
		javascriptEmitter.checkedViewWrite(write, receiver, value),
		value,
		javascriptEmitter.value(write.Object),
	)
}

// guardedLogicalAssignment is a plain logical assignment through a view a class constructor may stand for,
// in native's order: the receiver and key once, the read, and only when the operator takes the write, the
// right side, the guard (staticViewWrite), then the write.
func (javascriptEmitter *emitter) guardedLogicalAssignment(
	expression ir.LogicalAssignment,
	write ir.SetProperty,
) string {
	receiver, key, current, value := javascriptEmitter.temporary(), javascriptEmitter.temporary(),
		javascriptEmitter.temporary(), javascriptEmitter.temporary()
	name := quote(write.Name)
	if expression.Key != nil {
		name = javascriptEmitter.value(expression.Key)
	}
	kept := map[string]string{
		"&&=": "!" + current,
		"||=": current,
		"??=": current + " !== null && " + current + " !== undefined",
	}[expression.Operator]
	assign := func(object, value string) string { return object + "[" + key + "] = " + value }
	return fmt.Sprintf(
		"((%s, %s) => { const %s = %s[%s]; if (%s) return %s; const %s = %s; %s; return %s; })(%s, %s)",
		receiver,
		key,
		current,
		receiver,
		key,
		kept,
		current,
		value,
		javascriptEmitter.value(write.Value),
		javascriptEmitter.staticViewWrite(write, receiver, value, assign),
		value,
		javascriptEmitter.value(write.Object),
		name,
	)
}

func (javascriptEmitter *emitter) effects(expression ir.Effects) string {
	savedOut, savedOptions := javascriptEmitter.out, javascriptEmitter.options
	javascriptEmitter.out = strings.Builder{}
	// Internal statements have no independent graph points: the enclosing expression is the point.
	javascriptEmitter.options.Mark = nil
	javascriptEmitter.statements(expression.Body)
	javascriptEmitter.line("return %s;", javascriptEmitter.value(expression.Result))
	text := javascriptEmitter.out.String()
	javascriptEmitter.out, javascriptEmitter.options = savedOut, savedOptions
	return "(() => {\n" + text + "})()"
}
