package gate_fixture

import "fmt"

// ToolRun is one run of a tool as the real one answered it, kept in a package's testdata/tool_runs for its tests to
// replay: what the step asked (the program's name, its arguments, the directory it ran in and the variables that
// decide go's answer, each `NAME=value`), how it exited, and what it said on each stream. Every path under the test's
// temporary directory is written as testToken, and each scratch directory beside it as temporaryToken.
type ToolRun struct {
	Program             string   `json:"program"`
	Arguments           []string `json:"arguments"`
	Directory           string   `json:"directory"`
	Variables           []string `json:"variables"`
	ExitCode            int      `json:"exitCode"`
	StandardOutputBytes int      `json:"standardOutputBytes"`
	StandardErrorBytes  int      `json:"standardErrorBytes"`
	StandardOutput      string   `json:"-"`
	StandardError       string   `json:"-"`
}

// said is what the run asked, in one line, as a replay compares it.
func (run ToolRun) said() string {
	return fmt.Sprintf("%s %q in %s with %q", run.Program, run.Arguments, run.Directory, run.Variables)
}
