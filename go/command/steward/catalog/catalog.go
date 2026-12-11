// Package catalog is verify's steps over the bug catalog, go/command/steward/catalog/bugs: each entry is a fix the
// compiler once needed, kept as an undo patch that puts the bug back, with the test that must catch it
// (go/command/steward/catalog/bugs/README.md). An entry only proves anything while its patch applies, so these steps
// hold the patches to the change.
//
//   - CatalogApply (apply.go): each undo patch whose target the change touches still applies at the candidate when
//     it applied at the base.
//   - Catalog (check_script.go): the catalog's checker, check.sh, still parses as bash when the change touches the
//     catalog.
package catalog

// patchesDirectory is the bug catalog's directory: its undo patches, one `<entry number>-<name>.patch` for each entry,
// and its checker.
const patchesDirectory = "go/command/steward/catalog/bugs"

// patchesGlob names every undo patch, as a step declares what it reads.
const patchesGlob = patchesDirectory + "/*.patch"
