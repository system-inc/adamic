package build_cache

// poisonedError is a stored product that isn't what its key or hashes say: it fails the caller, never quietly rebuilt.
type poisonedError struct{ sourceError error }

func (poisonedError poisonedError) Error() string {
	return "cache poisoning: " + poisonedError.sourceError.Error()
}

func (poisonedError poisonedError) Unwrap() error { return poisonedError.sourceError }
