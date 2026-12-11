# Annotated JSON recovery for an empty root

Adamic, task #w743639, its I site in `convertToJson`. The emitted JavaScript
changes and keeps the same values and allocation behavior.

When the root expression is missing and `returnValue` is true, give the fresh
empty object type `AdamicJsonRecoveryObject` where it is made. Adamic can then
return the record as a member of `AdamicJsonRecoveryValue | undefined`.
The false path returns `undefined` without constructing an object. The
present-root path still delegates to `convertPropertyValueToJson`.

The adapter uses the stock TypeScript 6.0.3 AST to identify the function
and its root guard, then checks the guard's exact text. An already edited
guard keeps its bytes.

## Value identity, line by line

The JavaScript changes in the guard's block, and nothing else:

- Identity. Upstream's `returnValue ? {} : undefined` makes a fresh
  empty object on each true call. The new block makes one fresh `{}` in
  the same place, binds it, and returns it. Every call gets its own
  object on both sides, so a caller that keeps or writes the record
  (convertToObject, and convertConfigFileToObject's root return, through
  which parseConfigFileTextToJson and readConfigFile reach it) holds an
  object no other call shares. No code compares it with another.
- Key order. The object has no keys on either side when it leaves the
  guard, and nothing in the block writes one.
- The false path. parseSourceFile's JSON branch is the one false caller,
  and it discards the result. Upstream evaluates only the `undefined` arm
  there, and the new block reaches `return undefined` without making an
  object, calling a callback or reading a diagnostic. The test counts the
  objects made inside the guard by arm: one per true reach and none on
  false, on both sides.
- Thrown errors. Neither form can throw: it reads two parameters and
  makes an empty literal.
- Timing of reads. Both forms read `rootExpression` once, then
  `returnValue` once, then make the object (true) or return (false). The
  binding adds no read and no write anyone can see.

## Test

`NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-library-json-empty-root/test.cjs TREE`
on a tree `adamic/language/apply.sh` wrote. It reads only the adapter's own
`-before` and `-after` refs. First it checks the adapter: the refs differ
in commandLineParser.ts alone, the first application to `-before` writes
`-after` byte for byte, a replay writes nothing, and six drifted inputs
are refused whole. Then it compiles both snapshots' src/compiler with
stock TypeScript 6.0.3 and runs 67 value rows on each, with errors and
diagnostics included: ten inputs (empty, blank, line breaks, a line
comment, a block comment, an unterminated comment, and four present
roots) through convertToObject, parseConfigFileTextToJson,
readConfigFile, parseJsonText, and createSourceFile of a `.json` name and
of any name with `ScriptKind.JSON`; an unreadable config file;
convertToJson called directly on each arm; and four identity rows, each
making two records, writing into the first and making a third. They hold
the lane's 12 witness rows. The rows run again on builds where the same
wrapper sits in the guard on both sides. Their output must be unchanged,
both arms must be reached, and each row must reach each arm and make
objects there as often on `-after` as on `-before`. parseJsonText reaches
neither arm, since only createSourceFile converts a JSON file it parses.
Last, it reads the guard's declarations and whole text from both
snapshots by node.
