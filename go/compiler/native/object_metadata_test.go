package native

import (
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Re-emission must observe edited IR, while checked fields alone must not enable
// reflection's different shape keys and registration declarations.
func TestObjectMetadataCacheIsPerEmission(test *testing.T) {
	test.Parallel()
	program := &ir.Program{Source: "metadata", Main: []ir.Statement{
		ir.Evaluate{Value: ir.ObjectLiteral{Fields: []ir.Field{
			{Name: "value", Value: ir.NumberConstant{Value: 1}},
		}}},
	}}
	plain := C(program)
	program.CheckedFields = map[string]bool{"value": true}
	checked := C(program)
	if checked == plain || !strings.Contains(checked, "adamic_object_field_types(") {
		test.Fatal("new emission reused metadata from before the field contract was added")
	}
	if strings.Contains(checked, "adamic_register_shape_types(") {
		test.Fatal("field-type query was used as the dynamic-property cache key")
	}
	program.CheckedFields = nil
	if again := C(program); again != plain {
		test.Fatal("new emission reused metadata after the field contract was removed")
	}
}
