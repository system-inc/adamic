package gate_fixture

import (
	"fmt"
	"strings"
)

// Verified is what one verify run said: its exit code, its output, its report's bytes, and the Finding, Failure,
// StepEnded and Event objects its report holds.
type Verified struct {
	ExitCode       int
	StandardOutput string
	StandardError  string
	// Report is the report's bytes as the run wrote them, for HoldsReport.
	Report     []byte
	Findings   []Reported
	Failures   []Reported
	StepsEnded []Reported
	Events     []Reported
}

// Said is the run's exit code, report objects and output in words, for a test's message when the run isn't what it
// wants.
func (run Verified) Said() string {
	said := []string{fmt.Sprintf("exit %d", run.ExitCode)}
	for _, finding := range run.Findings {
		said = append(said, "finding "+finding.Place()+": "+finding.Message)
	}
	for _, failure := range run.Failures {
		said = append(said, "failure: "+failure.Message)
	}
	for _, ended := range run.StepsEnded {
		said = append(said, "ended "+ended.Ended())
	}
	return strings.Join(append(said, run.StandardOutput, run.StandardError), "\n")
}
