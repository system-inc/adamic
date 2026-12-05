package ir

// LogicalAssignment holds a reference to its target across the conditional write.
// Write remains a statement so write and ownership analyses can see the assignment.
type LogicalAssignment struct {
	Read     Expression
	Write    Statement
	Key      Expression
	KeyNames []string
	Of       Type
	Operator string
}

func (assignment LogicalAssignment) Type() Type { return assignment.Of }

// Labeled is a statement with a named break destination.
type Labeled struct {
	Name string
	Body []Statement
}

func (Labeled) statement() {}

func (LogicalAssignment) node() {}
