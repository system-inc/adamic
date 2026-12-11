package flow

// SsaViolation is one broken invariant.
type SsaViolation struct {
	// Kind is which invariant broke.
	Kind SsaViolationKind
	// Identifier is the value involved.
	Identifier IdentifierId
	// Block is where the violating use or duplicate definition sits.
	Block BlockId
	// Detail is a human-readable explanation naming both ends.
	Detail string
}

func (violation SsaViolation) String() string { return violation.Detail }
