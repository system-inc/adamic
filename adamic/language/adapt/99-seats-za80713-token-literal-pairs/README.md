# Scanner token Map, family 140

`src/compiler/scanner.ts:224:29` enumerates a literal containing `"#"`.
`go/compiler/lower/entries_provenance.go:137` stops on that reserved key.
Form A supplies literal pairs to `new Map<string, SyntaxKind>`, so
lowering the initializer requires no object enumeration.

The adapter reads the keyword and punctuation properties from the AST.
It keeps their written order and the same `SyntaxKind` expressions. Map
insertion retains a repeated key's first position and last value. At
the pin, all 145 keys and enum values are distinct. The reverse Map
reader therefore fills the same slots and the forward reader returns the
same values. The exact computed `"" + "constructor"` property is emitted as
a plain `"constructor"` pair in its original place. The pin compares the
whole property's text, `["" + "constructor"]: SyntaxKind.ConstructorKeyword`.
Any other computed property spelling refuses. `"__proto__"` and integer
index keys also refuse because their object semantics differ.

The adapter checks the three const declarations, keyword type, plain
properties and initial spread by AST. It writes only the token Map
initializer in the file's one line ending, and refuses a file with
mixed line endings and partly adapted input. A replay
checks the derived keyword prefix and leaves the file byte-identical.

Compiler placed this JavaScript-changing adapter under the family 101
literal-pair precedent on #bbssdcy and authorized the exact computed key
in round 05. The historical first-stop record J-n0rphwc at `a1ff6640`
names the scanner's third variable statement at `scanner.ts:224:29`.
A probe can clear the initializer shape. Loom's first-stop census must
show whether the unit clears or moves to its next stop.

adapter-table-mentions: rests on tsc's `textToToken` and `tokenStrings`
tables and derives the keyword part from `textToKeywordObj`.

Run the adapter's `test.cjs` with pinned TypeScript 6.0.3 on `NODE_PATH`
and pass the applied tree. It compares the adapter's own snapshots,
ordered entries, size, forward and reverse lookups and scanner output.
The three prototype-path lookups are exercised on both Maps. The
unapplied wrong versions swap two pairs, omit the hash pair, shift a
keyword value, admit an additional computed key or compare only the
key expression and initializer.

Compiler accepted it under the split (Nov 30 on #m9yb8ts). A host that
replaces `Object.entries`, or shadows `Object` or `Map`, before
`scanner.ts` loads is outside the contract (the public `.d.ts`, tsc's
baselines and the bundled API test, Adamic's Nov 23 reading): stock
calls `Object.entries` and spreads `textToKeywordObj` while the module
loads and this form doesn't, so review-ze's witness, stock throwing
under a replaced `Object.entries` while the adapted file loads, is a
difference only such a host can see. For ordinary builtins, identity,
key order and every value stand.

## Value count evidence

value-count-reached accepts "a fixture held to Node that drives it". In
test.cjs, these rows load the stock and adapted scanner side by side in
Node and compare what each one builds and answers, and they are this
head's value count:

- "entries in order" and "size": the token Map's 145 entries, keys,
  values and order, equal on both sides.
- "stringToToken on all keys and non-keys": every key and three non-keys
  answer the same on both sides.
- "prototype-path lookup \"constructor\"", "\"`__proto__`\"" and
  "\"toString\"": the three lookups Compiler named, equal on both sides.
- "tokenToString for every SyntaxKind": the reverse table, equal for
  every kind.
- "scanner token kind, text and reverse spelling": every key scanned as
  source gives the same token, text and spelling on both sides.
