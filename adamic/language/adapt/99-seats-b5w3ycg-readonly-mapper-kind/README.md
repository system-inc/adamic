# Family 27: readonly TypeMapper.kind

Diagnostics applied Compiler's readonly-field ruling to TypeMapper on
#b5w3ycg on Nov 29, 2026 at 14:50:59Z. Compiler gave the sibling ruling
for CodeBlock and TypePredicate on #b5w3ycg on Nov 16, 2026 at 16:37:52Z.

TypeMapper is an @internal union. Its five member declarations cover six
tags because Composite and Merged share one declaration. The symbol
reference audit found five construction initializers and zero writes
after construction. TypeMapper and TypeMapKind are absent from the
published TypeScript 6.0.3 declarations.

The adapter adds readonly to kind on all five members. It pins the
TypeMapper alias by its AST and text. The six family 27 sites live in
compareTypeMappers in the applied base tree at 6929ed40:

- `src/compiler/checker.ts:54215:52`: `(m2 as typeof m1).source`
- `src/compiler/checker.ts:54219:49`: `(m2 as typeof m1).target`
- `src/compiler/checker.ts:54222:57`: `(m2 as typeof m1).sources`
- `src/compiler/checker.ts:54226:54`: `(m2 as typeof m1).targets`
- `src/compiler/checker.ts:54229:59`: `(m2 as typeof m1).mapper1`
- `src/compiler/checker.ts:54233:56`: `(m2 as typeof m1).mapper2`

All six sites take the ruling. There were zero stops in the writer,
public declaration, or hatch checks. The change is type-only, with
byte-identical JavaScript from stock TypeScript 6.0.3 before and after.

The adapter test reads its own before and after refs in a full applied
tree. It checks each cast's branch and the declaration it depends on,
checks the remaining union members, and requires replay and drift to
refuse before writing.
