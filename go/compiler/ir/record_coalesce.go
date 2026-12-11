package ir

// RecordCoalesce is r[k] ??= value: the receiver and key are evaluated once,
// and the fallback is evaluated and assigned only for a missing/undefined value.
type RecordCoalesce struct {
	Record, Key, Value Expression
	Element            Type
	Site               int
}

func (coalesce RecordCoalesce) Type() Type { return coalesce.Element }

func (RecordCoalesce) node() {}
