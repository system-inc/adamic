package ir

// CounterGuard records the loop-entry conditions for a native integer path.
// Dependencies must themselves be in their integer paths. A nil Bound means
// only those dependencies are required; otherwise Bound and Step are pure,
// loop-invariant numeric expressions validated by internal/lower.
type CounterGuard struct {
	Dependencies                 []int
	Bound, Step                  Expression
	Ascending, Inclusive, Square bool
	MaxStep                      float64
}

// GobEncode writes the guard's fields as gob would and MaxStep's bits beside them.
func (guard CounterGuard) GobEncode() ([]byte, error) {
	return encodeFloatBits(counterGuardFields(guard), guard.MaxStep)
}

// GobDecode reads what GobEncode wrote.
func (guard *CounterGuard) GobDecode(data []byte) error {
	return decodeFloatBits(data, (*counterGuardFields)(guard), &guard.MaxStep)
}
