package ir

// RecordStorage is whether Value, an object (an UnknownObject, so neither a class's nor an Error),
// must be read by its keys rather than its slots: natively, whether it's record storage, a
// dictionary behind one slot. A weak field read asks it (lower's weakFieldRead), since tsc lets a
// record be seen as a type whose every field is optional. Native stops on a record of numbers or
// booleans, whose unboxed values no read by key takes. On the JavaScript backend a record and a
// fixed object are both plain objects, read by key alike, so it's always true there.
type RecordStorage struct{ Value Expression }

func (RecordStorage) Type() Type { return Boolean }

func (RecordStorage) node() {}
