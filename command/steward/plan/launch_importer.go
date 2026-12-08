package plan

import (
	"go/types"
	"path"
)

// launchImporter hands go/types each import of one file as an empty package, named by the name its files declare
// (launchHouse.importNames), so every `name.Member` of the file resolves to the import it names, shadowing and all,
// without reading what the import declares. A path it doesn't hold is named by its last element.
type launchImporter map[string]string

// Import is the empty package at importPath, marked complete, since go/types declares no import it's handed
// incomplete.
func (names launchImporter) Import(importPath string) (*types.Package, error) {
	name, named := names[importPath]
	if !named || name == "" {
		name = path.Base(importPath)
	}
	imported := types.NewPackage(importPath, name)
	imported.MarkComplete()
	return imported, nil
}
