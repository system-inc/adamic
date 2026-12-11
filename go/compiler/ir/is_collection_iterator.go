package ir

// IsCollectionIterator is whether the object an iterable view holds is a Map's or a Set's library
// iterator, read from the runtime object itself, never its static type: the view's dispatch steps
// one only by the library iterator's own step (lower/library_map_set.go's libraryIteratorStep).
type IsCollectionIterator struct{ Value Expression }

func (IsCollectionIterator) Type() Type { return Boolean }

func (IsCollectionIterator) node() {}
