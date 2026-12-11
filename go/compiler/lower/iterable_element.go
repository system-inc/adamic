package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// iterableElement is how a step's value is held: element, and when it is a [key, value] pair, how the
// pair holds each half. A view's pair says how its T, a two-element tuple, holds them. An origin's
// says an entries() iterator makes the pair each step, holding the collection's key and value as the
// collection does.
type iterableElement struct {
	element    ir.Type
	pair       bool
	key, value ir.Type
}

// readsAs says whether a view reading its steps as view reads an origin's steps, held as held, as
// they are: the same element, and for a pair the origin makes, the same key and value the view's
// tuple reads.
func (held iterableElement) readsAs(view iterableElement) bool {
	if held.element != view.element {
		return false
	}
	return !held.pair || view.pair && held.key == view.key && held.value == view.value
}
