package native

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Direct own-property queries on Error remain NotYet in lowering. Probe the runtime
// directly to distinguish the inherited empty message from an explicitly supplied empty one.
func TestErrorUndefinedMessageHasNoOwnProperty(test *testing.T) {
	test.Parallel()
	const source = `#include "adamic.h"
#include "view_representations.h"
#include <stdio.h>
static adamic_string empty = ADAMIC_STRING("");
static adamic_string text = ADAMIC_STRING("m");
static adamic_string key = ADAMIC_STRING("message");
int main(void) {
    adamic_string *messages[] = {NULL, &empty, &text, NULL};
    adamic_slot_cache cache = {0};
    adamic_slot_cache optional_cache = {0};
    for (size_t i = 0; i < 4; i++) {
        adamic_object *error = adamic_error_new(messages[i]);
        adamic_string *message = adamic_object_field(error, "message", &cache)->reference;
        printf("[%.*s] %s %s\n", (int)message->length, message->bytes,
            adamic_object_has(error, &key) ? "true" : "false",
            adamic_object_has_own(error, &key) ? "true" : "false");
        adamic_value *optional = adamic_object_optional_field(error, "message", &optional_cache);
        if (optional == NULL || optional->reference != message) return 1;
        adamic_value checked = adamic_object_view(error, "message", &cache, adamic_rep_string, "string", "error.message");
        if (checked.reference != message) return 2;
        // All messages here are immortal literals, including the runtime fallback.
        if (adamic_string_units(message) != message->length) { adamic_release(error); return 3; }
        adamic_share(message);
        if (message->heap.references != 0 || message->heap.slab != 0 || message->units != 0 || message->index != ADAMIC_LITERAL_INDEX) { adamic_release(error); return 4; }
        adamic_release(error);
    }
    return 0;
}
`
	const oracle = `for (const error of [new Error(), new Error(''), new Error('m'), new Error(undefined)]) console.log('[' + error.message + '] ' + error.hasOwnProperty('message') + ' ' + Object.hasOwn(error, 'message'));`
	want := runWithInput(test, "", "node", "--eval", oracle)
	if want != "[] false false\n[] true true\n[m] true true\n[] false false\n" {
		test.Fatalf("Node changed: %q", want)
	}
	binary := filepath.Join(test.TempDir(), "error-message")
	if buildError := Build(source, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	if got := runWithInput(test, "", binary); got != want {
		test.Fatalf("native %q; Node %q", got, want)
	}
}
