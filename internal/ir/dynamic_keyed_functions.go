package ir

// DynamicKeyedFunctions are such functions, in a table's order.
type DynamicKeyedFunctions []DynamicKeyedFunction

// Names are the functions' names, in order.
func (functions DynamicKeyedFunctions) Names() []string {
	names := []string{}
	for _, function := range functions {
		names = append(names, function.Name)
	}
	return names
}

// NodeNames are the names Node gives the functions, in order: each one's key, but constructor's, which
// is the constructor's own name.
func (functions DynamicKeyedFunctions) NodeNames(constructor string) []string {
	names := []string{}
	for _, function := range functions {
		if function.Name == "constructor" {
			names = append(names, constructor)
		} else {
			names = append(names, function.Name)
		}
	}
	return names
}
