package javascript

import (
	"os/exec"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// The collator stand-in is Node's collator in shape (#zjndrx5 head 1-4, Runtime's ruling at 16:11Z): no
// own property, so Object.keys, getOwnPropertyNames and hasOwn see nothing, compare is a prototype
// getter, so 'compare' in it is true and a write throws a TypeError in a module's strict mode, and a
// call of compare stops in ir's words. Each line is what Node's own collator answers, the last aside.
// Mutant: compare made an own data property in the constructor, so keys and hasOwn see it and the
// write goes through.
func TestIntlCollatorStandInHasNoOwnProperty(test *testing.T) {
	test.Parallel()
	if _, lookPathError := exec.LookPath("node"); lookPathError != nil {
		test.Skipf("missing Node: %v", lookPathError)
	}
	source := "const panic = message => { console.log('panic: ' + message); };\n" + intlCollatorRuntime() +
		"const collator = adamicIntlCollator(undefined);\n" +
		"console.log(JSON.stringify(Object.keys(collator)));\n" +
		"console.log(Object.getOwnPropertyNames(collator).length);\n" +
		"console.log(Object.hasOwn(collator, 'compare'));\n" +
		"console.log('compare' in collator);\n" +
		"try { collator.compare = () => 0; console.log('wrote'); } catch (error) { console.log(error instanceof " +
		"TypeError ? 'TypeError' : 'other'); }\n" +
		"collator.compare(collator, 'a', 'b');\n"
	result, combinedOutputError := exec.Command("node", "--input-type=module", "-e", source).CombinedOutput()
	want := "[]\n0\nfalse\ntrue\nTypeError\npanic: " + ir.IntlCollatorCompareStop + "\n"
	if combinedOutputError != nil || string(result) != want {
		test.Fatalf("got %v\n%s\nwant\n%s", combinedOutputError, result, want)
	}
}
