package ir

// MakeError is an Error with Message and an optional Name (nil means "Error").
type MakeError struct{ Message, Name Expression }

func (MakeError) Type() Type { return Object }

func (MakeError) node() {}
