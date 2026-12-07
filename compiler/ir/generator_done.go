package ir

// GeneratorDone is whether the generator's last GeneratorNext found the body finished.
type GeneratorDone struct {
	Generator Expression
}

func (GeneratorDone) Type() Type { return Boolean }

func (GeneratorDone) node() {}
