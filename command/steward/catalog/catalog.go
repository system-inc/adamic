// Package catalog is verify's steps over the bug catalog, verify/catalog: each entry is a fix the compiler once
// needed, kept as an undo patch that puts the bug back, with the test that must catch it (verify/catalog/README.md).
// An entry only proves anything while its patch applies, so these steps hold the patches to the change.
//
//   - CatalogApply (apply.go): each undo patch whose target the change touches still applies at the candidate when
//     it applied at the base.
package catalog

// patchesDirectory holds the catalog's undo patches, one `<entry number>-<name>.patch` for each entry.
const patchesDirectory = "verify/catalog"

// patchesGlob names every undo patch, as a step declares what it reads.
const patchesGlob = patchesDirectory + "/*.patch"
