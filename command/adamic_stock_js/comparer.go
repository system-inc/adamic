package main

import (
	"encoding/json"
	"fmt"
)

// comparer answers each pair of emitted JavaScript handed it, in the order handed, with every place the two differ in
// meaning, none for a pair that means the same.
type comparer func(pairs []filePair) ([]fileComparison, error)

// nodeComparer is the comparer transpile.cjs's compare mode runs: both sides parsed by tsc's parser and their trees
// compared node by node, so what only the printer's choices tell apart is the same, in runs of at most batchBytes of
// JavaScript each.
func nodeComparer(script nodeScript) comparer {
	return func(pairs []filePair) ([]fileComparison, error) {
		var compared []fileComparison
		size := func(index int) int { return len(pairs[index].Before) + len(pairs[index].After) }
		for _, bound := range batches(len(pairs), size) {
			input, encodeError := json.Marshal(pairs[bound[0]:bound[1]])
			if encodeError != nil {
				return nil, encodeError
			}
			output, runError := script.run("compare", nil, "pairs.json", input)
			if runError != nil {
				return nil, runError
			}
			var answered struct {
				Compared []fileComparison `json:"compared"`
			}
			if decodeError := json.Unmarshal(output, &answered); decodeError != nil {
				return nil, fmt.Errorf("transpile.cjs compare answered nothing to read: %w", decodeError)
			}
			compared = append(compared, answered.Compared...)
		}
		return compared, nil
	}
}
