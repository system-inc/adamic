# Assert token kind parser reads

Assert-token-kind (#yt4k145) covers eleven sites in families 96 and 189 to 197. The checker adapter takes C1 to C5. This adapter takes P1, P2, P3 and
P5. P4 stops on Adamic's narrowed modifier value. P6 stops on a published
recovery token type.

P1 passes a kind from each caller's existing branch. JSON lookahead
restores the tested minus token. P2 and P3 retain the read in a local
binding, with the postfix line-break test in place. P5 annotates the
existing JSDoc binding, so its line emits the same JavaScript. All these
edits stay in parser.ts. The first three change JavaScript through the
bindings and unary parameter. See documentation/rulings.md:10 and :11 and the
type-only precedent 99-seats-casts-primitive-retypes.

The adapter pins parsePrefixUnaryExpression, parseSimpleUnaryExpression,
parseUpdateExpression and parseJsonText whole, before and after.
It also pins the edited JSDoc statement, the token accessor, the
read helpers and the parser functions that restore the lookahead token.
The unary helper name may occur only at its declaration and the two
pinned callees, including on replay.
The three callers cannot declare token, currentToken, getNodePos,
nextToken, lookAhead, speculationHelper or scanner. Each name has one
Parser namespace declaration. The pins cover token's side-effect-free
read of currentToken, getNodePos's scanner read, and lookAhead's
restoration of currentToken through speculationHelper.

The adapter pins two properties whole in src/compiler/scanner.ts:

- scanner.ts:1070, `getTokenFullStart: () => fullStartPos`
- scanner.ts:1081, the text below.

```ts
hasPrecedingLineBreak: () => (tokenFlags & TokenFlags.PrecedingLineBreak) !== 0;
```

A write into the live scanner object from another function would break P3.
Review-w's read 29 found none at 3bdaaaff. The parser.ts:1445 declaration
initializes `var scanner` once, and the review found no reassignment or
method replacement. Re-read this premise when the TypeScript pin moves.

Mixed CRLF and LF endings in parser.ts or scanner.ts refuse before parsing.
Missing, changed or duplicate pins and partly adapted input refuse before
writing. The output test compares actual parser modules on both snapshots.

The prior census found Parser first stopping on another family at
parser.ts:1464. That stop was not remeasured here. The first-stop census is
expected to clear zero units. The site census measures the edited casts.

adapter-table-mentions: The edit relies on existing SyntaxKind members,
with no enum or table edits.

Wrong versions target negative JSON, prefix update, postfix update, JSDoc
and line-break output rows. Removing the reference screen targets
the P1 alias refusal. Removing the binding screen targets the
parseSimpleUnaryExpression token shadow. Removing the whole function pins
targets the parseUpdateExpression scanner write first. Removing scanner
pins targets both scanner property drift rows and their replays. Removing
the line ending check targets both files' mixed-ending rows and replays.
Correctness reads and Compiler accepts.
Loom owes the two unit passes, both site counts,
the value count, declarations,
whole sealed lane and every-head checks, and the wrong versions.
