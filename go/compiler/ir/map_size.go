package ir

// MapSize is map.size.
type MapSize struct{ Map Expression }

func (MapSize) Type() Type { return Number }

func (MapSize) node() {}
