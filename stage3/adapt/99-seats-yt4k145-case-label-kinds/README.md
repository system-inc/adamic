# Assert token kind case labels

Assert-token-kind (#yt4k145) covers eleven sites in families 96 and 189 to 197. This adapter takes the five checker labels at checker.ts:20470:18,
:20480:18, :20540:18, :20541:18 and :20542:18. The parser adapter takes
P1, P2, P3 and P5 as its own head, landing apart from this one. P4 stops
on Adamic's narrowed modifier value and P6 stops on the recovery token's
published type.

This adapter is type-only, so it rides the self-accept tier (Adamic's
Nov 29 ruling on #bbssdcy at 13:04:28Z): it lands once every gate owed
below is green at its cut, and any red gate sends it to Compiler.

The private worker admits the five node types already handled by the
switch. NullLiteral uses an inline type import. Its callers and branch
bodies retain their text. The emitted checker JavaScript is identical.
This follows 99-seats-casts-primitive-retypes and documentation/rulings.md:10
and :11.

The adapter pins the parameter and the five direct labels of the
node.kind switch in the worker inside createTypeChecker. Missing, changed
or duplicate pins and partly adapted input refuse before writing.

The prior census found createTypeChecker first stopping on another family
at checker.ts:1996:17. That stop was not remeasured here. The first-stop
census is expected to clear zero units. The site census measures labels.

One site keeps its stop and changes its reason: `checker.ts:20482:48`,
the worker's `node as ThisExpression | ThisTypeNode` cast. It is NotYet
on both sides. At the base it reads "a checked view of the union
ThisExpression | ThisTypeNode over TypeNode, whose tag the kind-union
road can't test from TypeNode", and at the head "a checked view of
ThisExpression | ThisTypeNode over the union ThisExpression | TypeNode,
whose members no literal tag tells apart". The widened parameter makes
the cast's operand `ThisExpression | TypeNode`, as review-w's read 27
named in advance, so a site census prints one cleared and one new line
at that position (J-cjtn66x against J-00ex8w9; Compiler, Nov 30 on
#yt4k145: a reason change at a site that already stopped).

adapter-table-mentions: The edit relies on SyntaxKind and these existing
case labels. It does not alter an enum or table.

wrong-labels-one-left.patch targets the C1 statement and replacement rows.
wrong-labels-restore.patch restores the original parameter and all five
casts for the restoring site census. Loom owes the seven self-accept gates,
the entry and directory census, and the sealed whole lane suite.
