package oracle

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
)

// emitWorkers is how many programs are emitted beside each other. More take memory and save no time: on 64 cores this
// package finds its products in 28 seconds with 16 at once and with 64, and its process holds 790 MiB with 16 and 1,365
// with 64. One at a time takes 69 seconds and 593 MiB (#09jw91a).
const emitWorkers = 16

// countProgram is a program's C, or why it has none.
type countProgram struct {
	source    string
	emitError error
}

// emittedAhead holds each program emitAhead emitted, by its path, until takeEmitted takes it.
var emittedAhead sync.Map

// emitCountProgram loads, lowers and emits the program at path, a path from the repository's root.
func emitCountProgram(path string) (string, error) {
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		return "", absolutePathError
	}
	absolute := filepath.Join(root, path)
	// Name sources before lowering: a diagnostic string's encoded length also carries its path, so replacing paths in
	// the emitted C is too late.
	loaded, loadError := load.LoadDisplayed([]string{absolute}, func(name string) string {
		if name == absolute {
			// The extension selects the checked TypeScript assertion frontend.
			return "<source>" + filepath.Ext(name)
		}
		return strings.ReplaceAll(name, root, "<repository>")
	})
	if loadError != nil {
		return "", fmt.Errorf("loading %s: %w", path, loadError)
	}
	program, lowerError := lower.Lower(context.Background(), loaded)
	if lowerError != nil {
		return "", fmt.Errorf("lowering %s: %w", path, lowerError)
	}
	return native.C(program), nil
}

// emitAhead emits the programs at paths beside each other, and returns once every one is done. One that can't be
// emitted is held with its error, for the test that asks for it to fail by.
func emitAhead(paths []string) {
	work := make(chan string)
	var working sync.WaitGroup
	for range min(emitWorkers, len(paths)) {
		working.Go(func() {
			for path := range work {
				source, emitError := emitCountProgram(path)
				emittedAhead.Store(path, countProgram{source, emitError})
			}
		})
	}
	for _, path := range paths {
		work <- path
	}
	close(work)
	working.Wait()
}

// takeEmitted is the C of the program at path, as emitAhead left it, or emitted now. What was left is given once: a
// test that readies a program twice, to hold the two alike, has it emitted twice.
func takeEmitted(path string) (string, error) {
	held, ahead := emittedAhead.LoadAndDelete(path)
	if !ahead {
		return emitCountProgram(path)
	}
	program, isProgram := held.(countProgram)
	if !isProgram {
		return "", fmt.Errorf("emittedAhead holds %T for %s, not a program", held, path)
	}
	return program.source, program.emitError
}

// Programs emitted beside each other are each the C it is emitted as alone, whatever the order, and one that can't be
// emitted keeps its error for the test that asks for it. What was emitted ahead is given once. Mutants: two workers
// that put their programs under one another's paths; what was emitted ahead kept after it is taken.
func TestAProgramEmittedAheadIsWhatItIsAlone(test *testing.T) {
	test.Parallel()
	// Programs no other test counts under these paths, since what is emitted ahead is the whole process's.
	paths := []string{
		"./go/tests/oracle/testdata/class_as_interface.a",
		"./go/tests/oracle/testdata/spread_calls.a",
		"./go/tests/oracle/testdata/writes_in_try.a",
		"./go/tests/oracle/testdata/finally_leaves.a",
		"./go/tests/oracle/testdata/named_function_values.a",
		"./go/tests/oracle/testdata/no-such-program.a",
	}
	alone := map[string]countProgram{}
	for _, path := range paths {
		source, emitError := emitCountProgram(path)
		alone[path] = countProgram{source, emitError}
	}
	if missing := alone[paths[len(paths)-1]]; missing.emitError == nil {
		test.Fatal("a program that isn't there was emitted, so no error is held to anything")
	}
	for range 4 {
		emitAhead(paths)
		slices.Reverse(paths)
		for _, path := range paths {
			if _, ahead := emittedAhead.Load(path); !ahead {
				test.Fatalf("%s wasn't emitted ahead", path)
			}
			source, emitError := takeEmitted(path)
			if source != alone[path].source || fmt.Sprint(emitError) != fmt.Sprint(alone[path].emitError) {
				test.Errorf("%s emitted beside others is %d bytes and %v, alone %d bytes and %v", path, len(source),
					emitError, len(alone[path].source), alone[path].emitError)
			}
			if _, kept := emittedAhead.Load(path); kept {
				test.Errorf("%s is still held after it was taken", path)
			}
		}
	}
}
