package ir

// NumberCall is Number.<Function>(...): parseInt (text, and a radix perhaps left out), parseFloat
// (text), and isNaN, isFinite, isInteger and isSafeInteger (a number).
type NumberCall struct {
	Function  string
	Arguments []Expression
}

func (call NumberCall) Type() Type {
	if call.Function == "parseInt" || call.Function == "parseFloat" || call.Function == "convert" {
		return Number
	}
	return Boolean
}

func (NumberCall) node() {}
