package native

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func TestAsyncUnexpectedExceptionStops(test *testing.T) {
	test.Parallel()
	emitter := emitter{function: &ir.Function{Name: "proved_safe"}, asyncSlots: map[int]int{}}
	emitter.checkThrown()
	source := "#include \"adamic.h\"\nint main(void) { adamic_thrown = (adamic_object *)1;\n" +
		emitter.out.String() +
		"return 0; }\n"
	binary := filepath.Join(test.TempDir(), "unexpected-exception")
	if buildError := Build(source, binary, native_runtime.Options{}); buildError != nil {
		test.Fatal(buildError)
	}
	output, combinedOutputError := exec.Command(binary).CombinedOutput()
	exit, ok := combinedOutputError.(*exec.ExitError)
	if !ok ||
		exit.ExitCode() != 70 ||
		!strings.Contains(string(output), "proved_safe: exception where the flow graph proved none") {
		test.Fatalf("want named exit 70, got %v: %s", combinedOutputError, output)
	}
}

func TestAsyncUnhandledNonReferenceReasonStops(test *testing.T) {
	test.Parallel()
	source := `#include "async.h"
int main(int argc, char **argv) {
    adamic_start(argc, argv);
    adamic_async_promise *promise = adamic_async_new();
    adamic_async_settle(promise, (adamic_value){.number = 1}, false, true);
    adamic_release(promise);
    adamic_async_run();
    return 0;
}
`
	binary := filepath.Join(test.TempDir(), "non-reference-rejection")
	if buildError := Build(source, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	output, combinedOutputError := exec.Command(binary).CombinedOutput()
	exit, ok := combinedOutputError.(*exec.ExitError)
	want := "adamic: panic: compiler bug: an unhandled rejection whose reason is not a reference\n"
	if !ok || exit.ExitCode() != 70 || string(output) != want {
		test.Fatalf("want named exit 70, got %v: %s", combinedOutputError, output)
	}
}
