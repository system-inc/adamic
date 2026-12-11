package ir

// Comma evaluates Left, discards its value, then evaluates and returns Right.
type Comma struct{ Left, Right Expression }

func (comma Comma) Type() Type { return comma.Right.Type() }

func (Comma) node() {}
