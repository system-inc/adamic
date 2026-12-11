package ir

// ViewNarrowing is one place a narrowing view's value enters it (Program.ViewNarrowings): a read the view
// was registered for, as lowered, so that read's reach is the view's, as a cast's value is a cast's. Origin
// is the view's slot in ViewOrigins, which holds nil, since the view has no value of its own (#ga8cxre).
type ViewNarrowing struct {
	Origin int
	Value  Expression
}
