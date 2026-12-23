package build_sites

// A walkValue is a Value as the walker evaluates it in a function's scope, with how the function's parameters
// feed it.
type walkValue struct {
	Value
	// parameter is the named function's parameter that is the whole value, or -1.
	parameter int
	// partial is a value a parameter of the named function feeds in part: never flowed to a caller.
	partial bool
	// opaque is why a parameter no caller of which can be read feeds it (a method's, a function literal's), or "".
	opaque string
	// flag is the name of the flag an element `"-name=" + value` sets when value isn't constant, and flagValue value.
	flag      string
	flagValue Value
	// tool is, for a local bound once to toolchain.Path's result for a constant name with no slash, that name: Path
	// resolves such a name from the tools' directories or `$PATH`, never from the tree, so as a program it's the tool
	// by that name. Only a program reads it; as anything else the value is the function result it is.
	tool string
}

// A walkList is a slice of strings as the walker reads it: a site's arguments, or a build's.
type walkList struct {
	values    []walkValue
	parameter int  // the named function's parameter that is the whole list, or -1
	partial   bool // a parameter of the named function feeds part of it
	opaque    string
	why       string // the list can't be read, and why
	// changed is the first place the function does more than read a local the list is made from, "" when it never does.
	changed string
	// named says part of the list is written out elsewhere, in a function or a package variable.
	named bool
}

// walkDepth bounds a value's reading through locals and constants, so a cycle ends.
const walkDepth = 64

func knownValue(text string) walkValue {
	return walkValue{Value: Value{Text: text, Known: true}, parameter: -1}
}

func unreadValue(why string) walkValue {
	return walkValue{Value: Value{Why: why}, parameter: -1}
}

// siteValue is the Value the walkValue holds, as a site records it.
func (walked walkValue) siteValue() Value {
	return walked.Value
}

// fed marks a value made from parts as fed by the parameters that fed the parts.
func (walked walkValue) fed(parts []walkValue) walkValue {
	for _, part := range parts {
		walked.partial = walked.partial || part.partial || part.parameter >= 0
		if walked.opaque == "" {
			walked.opaque = part.opaque
		}
	}
	if walked.opaque != "" && !walked.Known {
		walked.Why = walked.opaque
	} else if walked.partial && walked.Why != "" {
		walked.Why = "partly a parameter"
	}
	return walked
}
