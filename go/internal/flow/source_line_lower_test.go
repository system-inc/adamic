package flow_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/internal/flow"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func TestDebugIrFlow(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("../../tests/oracle/testdata/graph_regions_list.a")
	if readError != nil {
		test.Fatal(readError)
	}
	path := filepath.Join(test.TempDir(), "debug.a")
	if writeError := os.WriteFile(path, source, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerWithOptionsError := lower.LowerWithOptions(
		test_deadline.Context(test),
		loaded,
		lower.Options{Debug: true},
	)
	if lowerWithOptionsError != nil {
		test.Fatal(lowerWithOptionsError)
	}
	for index := -1; index < len(program.Functions); index++ {
		graph := flow.Build(program, index)
		flow.Construct(graph)
		if problems := flow.VerifySsa(graph); len(problems) > 0 {
			test.Fatal(problems)
		}
	}
	flow.CheckDebugProgram(test, path, program)
	test.Logf("debug IR: main and %d functions passed SSA, graph paths and liveness", len(program.Functions))
}
