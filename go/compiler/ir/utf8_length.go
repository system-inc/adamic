package ir

// Utf8Length is utf8ByteLength(Text) from 'adamic:encoding/Utf8', and Utf8At utf8At(Text, Index): the text's UTF-8,
// read in place.
type Utf8Length struct{ Text Expression }

func (Utf8Length) Type() Type { return Number }

func (Utf8Length) node() {}
