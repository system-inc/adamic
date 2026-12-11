package native

import (
	"fmt"
	"os"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// The checked-in C header is generated from the same constant the JavaScript runtime uses.
func TestJsonErrorStopHeaderIsCurrent(test *testing.T) {
	test.Parallel()
	want := fmt.Sprintf(
		"// json_error_stop.h: the Error write stop from ir.JSONErrorWriteStop.\n// TestJsonErrorStopHeaderIsCurrent holds this generated spelling to its source.\n#ifndef ADAMIC_JSON_ERROR_STOP_H\n#define ADAMIC_JSON_ERROR_STOP_H\n\n#define ADAMIC_JSON_ERROR_WRITE_STOP %s\n\n#endif\n",
		cString(ir.JsonErrorWriteStop),
	)
	got, readError := os.ReadFile("../native_runtime/c/json_error_stop.h")
	if readError != nil || string(got) != want {
		test.Fatalf("Error stop header differs from ir.JSONErrorWriteStop: %v", readError)
	}
}
