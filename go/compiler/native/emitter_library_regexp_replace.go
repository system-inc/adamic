package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
)

func regexReplacementKind(of ir.Type) int {
	switch of {
	case 0:
		return 0
	case ir.String:
		return 1
	case ir.Number:
		return 2
	case ir.Object:
		return 3
	case ir.Union:
		return 4
	case ir.Boolean:
		return 5
	}
	// Invariant: lowering refuses a replace callback returning other than nothing, a string, a number, a boolean,
	// a union or null (lower/library_regexp_replace.go), the six kinds above.
	panic("unsupported regex replacement ABI")
}

func (nativeEmitter *emitter) regexReplacement(call ir.RegExpCall) string {
	input := nativeEmitter.value(call.Value)
	regex := nativeEmitter.value(call.Arguments[0])
	callback := nativeEmitter.value(call.Arguments[1])
	kinds := []string{}
	for _, kind := range call.Replacement.Kinds {
		kinds = append(kinds, fmt.Sprint(kind))
	}
	schema := "NULL"
	if len(kinds) > 0 {
		schema = "(const unsigned char[]){" + strings.Join(kinds, ",") + "}"
	}
	rest := 0
	if call.Replacement.Rest != 0 {
		rest = call.Replacement.RestKind
	}
	groupChecks := []string{}
	for _, group := range call.Replacement.Groups {
		groupChecks = append(
			groupChecks,
			fmt.Sprintf("{%d,%t,%s,%t}", group.Argument, group.Rest, cString(group.Name), group.Optional),
		)
	}
	groups := "NULL"
	if len(groupChecks) > 0 {
		groups = "(const adamic_regex_replacement_group[]){" + strings.Join(groupChecks, ",") + "}"
	}
	restSlot := 0
	if call.Replacement.Rest != 0 {
		restSlot = nativeEmitter.program.RestArgumentSlots[ir.RestArguments{
			Start:   len(call.Replacement.Parameters),
			Element: call.Replacement.Rest,
		}]
	}
	result := nativeEmitter.temporary()
	nativeEmitter.line(
		"adamic_string *%s = adamic_regex_replace_callback(%s, %s, %s, %t, %s, %d, %d, %d, %s, %d, %d);",
		result,
		input,
		regex,
		callback,
		call.Method == "replaceAll",
		schema,
		len(kinds),
		rest,
		regexReplacementKind(call.Replacement.Returns),
		groups,
		len(groupChecks),
		restSlot,
	)
	// The callback's throw, replaceAll's TypeError for a RegExp without the g flag, and a result past
	// V8's longest return no string: the pending word is tested before there's one to own. A replace
	// can always be too long, so it's always tested (ir.StringLengthMayThrow).
	nativeEmitter.checkThrown()
	return nativeEmitter.own(ir.String, result)
}
