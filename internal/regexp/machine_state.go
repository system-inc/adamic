package regexp

import "slices"

type machineState struct {
	pc, position int
	caps         []int
	repeats      []repeatRegister
}

func (state machineState) clone() machineState {
	state.caps = slices.Clone(state.caps)
	state.repeats = slices.Clone(state.repeats)
	return state
}
