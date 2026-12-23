package receipts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// Products are products' declared inputs, by the key each is kept under.
type Products map[string]build_cache.Inputs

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
		products[key] = inputs
	}
	return products, nil
}

// goModuleFiles are the files that say which modules go builds with. A product that names its modules is asked every
// one of the tree's whole, since which it reaches is go's to work out, and the check runs nothing.
var goModuleFiles = map[string]bool{"go.mod": true, "go.sum": true, "go.work": true, "go.work.sum": true}

// unfold asks what the product kept under key was made from, by what it declares, in place of working its key out
// again: its files, its folders whole, the files of its modules, and the same of each product it holds. Its flags and
// its tools' reports are the run's own words. A hash among them is of something the run read itself, since it made the
// declaration, but for a product it holds, whose key is a hash of tree files and is unfolded in its place.
//
// A go build's files are what go listed, and a file added to one of its folders is a new one, so it is asked those
// folders' names too.
func (judged *judging) unfold(key string, by string) {
	if judged.unfolded[key] {
		return
	}
	judged.unfolded[key] = true
	inputs, isKnown := judged.job.Products[key]
	if !isKnown {
		judged.refuse(RuleProduct, key, by)
		return
	}
	table := judged.job.Table
	isGo := strings.HasPrefix(inputs.Name, "go build ") || strings.HasPrefix(inputs.Name, "go test ")
	for _, declared := range inputs.Files {
		landed := table.Land(declared, true)
		for _, link := range landed.links {
			judged.asks(QuestionContent, link, by)
		}
		switch {
		case landed.outside != "" || table.Kind(landed.at) == EntryNothing:
			judged.refuse(RuleProduct, inputs.Name+" declares "+declared+", which git doesn't hold", by)
		case table.Kind(landed.at) == EntryFolder:
			judged.asks(QuestionUnder, landed.at, by)
		default:
			judged.asks(QuestionContent, landed.at, by)
			if isGo {
				judged.asks(QuestionNames, path.Dir(landed.at), by)
			}
		}
	}
	if inputs.Modules != nil {
		for name := range table.entries {
			if goModuleFiles[path.Base(name)] && table.Kind(name) == EntryFile {
				judged.asks(QuestionContent, name, by)
			}
		}
	}
	for _, flag := range inputs.Flags {
		held, isHeld := strings.CutPrefix(flag, "product ")
		if !isHeld {
			continue
		}
		judged.unfold(held[strings.LastIndex(held, " ")+1:], by)
	}
}
