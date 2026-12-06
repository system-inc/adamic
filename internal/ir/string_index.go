package ir

// StringIndex is string[index]: the UTF-16 code unit there, as a string, or undefined when index
// isn't one of the string's (a null reference).
type StringIndex struct{ Value, Index Expression }

func (StringIndex) Type() Type { return String }

func (StringIndex) node() {}
