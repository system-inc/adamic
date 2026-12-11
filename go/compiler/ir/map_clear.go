package ir

// MapClear is map.clear() and set.clear(), which is void.
type MapClear struct{ Map Expression }

func (MapClear) Type() Type { return 0 }

func (MapClear) node() {}
