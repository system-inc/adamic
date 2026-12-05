package ir

// CodePoints is [...string]: an array of its code points, each a string.
type CodePoints struct{ Value Expression }

func (CodePoints) Type() Type { return Array }

func (CodePoints) node() {}
