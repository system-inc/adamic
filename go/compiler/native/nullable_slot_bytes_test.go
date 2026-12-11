package native

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Absent storage has no evaluated value, even if a producer attaches a nullish
// contract. Its byte describes the layout without inspecting that missing value.
func TestAbsentNullableFieldMetadata(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name     string
		field    ir.Field
		byteText string
	}{
		{"null", ir.Field{Value: ir.ObjectLiteral{}, Nullish: ir.NullRepresentation}, "4"},
		{"undefined", ir.Field{Value: ir.ObjectLiteral{}, Nullish: ir.UndefinedRepresentation}, "4"},
		{
			"uninitialized_union",
			ir.Field{Value: ir.Undefined{Of: ir.Union}, Nullish: ir.NullRepresentation, Uninitialized: true},
			"10",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			field := testCase.field
			field.Name, field.Absent = "target", true
			program := &ir.Program{Source: "absent nullable field", Main: []ir.Statement{
				ir.Evaluate{Value: ir.ObjectLiteral{Fields: []ir.Field{field}}},
			}}
			code := C(program)
			if !strings.Contains(code, ")[0] = "+testCase.byteText+";") {
				test.Fatalf("absent storage must keep its plain representation byte %s", testCase.byteText)
			}
			if strings.Contains(code, "adamic_object_new(") {
				test.Fatal("the absent field's value was evaluated")
			}
			binary := filepath.Join(test.TempDir(), "absent")
			if buildError := Build(code, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
				test.Fatal(buildError)
			}
			if output, combinedOutputError := exec.CommandContext(
				test.Context(),
				binary,
			).CombinedOutput(); combinedOutputError != nil || len(output) != 0 {
				test.Fatalf("reserved field: %v, output %q", combinedOutputError, output)
			}
		})
	}
}
