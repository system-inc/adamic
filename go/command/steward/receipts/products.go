package receipts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A Product is what one product's recipe declares that a tree can answer for: its name, its files and folders, its
// flags, which hold the products it's made from, and whether it names the modules it reaches.
type Product struct {
	Name         string
	Files        []string
	Flags        []string
	NamesModules bool
}

// Products are products by the key each is kept under.
type Products map[string]Product

// ReadProducts are the products kept in cache whose declared inputs its records hold, each keyed on the tree at root,
// which must be the one they were built on: a record whose inputs key no product there is another tree's and is left
// out. It is how a recording's products are read back, beside the recording and never as a receipt is checked.
func ReadProducts(cache string, root string) (Products, error) {
	records, globError := filepath.Glob(filepath.Join(cache, "local", "*.json"))
	if globError != nil {
		return nil, globError
	}
	products := Products{}
	for _, record := range records {
		contents, readError := os.ReadFile(record)
		if readError != nil {
			return nil, readError
		}
		var inputs build_cache.Inputs
		if decodeError := json.Unmarshal(contents, &inputs); decodeError != nil {
			return nil, fmt.Errorf("%s: %w", record, decodeError)
		}
		key, keyError := build_cache.Key(root, inputs)
		if keyError != nil {
			continue
		}
		_, statError := os.Stat(filepath.Join(cache, "local", key))
		if errors.Is(statError, os.ErrNotExist) {
			continue
		}
		if statError != nil {
			return nil, statError
		}
		products[key] = Product{inputs.Name, inputs.Files, inputs.Flags, inputs.Modules != nil}
	}
	return products, nil
}
