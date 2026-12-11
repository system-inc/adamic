# Use the existing require-call predicate

`RequireOrImportCall` already describes the identifier and readonly one-element
argument tuple in the fully adapted tree. The overload's additional writable
tuple intersection asks Adamic to represent a writable view over a
`NodeArray<Expression>`, which it refuses (#py82sgy, family 7 cause 2).

The adapter selects the bodyless `isRequireCall` declaration with literal
`true` as its second parameter's type. It pins the full before and after
declaration and its position between `isJSDocIndexSignature` and the boolean
overload and implementation.

## Callers

The compiler API resolved these 26 calls in the adapted checkout at Adamic
`b86767b7`, including 17 using literal `true`. The inventory includes the
harness and test runner, where it found no calls.

- `src/compiler/utilities.ts:3892` (literal `true`)
- `src/compiler/utilities.ts:3902` (literal `true`)
- `src/compiler/utilities.ts:4354` (literal `true`)
- `src/compiler/utilities.ts:4391`
- `src/compiler/utilities.ts:10220` (literal `true`)
- `src/compiler/utilities.ts:12015`
- `src/compiler/utilities.ts:12311`
- `src/compiler/utilities.ts:12338`
- `src/compiler/binder.ts:3598`
- `src/compiler/checker.ts:38050` (literal `true`)
- `src/compiler/checker.ts:41743` (literal `true`)
- `src/compiler/checker.ts:50325`
- `src/compiler/program.ts:975`
- `src/services/utilities.ts:2567`
- `src/services/suggestionDiagnostics.ts:121` (literal `true`)
- `src/services/suggestionDiagnostics.ts:148` (literal `true`)
- `src/services/suggestionDiagnostics.ts:151` (literal `true`)
- `src/services/refactors/moveToFile.ts:460` (literal `true`)
- `src/services/refactors/moveToFile.ts:862` (literal `true`)
- `src/services/refactors/moveToFile.ts:1018` (literal `true`)
- `src/services/codefixes/convertToEsModule.ts:121`
- `src/services/codefixes/convertToEsModule.ts:224` (literal `true`)
- `src/services/codefixes/convertToEsModule.ts:261` (literal `true`)
- `src/services/codefixes/convertToEsModule.ts:265` (literal `true`)
- `src/services/codefixes/convertToEsModule.ts:327` (literal `true`)
- `src/services/codefixes/requireInTs.ts:78` (literal `true`)

## Checks

`test.cjs` reads this adapter's own snapshots and checks exact replay, a
no-write second application, and refusal of a duplicate match, moved
declaration, half-applied declaration, and mixed line endings. It compares the
emitted `utilities.ts` JavaScript and `stripInternal` declarations byte for byte.
All three declarations carry `@internal`.

The full-tree comparison checks stock tsc with its project config and the
Adamic strict profile, including the harness and test runner. It also compares
the bundled public `typescript.d.ts` and repeats the full apply from a separate
cold product store.

```sh
NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-correctness-require-call-overload/test.cjs APPLIED_TREE
```
