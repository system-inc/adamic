package gate_fixture

// UnparsedExecutors are the shapes of a line that leaves a base executors.txt saying nothing sure, by what is wrong
// with it, each written to follow a file that parses. executors.Parse refuses every one, so each step that reads the
// file (Plan, Darwin, Workers, ACheck) is tested to end refused on each, saying Parse's own words.
var UnparsedExecutors = map[string]string{
	"a rule without its glob":                "inert\n",
	"a rule with a word past its glob":       "inert *.log too\n",
	"a glob path.Match can't read":           "inert notes/[x\n",
	"a mode no check knows":                  "mode sometimes\n",
	"enforce beside report":                  "mode enforce\nmode report\n",
	"an exemption without its glob":          "a-check-exempt\n",
	"an exemption with a word past its glob": "a-check-exempt notes/*.a too\n",
}
