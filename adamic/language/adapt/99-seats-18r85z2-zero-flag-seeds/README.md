# Empty numeric flag seeds

Family 37's five sites come from the #18r85z2 count. The remaining two
come from #yt4k145's zero-enum-sentinel count. All seven are in checker.ts.

| Site      | Owner                      | Original enum       | Count    |
| --------- | -------------------------- | ------------------- | -------- |
| 11200:21  | formatUnionTypes           | TypeFlags           | #18r85z2 |
| 17893:29  | createTupleTargetType      | ElementFlags        | #yt4k145 |
| 18349:51  | getUnionTypeWorker         | TypeFlags           | #18r85z2 |
| 18673:68  | getIntersectionType        | TypeFlags           | #18r85z2 |
| 25499:142 | getCombinedTypeFlags       | TypeFlags           | #18r85z2 |
| 27318:118 | inferToTemplateLiteralType | TypeFlags           | #18r85z2 |
| 51724:60  | checkExternalEmitHelpers   | ExternalEmitHelpers | #yt4k145 |

Literal zero has no member in these enums. The asserted enum target
holds a primitive for which the runtime cannot make a checked view.
The number upcast erases under documentation/rulings.md:14. Open numeric enums
accept numbers under documentation/rulings.md:256.

The explicit TypeFlags and ElementFlags annotations keep the types of
the first two locals. Using 0 as number alone would widen those locals.
The two addTypes calls retain their declared TypeFlags parameters.
Both reduceLeft calls infer T = Type and U = number. The callbacks
explicitly annotate flags: TypeFlags to retain its base type when the
seed becomes 0 as number. The property assignment retains
the existing ExternalEmitHelpers slot.

This adapter is type-only. Its snapshot test uses stock transpileModule
on the whole checker.ts and checks byte-identical JavaScript. All seven
sites are inside the @internal createTypeChecker, so the edits leave
published declarations unchanged. Run the snapshot test with the locked
parser using the following commands.

```sh
export NODE_PATH="$PWD/adamic/language/api/node_modules"
dir=adamic/language/adapt/99-seats-18r85z2-zero-flag-seeds
node "$dir/test.cjs" <applied-tree>
```

The planner and snapshot test resolve each anchor first. The full path
records AST node kinds and declared names, parent properties, and
zero-based indexes within child lists. A statement at the same full
path with the same text has the same identity for this adapter.
Missing or ambiguous anchors and unexpected spelling refuse. A list
edit that shifts a pinned index can invalidate the anchor. Identical
text at another index or in another branch can coexist. All-original
and all-adapted input are accepted as separate states.

Pinned paths, in site-table order.

```text
1 SourceFile
  / statements[40]=FunctionDeclaration:createTypeChecker
  / body=Block
  / statements[504]=FunctionDeclaration:formatUnionTypes
  / body=Block
  / statements[1]=VariableStatement
2 SourceFile
  / statements[40]=FunctionDeclaration:createTypeChecker
  / body=Block
  / statements[913]=FunctionDeclaration:createTupleTargetType
  / body=Block
  / statements[4]=VariableStatement
3 SourceFile
  / statements[40]=FunctionDeclaration:createTypeChecker
  / body=Block
  / statements[937]=FunctionDeclaration:getUnionTypeWorker
  / body=Block
  / statements[1]=VariableStatement
4 SourceFile
  / statements[40]=FunctionDeclaration:createTypeChecker
  / body=Block
  / statements[950]=FunctionDeclaration:getIntersectionType
  / body=Block
  / statements[1]=VariableStatement
5 SourceFile
  / statements[40]=FunctionDeclaration:createTypeChecker
  / body=Block
  / statements[1190]=FunctionDeclaration:getCombinedTypeFlags
  / body=Block
  / statements[0]=ReturnStatement
6 SourceFile
  / statements[40]=FunctionDeclaration:createTypeChecker
  / body=Block
  / statements[1301]=FunctionDeclaration:inferTypes
  / body=Block
  / statements[22]=FunctionDeclaration:inferToTemplateLiteralType
  / body=Block
  / statements[2]=IfStatement
  / thenStatement=Block
  / statements[0]=ForStatement
  / statement=Block
  / statements[2]=IfStatement
  / thenStatement=Block
  / statements[2]=IfStatement
  / thenStatement=Block
  / statements[1]=VariableStatement
7 SourceFile
  / statements[40]=FunctionDeclaration:createTypeChecker
  / body=Block
  / statements[2252]=FunctionDeclaration:checkExternalEmitHelpers
  / body=Block
  / statements[0]=IfStatement
  / thenStatement=Block
  / statements[1]=IfStatement
  / thenStatement=Block
  / statements[1]=IfStatement
  / thenStatement=Block
  / statements[1]=ExpressionStatement
```

The no-edge-role patch targets the opposite-arm regression. The
renamed-owner probe tests a same-name declaration at the old index
whose body lacks the pinned statement slot.

The six-sites patch targets per-site row 7. The no-annotation patch
targets row 1 and its local type. The written-type-arguments patch
targets row 5 and the two resolved U types. The literal-unchecked patch targets
refusal (a). The no-callback-annotation patch targets row 5 and the
callback flags types.

Loom owes the paired unit and site censuses, whole sealed lane tests,
stock JavaScript and declaration identity, every-head gates, and the
thirteen wrong-patch jobs with clean controls. Diagnostics reads the head
before Compiler acceptance. The site census must check callback variance
at checker.ts:25499 and checker.ts:27318 under documentation/rulings.md:14.
Gate adapter-table-mentions is inapplicable.

The literal-normalized patch targets refusal (g) for hexadecimal zero.
The anonymous-owner patch targets refusal (h) for a moved declaration.
The chain-skips-blocks and global-locator patches target the bare-block
and appended inline-twin checks.
The static-block-owner and owner-by-name patches target refusals (i)
and (j). The trim-locator patch targets the block-comment regression.
The stock parser locates snapshot statements. Byte comparison preserves
their surrounding comments, indentation and line delimiters.

The cleared seed casts expose four later sites at the acc5ff95 pin.
Diagnostics classified them as exposures on #18r85z2. Compiler tracks
them in #ne3sxge.

- createTupleTargetType, checker.ts:17903:43, NotYet "reading typeParameter".
- createTupleTargetType, checker.ts:17915:54, NotYet "an array of any".
- getUnionTypeWorker, checker.ts:18398:37, Refused "overload 1 of reduceLeft
  parameter f cannot be served by implementation parameter f".
- getUnionTypeWorker, checker.ts:18399:17, NotYet "reading namedTypesCount".

The reviewer's `stock.sh` and `types.cjs` are outside this patch.
For the stock slot and signature gate, use the delivery's
`tmp-audit/types.cjs` with its sibling `rows.json` and the locked parser.
Those audit tools are outside the four-file adapter patch and ship
separately as review evidence.

```sh
node "$AUDIT/types.cjs" "$BASE" slots before > "$scratch/base-types.txt"
node "$AUDIT/types.cjs" "$HEAD" slots after > "$scratch/head-types.txt"
diff -u "$scratch/base-types.txt" "$scratch/head-types.txt"
```
