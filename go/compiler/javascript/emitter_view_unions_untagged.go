package javascript

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Named handoff to shared union dispatch. The wrapper evaluates its operand once
// and every later field read still uses the shared readiness/type checks.
func (javascriptEmitter *emitter) viewUntaggedObjectUnion(property ir.Property, value string) string {
	if property.ViewType == "" && property.ViewContract > 0 {
		property.ViewType = javascriptEmitter.program.ViewContracts[property.ViewContract-1].Name
	}

	encoded, encodeError := json.Marshal(javascriptEmitter.program.ViewContracts)
	if encodeError != nil {
		// Invariant: a view contract holds strings, integers, booleans and literal numbers, which a literal type
		// spells only finite, so it always encodes as JSON.
		panic(encodeError)
	}
	return fmt.Sprintf(
		"((adamicUntaggedValue) => { %s; adamicUntaggedPlainSelect(adamicUntaggedValue, %s, %d, %s, %s); return adamicUntaggedValue; })(%s)",
		unionCallableShapeRuntime+
			viewUntaggedPlainRuntime+
			"; const adamicUntaggedCallableRecorded=(value)=>"+
			javascriptEmitter.unionCallableRecorded("value"),
		string(encoded),
		property.ViewContract,
		quote(property.View),
		quote(property.ViewType),
		value,
	)
}

func (javascriptEmitter *emitter) untaggedCallableUnionExpected(
	property ir.Property,
	recorded, fallback string,
) string {
	id := property.ViewContract
	if id <= 0 || int(id) > len(javascriptEmitter.program.ViewContracts) {
		return fallback
	}
	root := javascriptEmitter.program.ViewContracts[id-1]
	if root.Kind != ir.ViewUnion || root.Of != ir.Closure || len(root.Members) == 0 {
		return fallback
	}
	choices := []string{}
	for _, child := range root.Members {
		contract := javascriptEmitter.program.ViewContracts[child-1]
		if contract.Kind != ir.ViewCallable || contract.Result == 0 {
			continue
		}
		parameters := make([]ir.Type, len(contract.Parameters))
		masks := make([]uint16, len(parameters)+1)
		known := true
		for index, parameter := range contract.Parameters {
			parameters[index] = javascriptEmitter.program.ViewContracts[parameter-1].Of
			masks[index] = javascriptEmitter.program.ViewContracts[parameter-1].RepresentationMask
			known = known && parameters[index] != 0
		}
		result := javascriptEmitter.program.ViewContracts[contract.Result-1].Of
		if !known || result == 0 {
			continue
		}
		choices = append(choices, unionCallableSignature(parameters, result, root.Name, masks))
	}
	return "((recorded)=>{const choices=[" +
		strings.Join(choices, ",") +
		"];return choices.find(expected=>adamicViewCallableSignaturesMatch(recorded,expected)) || choices[0];})(" +
		recorded +
		")"
}

func (javascriptEmitter *emitter) untaggedCallableRecorded(property ir.Property, recorded, expected string) string {
	id := property.ViewContract
	if id <= 0 || int(id) > len(javascriptEmitter.program.ViewContracts) {
		return recorded
	}
	root := javascriptEmitter.program.ViewContracts[id-1]
	if root.Kind != ir.ViewUnion || root.Of != ir.Closure {
		return recorded
	}
	functions := []int{}
	certified := false
	for _, member := range root.Members {
		contract := javascriptEmitter.program.ViewContracts[member-1]
		certified = certified || contract.ProducerCertified
		functions = append(functions, contract.Functions...)
	}
	if !certified {
		return recorded
	}
	encoded, encodeError := json.Marshal(functions)
	if encodeError != nil {
		// Invariant: a list of integers always encodes as JSON.
		panic(encodeError)
	}
	return "((recorded)=>!adamicViewCallableSignaturesMatch(recorded," +
		expected +
		") || " +
		string(encoded) +
		".includes(recorded?.function) ? recorded : undefined)(" +
		recorded +
		")"
}
