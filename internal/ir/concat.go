package ir

// Concat joins strings, as + and template literals do. Site is the template or + it was written
// as, a diagnostic site (lowering's stringSites, from 1), or 0 for one lowering made itself.
type Concat struct {
	Parts []Expression
	Site  int
}

func (Concat) Type() Type { return String }

func (Concat) node() {}
