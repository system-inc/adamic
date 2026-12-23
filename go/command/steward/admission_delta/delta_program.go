package admission_delta

// deltaProgram is one corpus program as the delta's JSON records it, read for what the step says of it: its path and
// corpus, its class (accepted-by-both, newly-accepted, newly-refused, compiler-crash and the rest), whether a crash
// at the base is what the change fixed, and how its run was judged against Node when it was run.
type deltaProgram struct {
	Path                   string `json:"path"`
	Corpus                 string `json:"corpus"`
	Class                  string `json:"class"`
	CrashFixed             bool   `json:"crash_fixed"`
	Sampled                bool   `json:"sampled"`
	Agree                  *bool  `json:"agree"`
	NegativeWitness        bool   `json:"negative_witness"`
	RuledRuntimeStop       bool   `json:"ruled_runtime_stop"`
	RuledBackendDivergence bool   `json:"ruled_backend_divergence"`
	HeldStop               bool   `json:"held_stop"`
	VoidReason             string `json:"void_reason"`
	MemoryUnsafe           bool   `json:"memory_unsafe"`
	// Hung says which run didn't finish alone where Node's did, naming both times, and is empty otherwise.
	Hung string `json:"hung"`
}

// disagrees says the program's run neither agreed with Node nor passed as a ruled exception, and wasn't void: the
// delta's own charge against the change. A memory error is charged by its own name, not as this.
func (program deltaProgram) disagrees() bool {
	if program.MemoryUnsafe {
		return false
	}
	ruled := program.NegativeWitness || program.RuledRuntimeStop || program.RuledBackendDivergence || program.HeldStop
	return program.Agree != nil && !*program.Agree && !ruled && program.VoidReason == ""
}

// judgment says how the program's run was judged, in the delta's own words for an admitted program.
func (program deltaProgram) judgment() string {
	switch {
	case program.Class == newlyStoppedClass:
		return "newly stopped"
	case !program.Sampled:
		return "not run on Node"
	// Asked first, as the red it is: a run can report before there is anything to compare it with.
	case program.MemoryUnsafe:
		return "a memory error in its native run"
	case program.VoidReason != "":
		return "void, " + program.VoidReason
	case program.Agree == nil:
		return "not judged"
	case program.Hung != "":
		return program.Hung
	case *program.Agree:
		return "agrees with Node"
	case program.NegativeWitness:
		return "a ruled negative witness"
	case program.RuledRuntimeStop:
		return "a ruled run-time stop"
	case program.RuledBackendDivergence:
		return "a ruled backend divergence"
	case program.HeldStop:
		return "a held stop"
	}
	return "disagrees with Node"
}
