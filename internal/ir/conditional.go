package ir

// Conditional is the ?: operator.
type Conditional struct {
	Condition         Expression
	WhenTrue, WhenNot Expression

	// Of, when set, is what the conditional gives where its branches' own types don't say:
	// flag ? text : undefined is a string that may be missing, though one branch is undefined.
	Of Type
}

func (conditional Conditional) Type() Type {
	if conditional.Of != 0 {
		return conditional.Of
	}
	return conditional.WhenTrue.Type()
}

func (Conditional) node() {}
