# Method destructuring diagnostic mutants

All four mutants were run through Go overlays and restored by running without
an overlay. No mutant changes remain in the production files.

| Mutant                                                                                                       | Mutated site                                         | Red test and assertion                                                                                                                                                                                                                                      |
| ------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Restore the old Fix, `call it on its receiver or wrap that call in an arrow; destructuring would lose this`. | `go/compiler/lower/lowering_collections.go:597`      | `TestMethodDestructuringFix` (variable and parameter, `.a` and `.ts`), `method_destructuring_test.go:24`; `TestEveryCaseKeepsTheSpecsPromise/classes/method_destructuring.a`, `go/internal/conformance/conformance_test.go:206`. Both reject the old words. |
| Also refuse a function-typed property by testing its call signatures beside SymbolFlagsMethod.               | `go/compiler/lower/lowering_collections.go:596`      | `TestEveryCaseKeepsTheSpecsPromise/classes/method_destructuring_property_fix.a`, `go/internal/conformance/conformance_test.go:206`: the promised lowering instead refuses at `method_destructuring_property_fix.a:5:9`.                                     |
| Clear the class-method-origin stop (`found = nil`), making erasedMethodField return nil.                     | `go/compiler/lower/lowering_iteration_origin.go:102` | `TestThisReadingMethodInFunctionPropertyDoesNotLower` (declaration, parameter pattern across a call, and plain read across a call, each in `.a` and `.ts`), `method_destructuring_test.go:64` (current assertion line): `got <nil>`.                        |
| Skip the literalMethod arm instead of recording its stop.                                                    | `go/compiler/lower/lowering_iteration_origin.go:90`  | `TestThisReadingMethodInFunctionPropertyDoesNotLower/literal.a` and `/literal.ts`, `method_destructuring_test.go:64`: `this-reading method behind a function-typed property must stop, got <nil>`.                                                          |

The old-Fix logs are `mutant-old-unit.log` and `mutant-old-conformance.log`;
the other logs are `mutant-property.log` and `mutant-origin.log`, all under
`/workspace/scratch/c3kwkwk/`. Each command exited 1 for its asserted failure.
The unmutated pin command passed before and after these runs.

The class-method-origin mutant was rerun with both call-crossing cases. All six
subtests went red with `got <nil>`; see `call-mutant.log` in the same scratch
directory. Without the overlay, both new cases stopped before lowering, and the
full pin file and conformance package passed again.

The literal-method mutant used `return candidate.ForEachChild(visit)` in place
of its stop and went red in both extensions; see `literal-first-mutant.log`
in the same scratch directory. The unmutated literal-first probe stopped in
both extensions. The pin file and conformance package passed after restoration.

## Ruling 16 B

These unapplied patches are for Loom after review. The rows identify the
assertions expected to fail. Each uses the new provider proof at the head.

| Patch                            | Change                                                                                   | Expected red                                                                                                                                                                       |
| -------------------------------- | ---------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| wrong-function-declaration.patch | A declaration with no this reference counts as detachable.                               | TestMethodDestructuringProviderRefusals/function-declaration, method_destructuring_test.go:117                                                                                     |
| wrong-skip-views.patch           | A function-typed alias hides its literal provider.                                       | TestMethodDestructuringProviderRefusals/view, method_destructuring_test.go:117                                                                                                     |
| wrong-library-member.patch       | Ignore the inherited array providers.                                                    | TestMethodDestructuringProviderRefusals/library-to-string-push and /library-push-parameter, method_destructuring_test.go:117                                                       |
| wrong-class-method.patch         | Count a class prototype as detachable.                                                   | TestMethodDestructuringFix and TestMethodDestructuringProviderRefusals/class-method, method_destructuring_test.go:30 and :117                                                      |
| wrong-getter-as-method.patch     | Judge a getter's kind instead of its returned closure.                                   | TestDetachableMethodDestructuringAgrees/getter, ../../tests/oracle/method_destructuring_test.go:26                                                                                 |
| wrong-declaration-symbol.patch   | Resolve the declaration name with the shorthand-unaware symbol lookup.                   | TestReferenceWalksResolveShorthandNames, value_symbol_test.go:75 (read, unrun)                                                                                                     |
| wrong-generator-direct.patch     | Read generator and async return statements as the result of the call.                    | TestDestructuredMethodDirectFunction, method_destructuring_test.go:140                                                                                                             |
| wrong-this-parameter-index.patch | Count the explicit this parameter as a positional argument.                              | TestDestructuredMethodThisParameter, method_destructuring_test.go:160                                                                                                              |
| wrong-write-scan-off.patch       | Skip all modules in the write scan so a declaration can replace an arrow through a view. | TestMethodDestructuringProviderRefusals/write-through-view, /write-variable-source and /write-element-view, method_destructuring_test.go:117. The object-assign row stops earlier. |
| wrong-element-key.patch          | Ignore a string-key write naming the field.                                              | TestMethodDestructuringProviderRefusals/write-element-view, method_destructuring_test.go:117 (read, unrun)                                                                         |
