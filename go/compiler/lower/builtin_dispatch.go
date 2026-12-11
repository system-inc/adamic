package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// builtinDispatch is what a view's dispatch adds for the built-ins its proof found feeding it: arrays,
// stepped by index, and Maps or Sets, never both (builtinDispatchOf), each stepped by a collection
// iterator made over it at the loop's start, of the part a for-of over it steps: a Set's values(), or a
// Map's entries(), whose pairs pairGraphTypes plan.
type builtinDispatch struct {
	arrays, collections, set bool
	pairGraphTypes           []int
}

// collectionStart is the statement a view's dispatch runs as its loop starts when a Map or a Set feeds
// it: if what the view holds is one, read from its heap kind (ir.IsMapOrSet), the view holds instead
// a collection iterator made over it, which the dispatch's collection arm then steps live, as a for-of
// over the collection itself does. The iterator holds the collection while it is held.
func (dispatch builtinDispatch) collectionStart(holder int, held ir.Read, view iterableElement) ir.Statement {
	iterator := ir.CollectionIterator{
		Collection:     ir.Narrow{Value: ir.Box{Value: held}, To: ir.Map},
		Part:           "entries",
		Key:            view.key,
		Value:          view.value,
		PairGraphTypes: dispatch.pairGraphTypes,
	}
	if dispatch.set {
		iterator = ir.CollectionIterator{
			Collection: iterator.Collection,
			Part:       "values",
			Key:        view.element,
			Value:      view.element,
			Set:        true,
		}
	}
	return ir.If{Condition: ir.IsMapOrSet{Value: held}, Then: []ir.Statement{ir.Assign{Local: holder, Value: iterator}}}
}
