package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// The four ruled Error writes bind the exact fixture bytes to the shared stop and lifting task.
func TestRuntimeNotYetJsonErrorRows(test *testing.T) {
	test.Parallel()
	root := filepath.Join("..", "..", "..")
	// Reads: go/tests/admission/runtime-notyet-stops.json
	list, readRuntimeNotYetStopsError := readRuntimeNotYetStops(
		filepath.Join(root, "go/tests/admission/runtime-notyet-stops.json"),
	)
	if readRuntimeNotYetStopsError != nil {
		test.Fatal(readRuntimeNotYetStopsError)
	}
	for _, name := range []string{"direct", "view", "logical", "message_absent"} {
		path := "go/tests/oracle/testdata/json_errors/" + name + ".a"
		source, readError := os.ReadFile(filepath.Join(root, path))
		if readError != nil {
			test.Fatal(readError)
		}
		got, ok := list.Stops[contentHash(source)]
		want := runtimeNotYetStop{
			Path:        path,
			RulingTask:  "#z4a9p9e",
			LiftingTask: "#ejcaz75",
			Stderr:      "adamic: panic: " + ir.JsonErrorWriteStop + "\n",
		}
		if !ok || got != want {
			test.Errorf("%s: got %+v, listed %v; want %+v", name, got, ok, want)
		}
	}
}
