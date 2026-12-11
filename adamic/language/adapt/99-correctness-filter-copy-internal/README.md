# Copy two internal filter results

Task #ev14ch9, engine 5, lane e5-filter37. Replace the two overload-3 calls in
`getStaticPropertiesAndClassStaticBlock` and `getInitializedVariables` with
function-local push loops. Each loop binds the source once and calls the original predicate once per element in order.
The for-of loop is equivalent here because the predicates only inspect kind, static flags, or initializer presence and never write the array, so its length stays fixed (upstream `transformers/utilities.ts:593` and `:618`, and `utilities.ts:8024`). The two
static signatures and the functions' return declarations are unchanged.

This is JavaScript-changing. An all-pass input, including an empty NodeArray,
previously returned the source array. The new result has a fresh identity and
omits NodeArray's `pos`, `end`, `hasTrailingComma` and `transformFlags`. If any
element fails, the old result is already a plain array. The public decorator
and modifier paths remain outside this adapter.

The stock checker reader audit in READERS.md lists all eight calls
and the two retention windows. The class-expression transform visits class
members while the result is live. Its visitor reuses an unchanged list and
builds a new list on change. The ES2017 empty-result branch reads the first
source declaration's name before returning, and that conversion works on the
name and any nested binding elements. Neither window writes the source array's
elements or the retained array. The factory's existing metadata fallback is
documented in the audit.

Records this page linked were removed from the tree on Dec 7 and are kept in git history before that date.

The adapter matches both owners by declaration count, order, exact text and
SHA-256. It rejects mixed line endings inside an owner span. Earlier adapters
already produce mixed line endings elsewhere in the enclosing files. The static pin covers both overloads and the implementation. Run
`NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-correctness-filter-copy-internal/test.cjs APPLIED_TREE`
to execute the exact before and after snapshots with stock TypeScript leaf helpers. The test covers ordered
element identity, result identity, and NodeArray metadata for all-pass, empty,
all-fail and mixed cases. It plants a skip-last bound in each emitted function
and requires the same comparator to reject it.

The whole-lane allocation, alias and observation count is owed on the build
machines. No lane gate result is claimed by this adaptation.
