package fresh

import "slices"

// objects is a set of abstract objects.
type objects map[object]bool

func (objects objects) add(object object) bool {
	if objects[object] {
		return false
	}
	objects[object] = true
	return true
}

func (objects objects) sorted() []object {
	list := make([]object, 0, len(objects))
	for key := range objects {
		list = append(list, key)
	}
	slices.Sort(list)
	return list
}
