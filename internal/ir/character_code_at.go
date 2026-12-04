package ir

// CharacterCodeAt is string.charCodeAt(Index): a UTF-16 code unit, or NaN.
type CharacterCodeAt struct{ Value, Index Expression }

func (CharacterCodeAt) Type() Type { return Number }

func (CharacterCodeAt) node() {}
