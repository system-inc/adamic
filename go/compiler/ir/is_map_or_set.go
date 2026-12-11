package ir

// IsMapOrSet is whether the object an iterable view holds is a Map or a Set, read from its heap kind,
// never its static type: the view's dispatch steps one only by a collection iterator it makes over it
// at the loop's start (lower/iterable_views.go, #8vcnjma). A Map and a Set share one heap kind
// natively, so which iterator is made is the view's proof's to say. An array has its own test,
// ArrayIsArray.
type IsMapOrSet struct{ Value Expression }

func (IsMapOrSet) Type() Type { return Boolean }

func (IsMapOrSet) node() {}
