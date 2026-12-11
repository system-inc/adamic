package javascript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// The actual constructor supplies both the prototype and the inherited name.
// A later assignment must create an enumerable own name, as Node does.
func TestNamedErrorConstructorsKeepTheirPrototypes(test *testing.T) {
	test.Parallel()
	for _, class := range []string{"TypeError", "RangeError", "ReferenceError", "SyntaxError"} {
		test.Run(class, func(test *testing.T) {
			test.Parallel()
			emitter := emitter{program: &ir.Program{Strings: []string{"x", class}}}
			made := emitter.valueRaw(
				ir.MakeError{Message: ir.StringConstant{Index: 0}, Name: ir.StringConstant{Index: 1}},
			)
			source := fmt.Sprintf(
				"const error = %s;\nconsole.log(error instanceof %s);\nconsole.log(Object.hasOwn(error, 'name'));\nconsole.log(JSON.stringify(error));\nerror.name = 'Changed';\nconsole.log(JSON.stringify(error));\n",
				made,
				class,
			)
			runViewNode(test, source, "true\nfalse\n{}\n{\"name\":\"Changed\"}\n", "", 0)
		})
	}
}

// Lowering only produces four constant names. A new producer must extend the
// constructor contract explicitly, rather than silently making name enumerable.
func TestNamedErrorRejectsAnUnprovenConstructor(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		label string
		name  ir.Expression
		text  string
	}{
		{"runtime", ir.Read{Local: 0, Of: ir.String}, "TypeError"},
		{"custom", ir.StringConstant{Index: 1}, "CustomError"},
		{"eval", ir.StringConstant{Index: 1}, "EvalError"},
		{"uri", ir.StringConstant{Index: 1}, "URIError"},
	} {
		test.Run(probe.label, func(test *testing.T) {
			test.Parallel()
			defer func() {
				failure := recover()
				if failure == nil || !strings.HasPrefix(fmt.Sprint(failure), "compiler bug: ") {
					test.Fatalf("want a compiler bug for an unproven constructor, got %v", failure)
				}
			}()
			emitter := emitter{program: &ir.Program{Strings: []string{"x", probe.text}}}
			emitter.valueRaw(ir.MakeError{Message: ir.StringConstant{Index: 0}, Name: probe.name})
		})
	}
}
