package native

import (
	"fmt"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func (nativeEmitter *emitter) nodeFsFile(call ir.NodeFsFile) string {
	if call.Operation == "set_timeout" || call.Operation == "clear_timeout" {
		return nativeEmitter.nodeTimer(call)
	}
	arguments := make([]string, len(call.Arguments))
	for index, argument := range call.Arguments {
		arguments[index] = nativeEmitter.value(argument)
	}
	code := fmt.Sprintf("adamic_fs_file_%s(%s)", call.Operation, strings.Join(arguments, ", "))
	if call.Operation == "date_iso_string" {
		code = "adamic_date_to_iso_string(adamic_fs_file_date_time(" + arguments[0] + "))"
	}
	if call.Operation == "host_watch_file" {
		if call.Arguments[2].Type() == ir.MaybeNumber {
			arguments[2] = nativeEmitter.snapshot(ir.Number, "adamic_fs_file_watch_interval("+arguments[2]+")")
			// An undefined interval throws before the poller retains its listener.
			nativeEmitter.checkThrown()
		}
		code = "adamic_fs_file_watch(" + strings.Join(arguments, ", ") + ")"
	}
	if call.Operation == "host_unwatch_file" {
		callback := "NULL"
		if len(arguments) == 2 {
			callback = arguments[1]
		}
		code = "adamic_fs_file_unwatch(" + arguments[0] + ", " + callback + ")"
	}
	if call.Operation == "host_join" {
		array := "NULL"
		if len(arguments) != 0 {
			array = "(adamic_string *const[]){" + strings.Join(arguments, ", ") + "}"
		}
		code = fmt.Sprintf("adamic_fs_file_host_join(%d, %s)", len(arguments), array)
	}
	if call.Operation == "host_stdout_columns" {
		const unavailable = `#ifdef ADAMIC_TARGET_WASI
#error "wasi preview1 reports no terminal size"
#endif`
		if !slices.Contains(nativeEmitter.declarations, unavailable) {
			nativeEmitter.declarations = append(nativeEmitter.declarations, unavailable)
		}
		code = "adamic_host_stdout_columns()"
	}
	if call.Operation == "host_stdout_is_tty" {
		code = "adamic_host_stdout_is_tty()"
	}
	if call.Operation == "host_stdout_write" {
		code = "(adamic_write_raw(adamic_stdout, " + arguments[0] + "), 0.0)"
		// A Uint8Array's bytes go out as they are, never as text (#vndytkn). The array is borrowed for the
		// call: an owned temporary (a call's result) is the statement's, released after it (own,
		// emitter_ownership.go), and the write copies every byte out before it returns.
		if call.Arguments[0].Type() == ir.Uint8Array {
			code = "(adamic_write_bytes(adamic_stdout, " + arguments[0] + "), 0.0)"
		}
	}
	if call.Operation == "host_env_set" {
		nativeEmitter.line("adamic_host_environment_set(%s, %s);", arguments[0], arguments[1])
		code = "adamic_retain(" + arguments[1] + ")"
	}
	if call.Operation == "host_env_delete" {
		code = "adamic_host_environment_delete(" + arguments[0] + ")"
	}
	if call.Operation == "host_env" {
		code = nativeEmitter.nodeEnvironmentRead(arguments[0])
	}
	if call.Operation == "host_realpath" {
		code = nativeEmitter.snapshot(ir.String, fmt.Sprintf("adamic_host_realpath(%s)", arguments[0]))
		nativeEmitter.line("if (%s == NULL) { adamic_fs_file_realpath_error(%s); }", code, arguments[0])
	}
	result := ""
	if call.Of.IsReference() {
		result = nativeEmitter.own(call.Of, code)
	} else {
		result = nativeEmitter.snapshot(call.Of, code)
	}
	if call.MayThrow() {
		nativeEmitter.checkThrown()
	}
	return result
}

// nodeTimer is setTimeout and clearTimeout called from source, on the timer provider (timers.h).
// setTimeout's extra arguments are handed over as the slots a call through its callback would
// pack, each with whether it's a reference, which the provider retains and copies until the
// timeout fires or is cleared, and its thunk calls the callback with them. clearTimeout hands the
// runtime a reference as the heap value it is, which the runtime tells a Timeout by its shape. A union
// is a reference (unknown and NodeJS.Timeout | boolean are), a Timeout in it the object itself. Every
// other representation, a number, a boolean or a maybe of one, can't hold a Timeout, and goes as `NULL`.
func (nativeEmitter *emitter) nodeTimer(call ir.NodeFsFile) string {
	if include := "#include \"timers.h\""; !slices.Contains(nativeEmitter.declarations, include) {
		nativeEmitter.declarations = append(nativeEmitter.declarations, include)
	}
	if call.Operation == "clear_timeout" {
		value := nativeEmitter.value(call.Arguments[0])
		handle := "NULL"
		if call.Arguments[0].Type().IsReference() {
			handle = "(const adamic_heap *)" + value
		} else {
			nativeEmitter.line("(void)%s;", value)
		}
		return nativeEmitter.snapshot(ir.Number, "adamic_node_clear_timeout("+handle+")")
	}
	callback := nativeEmitter.value(call.Arguments[0])
	delay := nativeEmitter.value(call.Arguments[1])
	slots, references := []string{}, []string{}
	for _, argument := range call.Arguments[2:] {
		slots = append(
			slots,
			fmt.Sprintf("{.%s = %s}", member(argument.Type()), slotted(argument.Type(), nativeEmitter.value(argument))),
		)
		references = append(references, fmt.Sprint(argument.Type().IsReference()))
	}
	arguments, mask := "NULL", "NULL"
	if len(slots) != 0 {
		arguments = "(const adamic_value[]){" + strings.Join(slots, ", ") + "}"
		mask = "(const bool[]){" + strings.Join(references, ", ") + "}"
	}
	return nativeEmitter.own(ir.Object, fmt.Sprintf(
		"adamic_node_set_timeout(%s, %s, %s, %d, %s, %s)",
		callback,
		nativeEmitter.timerInvoke(call),
		delay,
		len(slots),
		arguments,
		mask,
	))
}

// timerInvoke is the thunk the provider calls a timeout's callback through: the arguments it holds
// packed by the program's layout for the callback's function type, as a call through the function
// value packs them, padding the optional slots past them, and the result let go as a void call's
// is. A throw leaves adamic_thrown set for the provider's uncaught path, with nothing to let go.
func (nativeEmitter *emitter) timerInvoke(call ir.NodeFsFile) string {
	through := ir.CallClosure{Closure: call.Arguments[0], FunctionType: call.CallbackType}
	count := len(call.Arguments) - 2
	slots := []string{}
	for index := range count {
		slots = append(slots, fmt.Sprintf("arguments[%d]", index))
	}
	adapter := emitter{
		program:         nativeEmitter.program,
		reuse:           nativeEmitter.reuse,
		indent:          1,
		scopes:          [][]string{{}},
		closureDiscards: nativeEmitter.closureDiscards,
	}
	// The count is the call site's own, known here, and a callback that takes none reads no argument.
	adapter.line("(void)argc;")
	adapter.line("(void)arguments;")
	packed := adapter.closureSlots(through, slots, nil, "", fmt.Sprint(count))
	invoked := adapter.packedClosureCall(through, "callback", packed, fmt.Sprint(count))
	if discard := nativeEmitter.program.ClosureDiscard(through); adapter.discarding(discard) {
		adapter.line("adamic_value result = %s;", invoked)
		adapter.line("if (adamic_thrown == NULL) {")
		adapter.line("\t%s", adapter.discard(discard, "callback", "result"))
		adapter.line("}")
	} else {
		adapter.line("(void)%s;", invoked)
	}
	// What packing the call made, a rest tail for a target that collects one above all (setTimeout's
	// own value, #995spev), is the thunk's, let go of once the call is done.
	adapter.end()
	adapter.releaseScopes(0)
	name, exists := nativeEmitter.sharedDeclaration("adamic_timer_invoke", adapter.out.String())
	if !exists {
		nativeEmitter.declarations = append(nativeEmitter.declarations, "static void "+
			name+
			"(adamic_closure *callback, size_t argc, const adamic_value *arguments) {\n"+
			adapter.out.String()+
			"}")
	}
	return name
}
