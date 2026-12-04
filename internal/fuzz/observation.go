package fuzz

// Observation is what one program came to, read for every kind of signature at once.
type Observation struct {
	Verdict Verdict
	// Checker is the checker's diagnostics by code, sorted: a candidate has to check as the original
	// did.
	Checker []string
	// Lines is each kind's line, "" where the program didn't fail that way.
	Lines map[string]string
}

// Has says whether the observation shows signature, with the verdict it was first seen with.
func (observation Observation) Has(signature Signature) bool {
	return signature.matches(observation.Lines[signature.Kind])
}
