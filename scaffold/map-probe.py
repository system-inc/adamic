"""map-probe.py <tree>: the scaffold over v7: the floor keeps every site it judged, and a command that says, for every
package, each start the floor sees, its judgment, and who keys wide once the map lets go. Never landed."""
import sys
tree = sys.argv[1] + '/'
def edit(name, old, new):
    text = open(tree + name).read()
    if text.count(old) != 1: sys.exit(name + ': ' + old[:80])
    open(tree + name, 'w').write(text.replace(old, new))
floor = 'go/command/steward/unit_key/build_floor/'
edit(floor + 'verdict.go', '	RunsGo []Site `json:"runsGo"`\n', '	RunsGo []Site `json:"runsGo"`\n	// Every is a scaffold: each site the unit\'s closure holds, as walked, with its judgment.\n	Every []JudgedSite `json:"-"`\n')
edit(floor + 'verdict.go', 'package build_floor\n', '''package build_floor

import "github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"

// A JudgedSite is a scaffold: a walked site, where it is and why it would key the unit wide, "" when it's covered.
type JudgedSite struct {
	Site   build_sites.Site
	File   string
	Why    string
	Listed string
}
''')
edit(floor + 'floor.go', '''			if why == "" {
				continue
			}
			where.Why = why
''', '''			listed := ""
			if why != "" {
				_, ruled := floor.baseline.ruling(reading.ImportPath, site)
				switch {
				case ruled:
					listed = "ruled"
				case floor.baseline.Holds(reading.ImportPath, site):
					listed = "held"
				case floor.baseline.Shadows(reading.ImportPath, site):
					listed = "shadowed"
				}
			}
			verdict.Every = append(verdict.Every, JudgedSite{Site: site, File: where.File, Why: why, Listed: listed})
			if why == "" {
				continue
			}
			where.Why = why
''')
import os
os.makedirs(tree + 'go/command/steward/unit_key/cmd/map_starts', exist_ok=True)
open(tree + 'go/command/steward/unit_key/cmd/map_starts/main.go', 'w').write('''// Command map_starts is a scaffold, never landed: every start the floor sees in each package, and who keys wide under a
// map with the packages named on the command line let go, a comma between two, `all` for every package but the
// compiler's own folders.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

type start struct {
	File      string   `json:"file"`
	Line      int      `json:"line"`
	Function  string   `json:"function"`
	Call      string   `json:"call"`
	Kind      string   `json:"kind"`
	Program   string   `json:"program"`
	Targets   []string `json:"targets,omitempty"`
	Owner     string   `json:"owner,omitempty"`
	Arguments []string `json:"arguments,omitempty"`
	Unknown   string   `json:"unknown,omitempty"`
	Why       string   `json:"why,omitempty"`
	Listed    string   `json:"listed,omitempty"`
}

func must(failure error) {
	if failure != nil {
		fmt.Fprintln(os.Stderr, "FAIL", failure)
		os.Exit(1)
	}
}

func text(value build_sites.Value) string {
	switch {
	case value.Self:
		return "SELF"
	case value.Built:
		return "BUILT"
	case value.Known:
		return value.Text
	case value.Tail:
		return "…/" + value.Text
	case value.Why == "":
		return ""
	}
	return "UNREAD " + value.Why
}

func main() {
	root, rootError := os.Getwd()
	must(rootError)
	read := func(name string) []byte {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		must(readError)
		return content
	}
	executors, order := read(reads_lines.ExecutorsPath), read(unit_key.ProductOrderPath)
	open := func(free func(string) bool) *unit_key.Keyer {
		var compilerMap map[string]any
		must(json.Unmarshal(read(compiler_census.MapPath), &compilerMap))
		packages := compilerMap["packages"].(map[string]any)
		for name := range packages {
			if free(name) && !slices.Contains(compiler_census.Compiler, name) {
				delete(packages, name)
			}
		}
		content, marshalError := json.Marshal(compilerMap)
		must(marshalError)
		keyer, openError := unit_key.Open(root, closure.RunCommand, unit_key.Policy{
			BaseExecutors: executors, CandidateExecutors: executors, BaseCompilerMap: content,
			CandidateCompilerMap: content, BaseProductOrder: order, CandidateProductOrder: order,
		})
		must(openError)
		return keyer
	}
	shared := unit_key.Shared{Floor: unit_key.FloorNone, Tools: map[string]string{"measure": "measure"}, GateInputs: "measure"}
	out := map[string]any{}
	starts := map[string][]start{}
	for _, run := range []struct {
		name string
		free func(string) bool
	}{
		{"today", func(string) bool { return false }},
		{"let go", func(name string) bool { return true }},
	} {
		keyer := open(run.free)
		wide := map[string][]string{}
		for _, importPath := range keyer.Packages() {
			name := strings.TrimPrefix(importPath, keyer.Module()+"/")
			result, keyError := keyer.Key(shared, unit_key.Unit{Package: importPath})
			must(keyError)
			if len(result.Wide) > 0 {
				wide[name] = result.Wide
			}
			if run.name != "today" {
				continue
			}
			for _, judged := range result.BuildSites.Every {
				site := judged.Site
				each := start{File: judged.File, Line: site.Line, Function: site.Function, Call: site.Call,
					Kind: site.Kind, Program: text(site.Program), Owner: text(site.Owner), Unknown: site.Unknown,
					Why: judged.Why, Listed: judged.Listed}
				for _, target := range site.Targets {
					each.Targets = append(each.Targets, text(target))
				}
				for _, argument := range site.Arguments {
					each.Arguments = append(each.Arguments, text(argument))
				}
				starts[name] = append(starts[name], each)
			}
		}
		out[run.name] = wide
		fmt.Fprintf(os.Stderr, "%s: %d packages, %d wide\\n", run.name, len(keyer.Packages()), len(wide))
	}
	out["starts"] = starts
	must(json.NewEncoder(os.Stdout).Encode(out))
}
''')
