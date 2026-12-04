package ir

// CharCodeAt is string.charCodeAt(Index): a UTF-16 code unit, or NaN.
type CharCodeAt struct{ Value, Index Expression }

func (CharCodeAt) Type() Type { return Number }

func (CharCodeAt) node() {}
