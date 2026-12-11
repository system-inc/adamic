package fresh

import "slices"

// windowState is the window at one point of the function: not reached (no path here has made the
// object), closed (the object may be seen), or open, with the fields every path here has surely written
// inside it, and whether every path wrote them in that one order and nothing it only may have.
type windowState struct {
	reached, open bool
	written       []string
	ordered       bool
}

func (state windowState) equal(other windowState) bool {
	return state.reached == other.reached &&
		state.open == other.open &&
		state.ordered == other.ordered &&
		slices.Equal(state.written, other.written)
}

// stored is the state after a store into the confined object. A store that may not run, or may store
// elsewhere, leaves no field surely written and the order unknown.
func (state windowState) stored(store windowStore) windowState {
	if !state.open {
		return state
	}
	if !store.exact {
		state.ordered = false
		return state
	}
	if !slices.Contains(state.written, store.name) {
		state.written = append(slices.Clone(state.written), store.name)
	}
	return state
}
