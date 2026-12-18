package gate_fixture

import (
	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"
)

// Given is what a verify run is handed beyond its steps and its variables, each field's zero value the plain run's.
type Given struct {
	// Flags are verify's own flags, as a project declares them on its Verify command, such as darwin's OfflineFlag.
	Flags []steward.Flag
	// Arguments follow verify and its report on the command line, such as `--offline` to give a switch of Flags.
	Arguments []string
	// Tools is the runner a step's tools run through. Nil is the process's own, which runs the real program a step
	// names; a test of a tool that won't run hands a fake.
	Tools *steward.ToolRunner
	// Events are the events the project declares, as Adamic's own steward declares its, so a step that records one
	// is held to its declaration. Nil declares none.
	Events []report.DeclaredEvent
	// Generators are the project's generators, which verify's Generated step, the library's own, judges first in the
	// Check phase. Nil declares none, and verify holds no Generated step.
	Generators []steward.Generator
}
