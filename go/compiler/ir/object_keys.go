package ir

// ObjectKeys reflects the actual object's shape, rather than its possibly narrower static type.
// Lowering admits only fixed plain objects whose fields are all own enumerable string keys.
type ObjectKeys struct{ Object Expression }

func (ObjectKeys) Type() Type { return Array }

func (ObjectKeys) node() {}
