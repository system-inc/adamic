This JavaScript-changing adaptation is a plain `const` copy of a read, a shape Adamic ruled on Nov 22 2026 (#bbssdcy, 20:50:45Z), applied to the tail pass's family 126; Compiler accepts the head after its review and census, under the widened split.

All three cases initially share switch scope. Scope each new const within its case and preserve the separately existing second type-reference read and resolution call.

Ruling 50

> - **Postfix `!` in `.ts` is an inserted check (operand evaluated once, only null and undefined rejected, the original value returned, panic `non-null assertion failed: <expression> is null or undefined`, exit 70, counted) unless a narrowing already proves presence; in `.a`, `!` stays refused.** Check in .ts, Refuse in .a. Oct 8 2026, @system_adamic; source: #bw3xg7c (t4xajgcc, item 1; 4jzgk4p1) / documentation/escape-hatches.md:1405-1411,1459. Spec: What's refused in 0.1 (row non-null `!`); Decisions for Kirk, 4 (both still say refused; see Open questions). Test: go/tests/oracle/non_null_checked_test.go:23 TestCheckedNonNullTypeScript; go/compiler/lower/lower_test.go:113 (the `.a` refusal); go/tests/oracle/non_null_checked_test.go:138 TestCheckedNonNullAdamicRefusal; cohere/internal/lint/rules/typescript/no_non_null_assertion_test.go:14.

Ruling 64

> - **An indexed read gives `T | undefined` (`noUncheckedIndexedAccess`), and reads at 3, -1, 1.5, NaN, -0 and 2^53 hold `undefined` as on Node.** Meaning. Oct 5 2026, Kirk; source: #8vpywxp. Spec: Compiler options; The standard library for 0.1 (Array, String). Test: go/compiler/load/load_test.go:107; go/tests/oracle/oracle_test.go:206 (`indexing.a`).

Ruling 165

> - **An assignment expression's value is its right side's value, and the right side's proofs (membership, narrowing, definedness) carry to the result.** Meaning. Oct 8 2026, @system_adamic; source: #bw3xg7c (0xj3wz00), #y5qmkr3 (item 5). Spec: What's in, Values and statements (narrowing by assignment).

All three are unbraced `case` clauses in `getReferencedFileLocation` at the pin. The checked source bindings are `({ pos, end } = file.referencedFiles[index]!);` at 1218, `({ pos, end } = file.typeReferenceDirectives[index]!);` at 1221 and `({ pos, end } = file.libReferenceDirectives[index]!);` at 1225. All three receive a block and an identically named, block-local `referencedRange`. The type-reference case retains its separate existing read for resolution. The clauses belong to the one direct `switch (kind)` in the function.

## Edited clauses

Before

```ts
        case FileIncludeKind.ReferenceFile:
            ({ pos, end } = file.referencedFiles[index]!);
            break;
        case FileIncludeKind.TypeReferenceDirective:
            ({ pos, end } = file.typeReferenceDirectives[index]!);
            packageId = program.getResolvedTypeReferenceDirectiveFromTypeReferenceDirective(file.typeReferenceDirectives[index]!, file)?.resolvedTypeReferenceDirective?.packageId;
            break;
        case FileIncludeKind.LibReferenceDirective:
            ({ pos, end } = file.libReferenceDirectives[index]!);
            break;
```

After

```ts
        case FileIncludeKind.ReferenceFile: {
            const referencedRange = file.referencedFiles[index]!;
            ({ pos, end } = referencedRange);
            break;
        }
        case FileIncludeKind.TypeReferenceDirective: {
            const referencedRange = file.typeReferenceDirectives[index]!;
            ({ pos, end } = referencedRange);
            packageId = program.getResolvedTypeReferenceDirectiveFromTypeReferenceDirective(file.typeReferenceDirectives[index]!, file)?.resolvedTypeReferenceDirective?.packageId;
            break;
        }
        case FileIncludeKind.LibReferenceDirective: {
            const referencedRange = file.libReferenceDirectives[index]!;
            ({ pos, end } = referencedRange);
            break;
        }
```

## Output gate

The witness permits the selected list's indexed get and the element's `pos` and `end` gets in that order. Each list has a distinct range. The type-reference case then permits a second indexed get and a resolver call with the second element and the source file by identity. Its result contributes package ID `pkg`. Every proxy logs every operation. A get uses `list:index` on a list and `list.<key>` on an element, with `typeReferenceDirectives.second.<key>` for the second type reference. Other operations use `list:operation` on lists and `label.operation` on elements, appending `:<key>` for keyed operations. Each run compares the entire one-level own state of every retained fixture object, including own descriptors, extensibility and prototype. Reads of plain own fields on `file`, `program`, `FileIncludeKind`, and the VM context are unlogged, and their own state is compared after each run. The comparison is one level deep and uses object identity for descriptor values, accessors, and prototypes. It excludes the own state of shared prototypes such as `Object.prototype`, `Array.prototype`, and `Function.prototype`, including changes reached through an ordinary record such as `file.constructor`. The fixture creates a fresh resolver result and does not retain it. TypeScript may return a cached resolution (stock `program.ts:2000` to `:2009`). Both clauses keep the incoming adapted resolver line byte for byte (`adapt.cjs:20` and `:21`): its `file.typeReferenceDirectives[index]!` assertion comes from `32-indexed-reads-program` (its row `program.ts:1212:93`), stock TypeScript's line has none, and the assertion is erased in the emitted JavaScript. The expected trace bounds the clause operations this witness checks.

The exception class and point of the throw stay the same, after one index read and before either field read. Only the quoted name differs. That is within the widened split: "thrown errors" means which error, of which class, at which point, never the engine's message text (Compiler's reading on #g871ww1, Nov 25, applied to this head in her accept on #zfacxbz, Nov 28). The text below is V8's, not tsc's.

| List                      | Before                                                                                           | After                                                                        |
| ------------------------- | ------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------- |
| `referencedFiles`         | `Cannot destructure property 'pos' of 'file.referencedFiles[index]' as it is undefined.`         | `Cannot destructure property 'pos' of 'referencedRange' as it is undefined.` |
| `typeReferenceDirectives` | `Cannot destructure property 'pos' of 'file.typeReferenceDirectives[index]' as it is undefined.` | `Cannot destructure property 'pos' of 'referencedRange' as it is undefined.` |
| `libReferenceDirectives`  | `Cannot destructure property 'pos' of 'file.libReferenceDirectives[index]' as it is undefined.`  | `Cannot destructure property 'pos' of 'referencedRange' as it is undefined.` |
