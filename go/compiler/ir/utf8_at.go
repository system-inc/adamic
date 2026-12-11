package ir

type Utf8At struct{ Text, Index Expression }

func (Utf8At) Type() Type { return Number }

func (Utf8At) node() {}
