# Mutants for the extension claim (#8pmeaj0)

Each is one edit, run on a house box, then put back. The rows in `extension_claim_test.go` are named by their
subtest; the conformance cases are `internal/conformance/testdata/imports/`, run by TestEveryCaseKeepsTheSpecsPromise.

| Mutant | Edit | Red |
|---|---|---|
| No refusal of a host import | extension_claim.go, `extensionClaimBreak`: `return importHost` made `return importKept` | TestAnAdamicFileImportsOnlyWhatIsProven's static, bare, type only, re-export, type re-export and require rows; TestExtensionClaimBreakReadsTheSpecifier's node:fs, fs and adamic/x rows; TestLowerRefusesAnAdamicFilesNodeImport; TestFirstLinkNamesEveryImportThatBreaksTheClaim; the case a_imports_node.a, which lowers |
| No refusal of a `.ts` import | extension_claim.go, `extensionClaimBreak`: `return importTypeScript` made `return importKept` | TestAnAdamicFileImportsOnlyWhatIsProven's import-equals and dynamic import rows, and its first in source order row, which then stops at the node: import on line 3; TestExtensionClaimBreakReadsTheSpecifier's .ts, .d.ts, .tsx, .mts and .cts rows; the case a_imports_ts.a, which lowers |
| No refusal of another file kind | extension_claim.go, `extensionClaimBreak`: the last `return importOtherFile` made `return importKept` | TestAnAdamicFileImportsOnlyWhatIsProven's a .js naming a .ts row; TestExtensionClaimBreakReadsTheSpecifier's ./x.js and ./x.json rows. No conformance case holds this one |
| No refusal of an extensionless import | extension_claim.go, `extensionClaimBreak`: `return importExtensionless` made `return importKept` | every row of TestEveryRelativeImportCarriesItsFilesExtension; TestExtensionClaimBreakReadsTheSpecifier's ./x, ./area.v2/x, ., .., ./ and ../x/ rows; the case extensionless.ts, which lowers |
| A `.a` import refused | extension_claim.go, `extensionClaimBreak`: `!claimed \|\| extension == ".a"` made `!claimed` | TestWhatEachExtensionMayImportIsKept's a .a imports adamic and a .a row; TestExtensionClaimBreakReadsTheSpecifier's ./x.a and ../area/x.a rows; the case a_imports_a.a, which is refused |
| Re-exports not read | extension_claim.go, `importSpecifier`: `ast.KindExportDeclaration` dropped from the first case | TestAnAdamicFileImportsOnlyWhatIsProven's re-export and type re-export rows |
| Import-equals not read | extension_claim.go, `importSpecifier`: the `ast.KindImportEqualsDeclaration` case dropped | TestAnAdamicFileImportsOnlyWhatIsProven's import-equals row |
| import() not read | extension_claim.go, `importSpecifier`: `ast.IsImportCall(node) \|\| ` dropped | TestAnAdamicFileImportsOnlyWhatIsProven's dynamic import row |
| require() not read | extension_claim.go, `importSpecifier`: ` \|\| ast.IsRequireCall(node, false)` dropped | TestAnAdamicFileImportsOnlyWhatIsProven's require row |
| A trapped unit judged again | extension_claim.go, `extensionClaimRefusal`: the `l.firstLinkTrapped[node]` test and its `return false` dropped | TestFirstLinkNamesEveryImportThatBreaksTheClaim: the second row is line 1's again, with no unit |
| Lowering never asks | lower.go, `lowerWithElementKey`: the `lowering.extensionClaims()` statement dropped | TestLowerRefusesAnAdamicFilesNodeImport; TestAnAdamicFileReachedOnlyByTypeIsJudged; TestADynamicImportInAnAdamicFileIsRefusedFirst; TestFirstLinkNamesEveryImportThatBreaksTheClaim, which finds no row; the cases a_imports_node.a, a_imports_ts.a and extensionless.ts |
| The entry alone judged | extension_claim.go, `extensionClaims`: `l.program.SourceFiles()` made `l.program.Files()` | TestAnAdamicFileReachedOnlyByTypeIsJudged, which lowers; TestADynamicImportInAnAdamicFileIsRefusedFirst, which reads moduleOrder's NotYet |
| Judged after moduleOrder | lower.go, `lowerWithElementKey`: the `lowering.extensionClaims()` statement moved after `lowering.moduleOrder(entry)` | TestADynamicImportInAnAdamicFileIsRefusedFirst, which reads the dynamic import() NotYet |
| A first-link lowering stopped by the claim | extension_claim.go, `extensionClaims`: `if !l.firstLinkTraps {` made `if true {` | TestFirstLinkNamesEveryImportThatBreaksTheClaim, whose lowering returns the first refusal |
| A renamed file named `.a` again | once the rename wave has landed and TestNoAdamicFileImportsNodeOrTypeScript is green: one file the wave renamed `.ts` because it imports `node:`, `git mv` back to its `.a` name | TestNoAdamicFileImportsNodeOrTypeScript, listing that file under the node: imports |

TestNoAdamicFileImportsNodeOrTypeScript is red on the tree it lands on, by design: it lists every `.a` the rename wave
(#0d9wzg8) has to move, and turns green when the wave is done.
