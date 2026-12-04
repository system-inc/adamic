package ir

// Utf8Length is utf8Length(Text) from 'adamic', and Utf8At utf8At(Text, Index): the text's UTF-8,
// read in place.
type Utf8Length struct{ Text Expression }

func (Utf8Length) Type() Type { return Number }

func (Utf8Length) node() {}
