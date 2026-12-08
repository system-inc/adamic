package plan

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// launchDeclaration is one launcher's entry of compiler_census.DeclarationsPath as the launchers check reads it: what
// it runs itself, what its process tree may run beyond that (each a place and the trace job it was read from, held
// apart, since an entry is {"place", "trace"} and nothing else), and why none of it is the compiler.
type launchDeclaration struct {
	Runs []string        `json:"runs"`
	Tree json.RawMessage `json:"tree"`
	Why  string          `json:"why"`
}

// launchTraceJob is a trace job's name, J- and seven lowercase letters and digits, as Loom names a job.
var launchTraceJob = regexp.MustCompile(`^J-[0-9a-z]{7}$`)

// launchTreePlace is an exact place: a path holding a slash and no space, wildcard, bracket or colon.
var launchTreePlace = regexp.MustCompile(`^[^\s*?\[\]:]*/[^\s*?\[\]:]*$`)

// launchTreeCompilers are the names of a compiler, which no launcher's tree may place: Go's, C's, their linkers and
// Go's own tools, and the compiler itself. Any place whose name holds adamic, or under Go's pkg/tool/, is one too.
var launchTreeCompilers = []string{
	"go", "clang", "clang++", "cc", "gcc", "ld", "lld", "adamic", "compile", "link", "asm", "cgo", "vet",
}

// readLaunchDeclaration is a launcher's entry read, with each reason it can't stand, as run.py's compilerDependencies
// and launcherTreeRefusal hold it: it names at least one thing it runs, each a name and none holding adamic; it says
// why; and its tree is a list of exact places (an absolute path or a clean path in the source, never a bare name or a
// glob), none a compiler, none named twice, each citing the trace job it was read from. An entry that doesn't read
// as a launcher's is false, and its one reason says why.
func readLaunchDeclaration(raw json.RawMessage) (launchDeclaration, []string, bool) {
	var declaration launchDeclaration
	if decodeError := json.Unmarshal(raw, &declaration); decodeError != nil {
		return launchDeclaration{}, []string{"doesn't read as a launcher's entry: " + decodeError.Error()}, false
	}
	var problems []string
	if len(declaration.Runs) == 0 {
		problems = append(problems, "names nothing it runs")
	}
	for _, name := range declaration.Runs {
		if name == "" || strings.Contains(name, "adamic") {
			problems = append(problems, fmt.Sprintf("runs %q, which is no name of a program, or names adamic", name))
		}
	}
	if strings.TrimSpace(declaration.Why) == "" {
		problems = append(problems, "says no why")
	}
	return declaration, append(problems, launchTreeProblems(declaration.Tree)...), true
}

// launchTreeProblems is each reason a launcher's tree can't stand, none for a tree it doesn't hold.
func launchTreeProblems(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var entries []map[string]json.RawMessage
	if decodeError := json.Unmarshal(raw, &entries); decodeError != nil {
		return []string{"its tree isn't a list of {\"place\", \"trace\"}: " + decodeError.Error()}
	}
	var problems []string
	var seen []string
	for _, entry := range entries {
		var place string
		var trace string
		placeError := json.Unmarshal(entry["place"], &place)
		traceError := json.Unmarshal(entry["trace"], &trace)
		if len(entry) != 2 || placeError != nil || traceError != nil {
			problems = append(problems, "a tree entry is {\"place\", \"trace\"}, each a string, and nothing else")
			continue
		}
		switch {
		case !launchTreePlace.MatchString(place) || strings.HasSuffix(place, "/") || path.Clean(place) != place ||
			strings.HasPrefix(place, "../"):
			problems = append(problems, fmt.Sprintf(
				"tree place %q is no exact place: write an absolute path or a clean path in the source, never a bare "+
					"name or a glob",
				place,
			))
		case slices.Contains(launchTreeCompilers, path.Base(place)) || strings.Contains(path.Base(place), "adamic") ||
			strings.Contains(place, "pkg/tool/"):
			problems = append(problems, "tree place "+place+" is a compiler, which no launcher's tree may run")
		case !launchTraceJob.MatchString(trace):
			problems = append(problems, "tree place "+place+" cites no trace job, J- and seven letters and digits")
		case slices.Contains(seen, place):
			problems = append(problems, "tree place "+place+" is named twice")
		}
		seen = append(seen, place)
	}
	return problems
}
