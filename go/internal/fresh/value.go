package fresh

// value is what an expression or a slot may hold: objects held strongly, and objects held through a
// Weak, which keeps nothing.
type value struct {
	strong, weak objects
}

func (freshValue *value) addStrong(object object) bool {
	if freshValue.strong == nil {
		freshValue.strong = objects{}
	}
	return freshValue.strong.add(object)
}

func (freshValue *value) addWeak(object object) bool {
	if freshValue.weak == nil {
		freshValue.weak = objects{}
	}
	return freshValue.weak.add(object)
}

// merge adds other's objects, and says whether anything was new.
func (freshValue *value) merge(other value) bool {
	changed := false
	for key := range other.strong {
		changed = freshValue.addStrong(key) || changed
	}
	for key := range other.weak {
		changed = freshValue.addWeak(key) || changed
	}
	return changed
}

func (freshValue value) empty() bool { return len(freshValue.strong) == 0 && len(freshValue.weak) == 0 }

func (freshValue value) copy() value {
	var made value
	made.merge(freshValue)
	return made
}
