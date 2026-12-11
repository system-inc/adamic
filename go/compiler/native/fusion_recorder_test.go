package native

import "fmt"

// fusionRecorder counts the errors handled reports, so a test can show a check fails.
type fusionRecorder struct{ errors []string }

func (recorder *fusionRecorder) Helper() { /* A recorder has no call frames to mark: it only collects errors. */
}

func (recorder *fusionRecorder) Errorf(format string, arguments ...any) {
	recorder.errors = append(recorder.errors, fmt.Sprintf(format, arguments...))
}

func (recorder *fusionRecorder) Logf(format string, arguments ...any) {
	/* Only errors are counted: a log changes no check's outcome. */
}
