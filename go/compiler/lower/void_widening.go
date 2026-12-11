package lower

import "github.com/microsoft/TypeScript/tsc/shim/checker"

func init() { refusalRules.register(3200, "refuseVoidWidening", (*lowering).refuseVoidWidening) }

// A view can hide the discarded result inside a container, including a phantom
// interface argument. Arrays use element slots, never their library methods.
type voidWidening struct {
	target     *checker.Type
	path       string
	depthLimit bool
	// contained is a void value at a position (#p7t8tmh), not a void-returning function.
	contained bool
}

// voidRelatedPositions is how many parameter positions of to flow into from. A function never sees an
// argument past its own parameters, so `() => { ... }` reads nothing forEach or then hands it; past a
// rest parameter, every position reads its element type.
func voidRelatedPositions(from, to *checker.Signature) int {
	if from.HasRestParameter() {
		return max(len(from.Parameters()), len(to.Parameters()))
	}
	return len(from.Parameters())
}
