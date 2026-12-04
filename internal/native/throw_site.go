package native

import "strings"

// throwSite is one check: the indent it's at, what it lets go of first (its holds and its asides'
// lists), the statement's own list as it ran, the rest of its way out written at indent 0 (outer
// lists, the region's end and the jump), its text in place, and the text its marker becomes.
type throwSite struct {
	indent int
	before string
	owned  []string
	way    string
	inline string
	text   string

	// chain and rung are where it enters the ladder: rung is how many of the chain's list it lets go
	// of, and a check owning nothing enters at its way out, chain -1.
	chain int
	rung  int
}

// jump is the check's text when it enters the ladder at label.
func (site *throwSite) jump(label string) string {
	tabs := strings.Repeat("\t", site.indent)
	if site.before == "" {
		return tabs + "if (adamic_thrown != NULL) goto " + label + ";\n"
	}
	return tabs + "if (adamic_thrown != NULL) {\n" + site.before + tabs + "\tgoto " + label + ";\n" + tabs + "}\n"
}
