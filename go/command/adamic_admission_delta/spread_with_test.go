package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A SpreadWith literal's source not stored as a plain object or a class instance stops in a keyless form of its own
// (Adamic on #k7g6f9h, Nov 26, under #7fg2fp3's form, lifted by #n0744ek), said whole, and it reads under #k7g6f9h
// alone. Mutant: its line dropped from runtimeNotYetKeyless, and the ruled message is refused.
func TestRuntimeNotYetSpreadWithSourceForm(test *testing.T) {
	test.Parallel()
	source, stop, list := runtimeNotYetFixture(test)
	path := filepath.Join(test.TempDir(), "stops.json")
	read := func(stderr, ruling string) error {
		keyless := stop
		keyless.Stderr, keyless.RulingTask, keyless.LiftingTask = stderr, ruling, "#n0744ek"
		writeRuntimeNotYetList(test, path, runtimeNotYetStopList{
			Comment: list.Comment,
			Stops:   map[string]runtimeNotYetStop{contentHash(source): keyless},
		})
		_, readRuntimeNotYetStopsError := readRuntimeNotYetStops(path)
		return readRuntimeNotYetStopsError
	}
	ruled := "adamic: panic: " + ir.SpreadWithSourceStop + "\n"
	if readError := read(ruled, "#k7g6f9h"); readError != nil {
		test.Errorf("the ruled message refused: %v", readError)
	}
	for name, stderr := range map[string]string{
		"the first words":     "adamic: panic: a spread of a value stored as an array or a host value into an object literal isn't built yet (#k7g6f9h)\n",
		"a key read after it": "adamic: panic: " + ir.SpreadWithSourceStop + " (reading '0')\n",
		"no newline":          "adamic: panic: " + ir.SpreadWithSourceStop,
		"no panic prefix":     ir.SpreadWithSourceStop + "\n",
	} {
		if readError := read(stderr, "#k7g6f9h"); readError == nil {
			test.Errorf("%s accepted: %q", name, stderr)
		}
	}
	if readError := read(ruled, "#0sps03r"); readError == nil {
		test.Error("the message under another ruling accepted")
	}
}

// The run-time stop's reach as measured (Adamic's word on #k7g6f9h, Nov 26): one road meets it today, a tuple held
// in a union with a plain object type, backstop_tuple.ts, whose row binds its exact bytes to the form, its ruling
// and its lifting task. A function stops at compile time (checkLibrarySpreads), so backstop_closure.ts holds no row,
// and this test says so. The check's own domain is wider (anything not stored as a plain object or an accessor-free
// class instance): a change that opens another run-time road adds its witness here and its row in the same head.
func TestRuntimeNotYetSpreadWithSourceRows(test *testing.T) {
	test.Parallel()
	root := filepath.Join("..", "..", "..")
	// Reads: go/tests/admission/runtime-notyet-stops.json
	list, readRuntimeNotYetStopsError := readRuntimeNotYetStops(
		filepath.Join(root, "go/tests/admission/runtime-notyet-stops.json"),
	)
	if readRuntimeNotYetStopsError != nil {
		test.Fatal(readRuntimeNotYetStopsError)
	}
	for _, name := range []string{"backstop_tuple"} {
		path := "go/tests/oracle/testdata/spread_with/" + name + ".ts"
		source, readError := os.ReadFile(filepath.Join(root, path))
		if readError != nil {
			test.Fatal(readError)
		}
		got, ok := list.Stops[contentHash(source)]
		want := runtimeNotYetStop{
			Path:        path,
			RulingTask:  "#k7g6f9h",
			LiftingTask: "#n0744ek",
			Stderr:      "adamic: panic: " + ir.SpreadWithSourceStop + "\n",
		}
		if !ok || got != want {
			test.Errorf("%s: got %+v, listed %v; want %+v", name, got, ok, want)
		}
	}
	closure, readError := os.ReadFile(filepath.Join(root, "go/tests/oracle/testdata/spread_with/backstop_closure.ts"))
	if readError != nil {
		test.Fatal(readError)
	}
	if got, ok := list.Stops[contentHash(closure)]; ok {
		test.Errorf(
			"backstop_closure is listed as a run-time stop (%+v), but checkLibrarySpreads refuses it at compile time",
			got,
		)
	}
}
