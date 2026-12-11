package ir

// Read reads a local. Of is the local's type, so a Read is typed without the program in hand.
// Checked guards switch lexical bindings, captured cells, and globals whose initialization
// is not proven, including function bodies and cyclic module evaluation. JavaScript throws
// in the temporal dead zone; Adamic checks it out loud.
type Read struct {
	Local     int
	Of        Type
	Checked   bool
	Readiness string
	Unset     bool // Reads honest placeholder storage, preserving undefined.
}

func (read Read) Type() Type { return read.Of }

func (Read) node() {}
