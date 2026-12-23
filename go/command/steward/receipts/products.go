package receipts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// ReadProducts are the products kept in cache whose declared inputs its records hold. A record doesn't say its
// product's key, so keyOf works it out from the record on the tree the products were built on, and one that keys no
// product there is another tree's and is left out. It is how a recording's products are read back, beside the
// recording and never as a receipt is checked.
func ReadProducts(cache string, keyOf func(record []byte) (string, error)) (Products, error) {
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
		// The fields of build_cache.Inputs that say what a product was made from. Of its modules only whether it names
		// any is asked, so what they are isn't read.
		var declared struct {
			Name    string
			Files   []string
			Flags   []string
			Modules *struct{}
		}
		if decodeError := json.Unmarshal(contents, &declared); decodeError != nil {
			return nil, fmt.Errorf("%s: %w", record, decodeError)
		}
		key, keyError := keyOf(contents)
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
		products[key] = Product{declared.Name, declared.Files, declared.Flags, declared.Modules != nil}
	}
	return products, nil
}
