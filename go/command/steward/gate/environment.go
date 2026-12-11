package gate

import (
	"maps"
	"slices"
	"strings"
)

// goFlagsVariable is the variable the go command reads its default flags from.
const goFlagsVariable = "GOFLAGS"

// laneVariables are what run.py's gateEnvironment sets, each to "1", for every command the gate runs: no cached
// results (ADAMIC_GATE_UNCACHED, since the oracle's result caches would otherwise answer a test without running it),
// and the gate inputs' lanes on (go/setup/setup.sh --gate-inputs).
var laneVariables = []string{"ADAMIC_GATE_UNCACHED", "ADAMIC_TEST_WASI", "ADAMIC_ORACLE_WASI", "ADAMIC_GATE_COHERE"}

// gateGoFlags are the go flags every go command the gate runs builds with: no commit stamp and no checkout path. A
// product's bytes must be a function of its build cache key, and neither is in a key: with either, main's product
// fetched at a candidate's commit, or built at another machine's path, differs from the candidate's own fresh build
// (stage 0, floor1's identity check), and the rebuild audit would call it poisoning.
var gateGoFlags = []string{"-buildvcs=false", "-trimpath"}

// GoFlags is goFlags, a step's own `GOFLAGS`, with each of the gate's go flags it doesn't already hold added after its
// own, as run.py's withGateGoFlags merges them: a step's own flags stay, in its order, and a flag it already holds,
// spelled as the gate spells it, isn't added a second time.
func GoFlags(goFlags string) string {
	flags := strings.Fields(goFlags)
	for _, flag := range gateGoFlags {
		if !slices.Contains(flags, flag) {
			flags = append(flags, flag)
		}
	}
	return strings.Join(flags, " ")
}

// Variables are the gate's variables for a step whose own `GOFLAGS` is goFlags, "" for none, each name to its value:
// every lane variable "1", and `GOFLAGS` merged by GoFlags. They are laid over the run's own variables, as steward's
// tools and gotest's ModulesPlan lay theirs, so the run's `GOFLAGS` gives way to them, as run.py's gateEnvironment
// replaces the box's.
func Variables(goFlags string) map[string]string {
	variables := map[string]string{goFlagsVariable: GoFlags(goFlags)}
	for _, name := range laneVariables {
		variables[name] = "1"
	}
	return variables
}

// Environment is an environment for a command the gate runs, as run.py's spawn builds one: inherited, the run's own
// `NAME=value` entries, with the gate's variables laid over them, then the step's own entries laid over those, and
// `GOFLAGS` last, the step's own merged with the gate's (GoFlags). An inherited `GOFLAGS` gives way to the gate's, and
// an inherited entry of any name the gate or the step sets is left out, so each name is set once. The answer is a new
// slice; inherited and own are left as they are.
func Environment(inherited []string, own ...string) []string {
	ownGoFlags := ""
	laid := Variables("")
	for _, entry := range own {
		name, value, _ := strings.Cut(entry, "=")
		if name == goFlagsVariable {
			ownGoFlags = value
			continue
		}
		laid[name] = value
	}
	laid[goFlagsVariable] = GoFlags(ownGoFlags)
	environment := make([]string, 0, len(inherited)+len(laid))
	for _, entry := range inherited {
		name, _, _ := strings.Cut(entry, "=")
		if _, isLaid := laid[name]; !isLaid {
			environment = append(environment, entry)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(laid)) {
		environment = append(environment, name+"="+laid[name])
	}
	return environment
}
