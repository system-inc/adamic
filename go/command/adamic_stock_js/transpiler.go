package main

import (
	"encoding/json"
	"fmt"
)

// transpiler answers each source handed it as the JavaScript it emits, in the order handed.
type transpiler func(sources []fileSource) ([]fileSource, error)

// nodeTranspiler is the transpiler transpile.cjs's emit mode runs, with the adapted tree's src/tsconfig-base.json
// for its options, in runs of at most batchBytes of source each. It says on report which typescript it ran.
func nodeTranspiler(script nodeScript, tree string, report func(version string)) transpiler {
	return func(sources []fileSource) ([]fileSource, error) {
		var emitted []fileSource
		for _, bound := range batches(len(sources), func(index int) int { return len(sources[index].Text) }) {
			input, encodeError := json.Marshal(sources[bound[0]:bound[1]])
			if encodeError != nil {
				return nil, encodeError
			}
			output, runError := script.run("emit", []string{tree}, "sources.json", input)
			if runError != nil {
				return nil, runError
			}
			var answered struct {
				TypeScript string       `json:"typescript"`
				Emitted    []fileSource `json:"emitted"`
			}
			if decodeError := json.Unmarshal(output, &answered); decodeError != nil {
				return nil, fmt.Errorf("transpile.cjs emit answered nothing to read: %w", decodeError)
			}
			report(answered.TypeScript)
			emitted = append(emitted, answered.Emitted...)
		}
		return emitted, nil
	}
}
