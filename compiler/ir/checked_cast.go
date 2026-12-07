package ir

// CheckedCast is value as Member, where value is a discriminated union and Member some of its
// members: the discriminant Field must hold one of Allowed, or the program panics with Message,
// in both backends (documentation/0.1.md, decision 5).
type CheckedCast struct {
	ViewContract ViewContractId

	CheckedFields bool
	Value         Expression
	Field         string
	FieldType     Type
	Allowed       []Expression
	Message       string
}

func (CheckedCast) Type() Type { return Object }

func (CheckedCast) node() {}
