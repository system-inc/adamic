# Family 79 in formatComparator

In `src/compiler/semver.ts:452:37` of the adapted TypeScript 6.0.3 tree,
the second interpolation in `formatComparator` calls
`comparator.operand.toString()`. The only producer is `createComparator`.
The checker resolves 17 calls, four in `parseHyphen` and thirteen in
`parseComparator`. They pass a freshly constructed `Version` from `parsePartial`,
`Version.increment` or `Version.with`, or the class's `Version.zero`.
The instances have no `Symbol.toPrimitive` and use the class's
string-returning `toString`. The direct call invokes the same method
that Node selects from the original template.

The template's second span converts `comparator.operand`, a `Version`,
by ToPrimitive with the string hint, which calls its own `toString`
first. The direct call is that same method, invoked at the same point
in the expression, so a throw from `toString` is the same error class
at the same point, and no other read of the instance happens on either
side.

This applies the Nov 22 21:49Z ruling in #bbssdcy. Rulings in
`documentation/rulings.md` at lines 205, 324 and 404 govern string-hint conversion,
the String library's object-conversion boundary, and agreement with Node.
The template's JavaScript changes. The cast at `core.ts:1793:59` awaits
the separate string-hint compiler change ruled for families 79 and 139.

Compiler accepts this adaptation under the widened split for a shape already
ruled and applied as ruled.

Round 2's digest covered every byte of `semver.ts`. The current list pins
every module-scope statement's kind, declared names and text in source order
from the adapter's `-before` snapshot. Separate declaration pins cover the
producer path and its in-file call closure by kind, name and text. Statement
text excludes leading comments and blank lines between statements. Both the
digest and these pins leave other modules outside their scope, including
imported `ts` namespace helpers and any write to `Version` from another module.

An earlier adapter or upstream bump that changes a module-scope statement
causes a refusal until the adapter is re-pinned. The refusal identifies the
first differing statement by index, kind and names. Re-pin from an applied
tree and review the changes to `pins.json` and `statements.json`.

```sh
NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-seats-build22-79-comparator-to-string/repin.cjs /path/to/applied/tree
```

Run the producer inventory, side-by-side formatting, replay, and drift tests
on a tree produced by `adamic/language/apply.sh`:

```sh
timeout --signal=KILL 3600 env NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-seats-build22-79-comparator-to-string/test.cjs /path/to/applied/tree
```
