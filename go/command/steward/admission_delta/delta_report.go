package admission_delta

// deltaReport is the part of the delta's JSON (`go run ./go/command/adamic_admission_delta --json`) the step reads: its
// verdict and why it was void, its counts, every program it classified, and the listed run-time stops whose program
// changed under them.
type deltaReport struct {
	Verdict           string         `json:"verdict"`
	Void              bool           `json:"void"`
	VoidReason        string         `json:"void_reason"`
	Admitted          int            `json:"admitted"`
	DiffCount         int            `json:"diff_count"`
	CrashFixedPaths   []string       `json:"crash_fixed_paths"`
	StaleRuntimeStops []string       `json:"stale_runtime_stops"`
	Programs          []deltaProgram `json:"programs"`
}
