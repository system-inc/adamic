package native

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Foreign payload slots stay private to the bridge under main's object layout.
func TestForeignObjectLifetime(test *testing.T) {
	test.Parallel()
	const source = `#include "adamic.h"
#include <assert.h>
static int pointer, releases;
static void dropped(void *value) { assert(value == &pointer); releases++; }
static const adamic_foreign_kind kind = {"test", dropped};
int main(void) {
 adamic_object *object = adamic_foreign_new(&pointer, &kind);
 assert(object->shape->count == 0 && object->class == NULL);
 assert(object->frozen && !object->tuple);
 assert(adamic_foreign_pointer(object) == &pointer);
 adamic_array *keys = adamic_object_keys(object);
 assert(keys->length == 0);
 adamic_release(keys);
 adamic_retain(object);
 adamic_release(object);
 assert(releases == 0);
 adamic_release(object);
 assert(releases == 1);
 assert(adamic_foreign_pointer(NULL) == NULL);
 return 0;
}
`
	binary := filepath.Join(test.TempDir(), "foreign")
	if buildError := Build(source, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	if output, combinedOutputError := exec.Command(binary).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("foreign lifetime: %v\n%s", combinedOutputError, output)
	}
}

// Equal fallback bodies still describe different native argument conversions.
func TestForeignFunctionNamesIncludeNativeAbi(test *testing.T) {
	test.Parallel()
	program := &ir.Program{Functions: []ir.Function{
		{Name: "apple_value", Foreign: &ir.Foreign{
			Kind:      ir.InstanceMessage,
			Selector:  "value:",
			Arguments: []ir.ForeignArgument{{Type: ir.NativeType{Kind: ir.NativeInteger}}},
		}},
		{Name: "apple_value", Foreign: &ir.Foreign{
			Kind:      ir.InstanceMessage,
			Selector:  "value:",
			Arguments: []ir.ForeignArgument{{Type: ir.NativeType{Kind: ir.NativeDouble}}},
		}},
	}}
	emitter := &emitter{program: program}
	if emitter.functionName(0) == emitter.functionName(1) {
		test.Fatal("different native argument conversions share a stable function name")
	}
}
