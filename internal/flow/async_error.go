package flow

// AsyncError preserves the construct's source site across the IR-only pass.
type AsyncError struct {
	Site int
	What string
}

func (asyncError *AsyncError) Error() string { return asyncError.What }
