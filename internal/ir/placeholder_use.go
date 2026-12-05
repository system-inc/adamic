package ir

type PlaceholderUse struct {
	Value                    Expression
	Origin, Use, Path, Where string
	CheckArm                 bool
	Of                       Type
}

func (use PlaceholderUse) Type() Type { return use.Of }

func (PlaceholderUse) node() {}
