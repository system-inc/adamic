package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// recordLiteral makes the older record form, an ObjectLiteral with Record. One adoptGraphObject would
// adopt is made a graph member, as dictionaryLiteral's planned record is (#1vb0x5s); a Program-region
// record keeps its own road and joins no graph region. graphAdoptionBoundary refuses this form in a
// graph program today, so only a change lifting that refusal makes one.
func (nativeEmitter *emitter) recordLiteral(literal ir.ObjectLiteral) string {
	made := fmt.Sprintf("adamic_record_new_capacity(adamic_field_reference, %d)", len(literal.Fields))
	if nativeEmitter.graphObject(literal) {
		made = "adamic_record_new_graph(adamic_field_reference)"
	}
	object := nativeEmitter.own(ir.Object, made)
	nativeEmitter.programObject(object, literal.ProgramRegion)
	for _, field := range literal.Fields {
		value := nativeEmitter.value(field.Value)
		key := nativeEmitter.recordKey(field.Name)
		nativeEmitter.line(
			"adamic_record_define(%s, %s, (adamic_value){.reference = %s});",
			object,
			key,
			nativeEmitter.kept(value),
		)
	}
	return object
}

func (nativeEmitter *emitter) recordKey(name string) string {
	key := nativeEmitter.temporary()
	nativeEmitter.declarations = append(
		nativeEmitter.declarations,
		fmt.Sprintf("static adamic_string %s = ADAMIC_STRING(%s);", key, cString(name)),
	)
	return "&" + key
}

func (nativeEmitter *emitter) recordWrite(statement ir.SetProperty) {
	object := nativeEmitter.value(statement.Object)
	value := nativeEmitter.value(statement.Value)
	nativeEmitter.line(
		"if (%s == NULL) adamic_panic(\"record write on undefined\", sizeof \"record write on undefined\" - 1);",
		object,
	)
	nativeEmitter.line("adamic_object_check_data_write(%s, %s);", object, cString(statement.Name))
	if nativeEmitter.program.FrozenWriteMayThrow(statement) {
		nativeEmitter.checkThrown()
	}
	key := nativeEmitter.recordKey(statement.Name)
	nativeEmitter.recordSet(
		object,
		key,
		fmt.Sprintf("(adamic_value){.reference = %s}", nativeEmitter.kept(value)),
		key,
		nativeEmitter.program.RecordWriteMayThrow(statement),
	)
}

// hasRecordStorage is whether any object literal is a record, read from the emitter's one walk of the
// program (prepareObjectMetadata).
func (nativeEmitter *emitter) hasRecordStorage() bool {
	nativeEmitter.prepareObjectMetadata()
	return nativeEmitter.objectMetadata.records
}
