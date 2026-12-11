package ir

// LibraryGlobal is a built-in identity. Lowering permits equality and typeof, and refuses other
// observations until that built-in's value interface has been implemented.
type LibraryGlobal struct{ Name string }

func (global LibraryGlobal) Type() Type {
	if global.Name == "JSON" {
		return Object
	}
	return Closure
}

func (LibraryGlobal) node() {}
