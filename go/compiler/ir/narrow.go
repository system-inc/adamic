package ir

// Narrow is a Union the checker has proven to be one member (by typeof, ===, or assignment), as
// that member's type To, which may be a Maybe pair (number | undefined, out of string | number |
// undefined).
type Narrow struct {
	Value   Expression
	To      Type
	Checked bool
	Message string
	// ReferencesMessage, on a checked narrow to a Record, is a second test after the first: the record
	// holds its values as references, so each one reads as a Union, or it stops with these words. A
	// record's value kind is fixed when it's made (natively its shape's adamic_field_kind, on the
	// JavaScript backend its adamicRecords mark), so no later write can move it. lower's dictionary view
	// asks it (cast_dictionary_view.go); "" asks nothing.
	ReferencesMessage string
}

func (narrow Narrow) Type() Type { return narrow.To }

func (Narrow) node() {}
