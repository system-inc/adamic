// Functions and declarations moved unchanged from emit.go.
package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"regexp"
	"strconv"
)

// cName is a C name alone, which a C expression can repeat without evaluating anything twice.
var cName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// spreadWithValuesInert reports whether every operation in every field value of a SpreadWith literal is
// ir.Inert, so that none can run program code that writes the source before the call reads it. A body of
// statements inside a value isn't walked, so one counts as not inert.
func spreadWithValuesInert(literal ir.ObjectLiteral) bool {
	inert := true
	for _, field := range literal.Fields {
		walkStatement(field.Value, func(expression ir.Expression) {
			inert = inert && ir.Inert(expression)
		}, func([]ir.Statement) {
			inert = false
		})
	}
	return inert
}

// Metadata queries share one walk. Lowering is complete before an emitter is made,
// and emission does not change the expressions or field contracts these facts use.
// A new emitter recomputes them even when a caller edits and re-emits the same IR.
type objectMetadataNeeds struct {
	dynamic    bool
	fieldTypes bool

	// keyed is whether the program reads by a run-time key (keyedClassDeclarations).
	keyed bool

	// records is whether any object literal is a record (hasRecordStorage), construction whether any
	// object literal has an absent field or a spread that may be undefined, or any array literal metadata
	// (constructionNeeded), and readiness the names some property read carries a readiness or a view for
	// (fieldReadinessNeeded).
	// writeProperty asks all three for every property write, and each was its own walk of the whole
	// program, so emission cost writes × program (#67w3g0x's scout-link round 5: the CPU grew 3.49× with
	// writes held at 324 as the program grew 3.47×). Read here, each is the one walk's.
	records      bool
	construction bool
	readiness    map[string]bool
}

// Preserve null/undefined semantic tags before a checked read normalizes the
// physical slot. Uninitialized boxed slots retain their original layout tag.
func fieldRepresentation(value ir.Expression) int {
	switch value.(type) {
	case ir.Null:
		return int(ir.NullRepresentation)
	case ir.Undefined:
		if value.Type().IsReference() {
			return int(ir.UndefinedRepresentation)
		}
	default:
		// Every other value is stored in its own type's representation.
	}
	return int(value.Type())
}

// slotRepresentation reads an already evaluated pointer. Only nullable bare
// references need a branch; literal tags and all other writes keep their text.
func slotRepresentation(representation int, nullish ir.Type, value string) string {
	if nullish != 0 &&
		representation != int(ir.NullRepresentation) &&
		representation != int(ir.UndefinedRepresentation) {
		return fmt.Sprintf("(%s == NULL ? %d : %d)", value, nullish, representation)
	}
	return strconv.Itoa(representation)
}

func fieldInitialRepresentation(field ir.Field, value string) string {
	if field.Uninitialized && field.Value.Type() == ir.Union {
		return strconv.Itoa(int(ir.Union))
	}
	if field.Absent {
		// Reserved storage has no evaluated value to test for a null pointer.
		return strconv.Itoa(fieldRepresentation(field.Value))
	}
	return slotRepresentation(fieldRepresentation(field.Value), field.Nullish, value)
}

// Optional scalars and implementation words use the numeric slot representation.
func fieldStorageKind(of ir.Type) string {
	if of.IsReference() {
		return "adamic_field_reference"
	}
	if of == ir.Boolean {
		return "adamic_field_boolean"
	}
	return "adamic_field_number"
}
