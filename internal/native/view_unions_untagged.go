package native

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/internal/ir"
)

// This named adapter is a shared-dispatch handoff. It uses already evaluated
// objects and shared slot metadata; field reads retain their original guards.
func (nativeEmitter *emitter) viewUntaggedObjectUnion(property ir.Property, object string) {
	if property.ViewType == "" && property.ViewContract > 0 {
		property.ViewType = nativeEmitter.program.ViewContracts[property.ViewContract-1].Name
	}

	name, count := nativeEmitter.viewUntaggedContracts()
	nativeEmitter.line(
		"(void)adamic_view_untagged_plain_select((const adamic_object *)%s, %s, %d, %d, %s, %s);",
		object,
		name,
		count,
		property.ViewContract,
		cString(property.View),
		cString(property.ViewType),
	)
}

// staticViewWrite stops a write through a view a class constructor may stand for, when object is one
// (ir.Program's StaticsAdmittedReceiver): such a view reads a class's statics and never writes them.
// It runs after the receiver and the value are evaluated, before the write, as the JavaScript
// backend's staticViewWrite does.
func (nativeEmitter *emitter) staticViewWrite(statement ir.SetProperty, object string) {
	if !nativeEmitter.program.StaticsAdmittedReceiver(statement.ViewReceiverTypeID) {
		return
	}
	nativeEmitter.declarations = append(nativeEmitter.declarations, "#include \"view_unions_untagged.h\"")
	nativeEmitter.line("adamic_view_static_write((const adamic_object *)%s, %s);", object, cString(statement.Name))
}

// staticViewRead stops value, a checked read's object, when it's a class constructor its object contract
// doesn't admit (ir.Program's ObjectReadContract): a class constructor is an object here, so the read's
// own kind test passes one, where the JavaScript backend's adamicViewField finds a function. Admitted, it
// is the object read when every required field is a data static on its chain and no optional one is a
// name the runtime's walk refuses, as plain_matches admits one.
func (nativeEmitter *emitter) staticViewRead(property ir.Property, value string) {
	contract, checked := nativeEmitter.program.ObjectReadContract(property)
	if !checked {
		return
	}
	required, optional := []string{}, []string{}
	for _, field := range contract.Fields {
		if field.Optional {
			optional = append(optional, cString(field.Name))
		} else {
			required = append(required, cString(field.Name))
		}
	}
	if !contract.StaticsAdmitted {
		required, optional = nil, nil
	}
	expected := property.ViewType
	if expected == "" {
		expected = "object"
	}
	nativeEmitter.declarations = append(nativeEmitter.declarations, "#include \"view_unions_untagged.h\"")
	nativeEmitter.line(
		"adamic_view_static_read((const adamic_object *)%s, %t, %s, %d, %s, %d, %s, %s);",
		value,
		contract.StaticsAdmitted,
		staticViewNames(required),
		len(required),
		staticViewNames(optional),
		len(optional),
		cString(property.View),
		cString(expected),
	)
}

// staticViewNames is adamic_view_static_read's array of quoted field names, NULL when there's none.
func staticViewNames(names []string) string {
	if len(names) == 0 {
		return "NULL"
	}
	return "(const char *const[]){" + strings.Join(names, ", ") + "}"
}

func (nativeEmitter *emitter) viewUntaggedContracts() (string, int) {
	if len(nativeEmitter.program.ViewContracts) == 0 {
		return "NULL", 0
	}
	nativeEmitter.declarations = append(nativeEmitter.declarations, "#include \"view_callables_contract.h\"")
	key := fmt.Sprintf("%#v", nativeEmitter.program.ViewContracts)
	for _, producer := range nativeEmitter.unionCallableProducers() {
		key += "/" + nativeEmitter.functionName(producer.Function) + "/" + producer.Signature
	}
	name, exists := nativeEmitter.sharedDeclaration("adamic_view_union", key)
	if exists {
		return name, len(nativeEmitter.program.ViewContracts)
	}
	var declarations strings.Builder
	declarations.WriteString("#include \"view_unions_untagged.h\"\n")
	producers := name + "_producers"
	producerRows := []string{}
	producerRegistry := nativeEmitter.unionCallableProducers()
	for _, producer := range producerRegistry {
		producerRows = append(
			producerRows,
			nativeEmitter.viewCallableProducerRow(producer.Function, producer.Signature),
		)
	}
	if len(producerRows) == 0 {
		producers = "NULL"
	} else {
		fmt.Fprintf(
			&declarations,
			"static const adamic_view_untagged_callable_producer %s[] = {%s};\n",
			producers,
			strings.Join(producerRows, ","),
		)
	}
	rows := []string{}
	for index, contract := range nativeEmitter.program.ViewContracts {
		prefix := fmt.Sprintf("%s_%d", name, index)
		allowed, fields, members := "NULL", "NULL", "NULL"
		if len(contract.Allowed) != 0 {
			literals := []string{}
			for _, literal := range contract.Allowed {
				kind, payload := "adamic_view_union_number", ".number = "+
					strconv.FormatFloat(literal.Number, 'g', -1, 64)
				if literal.Of == ir.Boolean {
					kind = "adamic_view_union_boolean"
					payload = fmt.Sprintf(".boolean = %t", literal.Boolean)
				}
				if literal.Of == ir.String {
					kind = "adamic_view_union_string"
					text := prefix + "_text_" + strconv.Itoa(len(literals))
					fmt.Fprintf(
						&declarations,
						"static adamic_string %s = ADAMIC_STRING(%s);\n",
						text,
						cString(literal.String),
					)
					payload = ".reference = &" + text
				}
				literals = append(literals, fmt.Sprintf("{.kind=%s,.literal=true,.value={%s}}", kind, payload))
			}
			allowed = prefix + "_allowed"
			fmt.Fprintf(
				&declarations,
				"static const adamic_view_union_member %s[] = {%s};\n",
				allowed,
				strings.Join(literals, ","),
			)
		}
		if len(contract.Fields) != 0 {
			values := []string{}
			for _, field := range contract.Fields {
				values = append(values, fmt.Sprintf("{%s,%d,%t}", cString(field.Name), field.Contract, field.Optional))
			}
			fields = prefix + "_fields"
			fmt.Fprintf(
				&declarations,
				"static const adamic_view_untagged_field %s[] = {%s};\n",
				fields,
				strings.Join(values, ","),
			)
		}
		if len(contract.Members) != 0 {
			values := []string{}
			for _, id := range contract.Members {
				values = append(values, strconv.Itoa(int(id)))
			}
			members = prefix + "_members"
			fmt.Fprintf(&declarations, "static const size_t %s[] = {%s};\n", members, strings.Join(values, ","))
		}
		kind := contract.Kind
		if contract.Nominal != "" || contract.Unsupported != "" && contract.Unsupported != "untagged object union" {
			kind = ir.ViewUnknown
		}
		callable := "NULL"
		if kind == ir.ViewCallable {
			callable = nativeEmitter.unionCallableExpected(ir.Property{ViewContract: ir.ViewContractID(index + 1)})
		}
		contractProducers, contractProducerCount := producers, len(producerRows)
		if contract.ProducerCertified {
			allowedProducers := []string{}
			for _, producer := range producerRegistry {
				for _, function := range contract.Functions {
					if producer.Function == function {
						allowedProducers = append(
							allowedProducers,
							nativeEmitter.viewCallableProducerRow(function, producer.Signature),
						)
						break
					}
				}
			}
			contractProducers, contractProducerCount = "NULL", len(allowedProducers)
			if len(allowedProducers) > 0 {
				contractProducers = prefix + "_producers"
				fmt.Fprintf(
					&declarations,
					"static const adamic_view_untagged_callable_producer %s[] = {%s};\n",
					contractProducers,
					strings.Join(allowedProducers, ","),
				)
			}
		}
		rows = append(rows, fmt.Sprintf(
			"{%d,%d,%t,%s,%d,%s,%d,%s,%d,%d,%s,%s,%d,%t,%d,%t}",
			kind,
			contract.Of,
			contract.Undefined,
			allowed,
			len(contract.Allowed),
			fields,
			len(contract.Fields),
			members,
			len(contract.Members),
			contract.Element,
			callable,
			contractProducers,
			contractProducerCount,
			contract.FixedTuple,
			len(contract.Tuple),
			contract.StaticsAdmitted,
		))
	}
	fmt.Fprintf(
		&declarations,
		"static const adamic_view_untagged_contract %s[] = {%s};\n",
		name,
		strings.Join(rows, ","),
	)
	if !exists {
		nativeEmitter.declarations = append(nativeEmitter.declarations, declarations.String())
	}
	return name, len(rows)
}

// Select field-based membership when no common literal discriminant exists.
func untaggedObjectUnion(contracts []ir.ViewContract, contract ir.ViewContract) bool {
	return len(contract.Members) != 0 && !ir.ViewUnionHasDiscriminant(contracts, contract)
}

func (nativeEmitter *emitter) untaggedCallableUnionExpected(property ir.Property, recorded, fallback string) string {
	id := property.ViewContract
	if id <= 0 || int(id) > len(nativeEmitter.program.ViewContracts) {
		return fallback
	}
	root := nativeEmitter.program.ViewContracts[id-1]
	if root.Kind != ir.ViewUnion || root.Of != ir.Closure || len(root.Members) == 0 {
		return fallback
	}
	choices := []string{}
	first := "NULL"
	for _, child := range root.Members {
		contract := nativeEmitter.program.ViewContracts[child-1]
		if contract.Kind != ir.ViewCallable || contract.Result == 0 {
			continue
		}
		parameters := make([]ir.Type, len(contract.Parameters))
		masks := make([]uint16, len(parameters)+1)
		result := nativeEmitter.program.ViewContracts[contract.Result-1].Of
		if result == 0 {
			continue
		}
		known := true
		for index, parameter := range contract.Parameters {
			parameters[index] = nativeEmitter.program.ViewContracts[parameter-1].Of
			masks[index] = nativeEmitter.program.ViewContracts[parameter-1].RepresentationMask
			known = known && parameters[index] != 0
		}
		if !known {
			continue
		}
		expected := nativeEmitter.unionCallableSignature(parameters, result, root.Name, masks)
		if first == "NULL" {
			first = expected
		}
		choices = append(choices, "adamic_view_callable_signatures_match("+recorded+", "+expected+") ? "+expected+" : ")
	}
	return "(" + strings.Join(choices, "") + first + ")"
}

func (nativeEmitter *emitter) certifyUntaggedCallableRecorded(property ir.Property, value, recorded, expected string) {
	id := property.ViewContract
	if id <= 0 || int(id) > len(nativeEmitter.program.ViewContracts) {
		return
	}
	root := nativeEmitter.program.ViewContracts[id-1]
	if root.Kind != ir.ViewUnion || root.Of != ir.Closure {
		return
	}
	tests := []string{}
	certified := false
	for _, member := range root.Members {
		contract := nativeEmitter.program.ViewContracts[member-1]
		certified = certified || contract.ProducerCertified
		for _, function := range contract.Functions {
			// Match the producer registry before comparing code identities.
			if !nativeEmitter.program.Functions[function].Closure ||
				nativeEmitter.program.Functions[function].Receiver {
				continue
			}
			tests = append(tests, nativeEmitter.unionClosureCodeIdentity(value, function))
		}
	}
	if !certified {
		return
	}
	allowed := "false"
	if len(tests) > 0 {
		allowed = "(" + strings.Join(tests, " || ") + ")"
	}
	nativeEmitter.line(
		"if (%s != NULL && adamic_view_callable_signatures_match(%s, %s) && !%s) %s = NULL;",
		recorded,
		recorded,
		expected,
		allowed,
		recorded,
	)
}

func (nativeEmitter *emitter) viewCallableProducerRow(index int, signature string) string {
	if nativeEmitter.program.ClosureConventionNeeded() && nativeEmitter.program.PackedCountNeeded(index) {
		return fmt.Sprintf(
			"{.counted = true, .counted_code = %s, .signature = %s}",
			nativeEmitter.functionName(index),
			signature,
		)
	}
	return fmt.Sprintf("{.code = %s, .signature = %s}", nativeEmitter.functionName(index), signature)
}
