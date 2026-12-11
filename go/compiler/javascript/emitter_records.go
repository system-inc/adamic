package javascript

import (
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
)

// The checked runtime messages are synchronized with the record C interface.
//
// A record and a fixed object are both plain objects here, so every record the backend makes is marked in
// adamicRecords, as native's shape marks it: a record literal (recordLiteral) and an entries record (an
// ObjectLiteral with Record), the two IR nodes that make one natively (emit_records.go, entries_records.go). A
// checked narrow to a fixed object refuses a marked object, and one to a record requires the mark
// (adamicPlaceholderNarrow), so a dictionary under a declared fixed-object key stops here as natively (#6c4swvt).
// The mark is the record's value kind too, "reference", "number" or "boolean", the adamic_field_kind native's shape
// keeps from the record's making (recordValueKind), so a dictionary view's test that a record holds references
// (adamicDictionaryView, ir.Narrow's ReferencesMessage) answers here as natively for every record a program makes.
const recordRuntime = `
const adamicRecords = new WeakMap();
const adamicRecord = (record, kind) => (adamicRecords.set(record, kind), record);
const adamicDictionaryView = (value, recordMessage, referencesMessage) => {
 if (Array.isArray(value) && !adamicTupleObjects.has(value)) return value;
 adamicPlaceholderNarrow(value, 14, recordMessage);
 return adamicRecords.get(value) === "reference" ? value : panic(referencesMessage);
};
const adamicRecordGet = (record, key) => {
 if (Object.hasOwn(record, key)) return record[key];
 if (Object.hasOwn(Object.prototype, key)) panic("record member '" + key + "' is missing; records hold own keys only");
 return undefined;
};
const adamicRecordHas = (key, record) => {
 if (Object.hasOwn(record, key)) return true;
 if (Object.hasOwn(Object.prototype, key)) panic("record member '" + key + "' is missing; records hold own keys only");
 return false;
};
const adamicRecordSet = (record, key, value) => {
 if (key === '__proto__') panic('NotYet: record assignment to __proto__ requires the Object.prototype setter; use an own data property');
 record[key] = value;
 return value;
};
`

func (javascriptEmitter *emitter) recordCall(call ir.RecordCall) string {
	arguments := javascriptEmitter.values(call.Arguments)
	switch call.Method {
	case "get":
		if call.Returns == ir.Union {
			if call.OwnOnly {
				return "((r,k) => Array.isArray(r) ? adamicDynamicGet(r,k) : (Object.hasOwn(r,k) " +
					"? r[k] : undefined))(" +
					arguments +
					")"
			}
			return "((r,k) => Array.isArray(r) ? adamicDynamicGet(r,k) : adamicRecordGet(r,k))(" + arguments + ")"
		}
		if call.OwnOnly {
			return "((r,k) => Object.hasOwn(r,k) ? r[k] : undefined)(" + arguments + ")"
		}
		return "adamicRecordGet(" + arguments + ")"
	case "has":
		return "adamicRecordHas(" + arguments + ")"
	case "set":
		return "adamicRecordSet(" + arguments + ")"
	case "delete":
		return "((r, k) => delete r[k])(" + arguments + ")"
	case "defineHidden":
		// Node throws the redefinition's TypeError itself, so the call is always true here, and the
		// caller's throw on false never runs.
		return "((r, k, v) => (Object.defineProperty(r, k, {enumerable: false, writable: false, value: v}), true))(" +
			arguments +
			")"
	case "entries":
		return "Object.entries(" + arguments + ").map(adamicTuple)"
	case "hasOwn", "keys", "values":
		return "Object." + call.Method + "(" + arguments + ")"
	case "forInKeys":
		// A for...in's own-key list, which native may share between loops; here each loop has its own.
		return "Object.keys(" + arguments + ")"
	}
	// Invariant: lowering makes an ir.RecordCall only with one of the methods above.
	panic("javascript: unknown record operation")
}
func (javascriptEmitter *emitter) recordLiteral(literal ir.RecordLiteral) string {
	// Computed data properties preserve __proto__ and key/value evaluation order.
	parts := []string{}
	if literal.Spread != nil {
		parts = append(parts, "..."+javascriptEmitter.value(literal.Spread))
	}
	for _, entry := range literal.Entries {
		parts = append(parts, "["+javascriptEmitter.value(entry.Key)+"]: "+javascriptEmitter.value(entry.Value))
	}
	return "adamicRecord({" + strings.Join(parts, ", ") + "}, " + quote(recordValueKind(literal.Element)) + ")"
}

// recordValueKind is the kind adamicRecords marks a record literal of element with, as native's recordValueKind
// (emit_records.go) names the adamic_field_kind its record is made with: references for any reference element, a
// graph record's included, booleans for a boolean and a boolean | undefined, whose packed byte reads as one, and
// numbers for the rest, number | undefined's packed double among them.
func recordValueKind(element ir.Type) string {
	if element.IsReference() {
		return "reference"
	}
	if element == ir.Boolean || element == ir.MaybeBoolean {
		return "boolean"
	}
	return "number"
}
