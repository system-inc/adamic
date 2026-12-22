package build_cache

import (
	"context"
	"encoding/json"
	"os"
	"runtime/pprof"
	"strconv"
	"sync/atomic"
	"unsafe"
)

//go:linkname goroutineLabels runtime/pprof.runtime_getProfLabel
func goroutineLabels() unsafe.Pointer

//go:linkname setGoroutineLabels runtime/pprof.runtime_setProfLabel
func setGoroutineLabels(labels unsafe.Pointer)

// buildWindows numbers this process's builds, for windowed.
var buildWindows atomic.Int64

// windowed is build with its start and its end written in go's test log, by a getenv of a name that says which product
// it is and what it declares, so a reader of the log knows whose build a read was made in. A probe, never landed.
func windowed(inputs Inputs, build func(directory string) error) func(directory string) error {
	return func(directory string) error {
		window := buildWindows.Add(1)
		opened, encodeError := json.Marshal(struct {
			Window int64    `json:"window"`
			Name   string   `json:"name"`
			Files  []string `json:"files"`
		}{window, inputs.Name, inputs.Files})
		if encodeError != nil {
			return encodeError
		}
		os.Getenv("ADAMIC_BUILD_ASKED " + string(opened))
		var buildError error
		labelled(strconv.FormatInt(window, 10), func() {
			os.Getenv("ADAMIC_BUILD_OPENS " + string(opened))
			buildError = build(directory)
		})
		return buildError
	}
}

// labelled runs work with the calling goroutine, and each it starts, labelled as label, for the test log's reader. A
// build that has another built inside it gets its own label back, which pprof.Do alone would leave empty.
func labelled(label string, work func()) {
	held := goroutineLabels()
	defer setGoroutineLabels(held)
	pprof.Do(context.Background(), pprof.Labels("adamic-build", label), func(context.Context) { work() })
}
