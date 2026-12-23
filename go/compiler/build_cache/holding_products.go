package build_cache

import (
	"fmt"
	"slices"
)

// HoldingProducts is inputs for a product whose build reads others, given by the inputs each is keyed by: a flag holds
// each one's key in the tree at root, so whatever moves another product's key moves this one's. A key says nothing of a
// product its build reads, and files named by hand in the other's place fall behind it: a go build's files are what go
// lists, and a new import adds one with no edit to the recipe that reads the binary.
func HoldingProducts(root string, inputs Inputs, read ...Inputs) (Inputs, error) {
	inputs.Flags = slices.Clone(inputs.Flags)
	for _, other := range read {
		var key string
		var keyError error
		keying(func() { key, keyError = Key(root, other) })
		if keyError != nil {
			return Inputs{}, fmt.Errorf("the key of %s, which %s reads: %w", other.Name, inputs.Name, keyError)
		}
		inputs.Flags = append(inputs.Flags, "product "+other.Name+" "+key)
	}
	return inputs, nil
}
