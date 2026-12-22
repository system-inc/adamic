package audit_reads

// ranKeys are Keys of the units that ran alone, so an audit of a run that left units out doubts none of those it left.
type ranKeys struct {
	Keys
	ran map[string]string
}

// KeysOfRan are keys with ran, the units that ran by directory to import path, as their only units.
func KeysOfRan(keys Keys, ran map[string]string) Keys {
	return ranKeys{Keys: keys, ran: ran}
}

// Units are the units that ran.
func (keys ranKeys) Units() map[string]string {
	return keys.ran
}
