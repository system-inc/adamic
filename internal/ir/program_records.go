package ir

type RecordEntry struct{ Key, Value Expression }

// RecordWriteMayThrow says a node can throw because it writes or deletes a record entry that may be
// a hidden key (HiddenRecordKeys): a record write, ??= or delete whose key is known only as it runs,
// or is a literal some define hides, and an object write under such a name, which native's
// writeProperty stores through a record when one arrives there.
func (program *Program) RecordWriteMayThrow(node Node) bool {
	if len(program.HiddenRecordKeys) == 0 {
		return false
	}
	switch node := node.(type) {
	case RecordCall:
		return (node.Method == "set" || node.Method == "delete") && program.mayBeHiddenKey(node.Arguments[1])
	case RecordCoalesce:
		return program.mayBeHiddenKey(node.Key)
	case SetProperty:
		return program.HiddenRecordKeys[node.Name]
	default:
		// Every other node writes or deletes no record entry under a key that may be hidden.
	}
	return false
}

// mayBeHiddenKey says a record key may be one some define hides: a literal one is exactly when a
// define names it, and any other may be.
func (program *Program) mayBeHiddenKey(key Expression) bool {
	if constant, literal := key.(StringConstant); literal {
		return program.HiddenRecordKeys[program.Strings[constant.Index]]
	}
	return true
}
