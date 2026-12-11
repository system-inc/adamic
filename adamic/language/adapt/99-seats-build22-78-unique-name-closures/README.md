# Scoped async super helper text

Adamic ruled on family 78 at 21:49Z on Nov 22, 2026 in #bbssdcy.
Compiler is the accepter under Adamic's widened split after its review and
census. The governing row is `documentation/rulings.md:398`. In the split's applied
tree the sites are `src/compiler/factory/emitHelpers.ts:1471:11` and
`:1479:11`. The two scoped async super helpers close over the printer's
`uniqueName` callback and ask for `"_superIndex"` once per rendering. The
ordinary templates retain the tagged templates' cooked head and tail bytes.

The adapter also gives `helperString` the first parameter `input:
readonly string[]` in place of `TemplateStringsArray` (#py82sgy cause 5).
The body reads only `input[i]` and `input.length`, so the JavaScript is
unchanged. Correctness measured it alone in full mode on one file
(J-05260nd): the site list lost both stops at `emitHelpers.ts:717` (the
boundary at `:717:1` and the `TemplateStringsArray` stop at `:717:23`)
and gained none. The job exits 1 at `units-compare`'s guard, since its
base holds 83 units, under the 1,000-unit floor, so it is a site compare,
not a unit compare. The census by unit, entry J-1s0tnnm and directory
J-0zwwqe5, shows 0 units newly stopping and `helperString`'s unit
cleared off `:717:23`.

Run the test on a tree written by `adamic/language/apply.sh`. It reads this adapter's
before and after snapshots from its `refs/stage3/` refs, renders both helpers
twice with a stateful callback beside the original, and runs both versions
through the stock printer, in a file that already binds `_superIndex`. It
also checks the adapter's byte-exact replay and its refusals on partly
adapted input, a second substitution, and a changed `helperString` body,
which the adapter pins by its node text before any write and on replay.
The pin holds both declaration texts and checks that each matches its sites.
The test holds the after declaration to the before one with only the first
parameter's type replaced, and adapts a copy whose declaration follows both
sites.

```sh
NODE_PATH="$PWD/adamic/language/api/node_modules" node \
    adamic/language/adapt/99-seats-build22-78-unique-name-closures/test.cjs \
    '<applied tree>'
```
