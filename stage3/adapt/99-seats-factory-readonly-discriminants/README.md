# Factory readonly discriminants

Compiler's Nov 16, 2026 16:37:52Z ruling on #b5w3ycg applies the
readonly discriminant rule to private factory views. Kirk and Adamic's
Oct 5, 2026 ruling in documentation/rulings.md:97 explains why a writable slot
cannot be widened and a readonly slot can. This adapter applies that
rule to the private factory return and internal command-line options.

The coordinates below are at 6f38d763, after the full base apply.

| Family | Compiler file and coordinates                    | Result                   |
| ------ | ------------------------------------------------ | ------------------------ |
| 68     | factory/nodeFactory.ts:2444:22, 2450:16, 2460:16 | Built                    |
| 105    | commandLineParser.ts:2595:32, 3854:78            | Built                    |
| 106    | tsbuildPublic.ts:1852:18, 1852:72                | Status writer            |
| 108    | checker.ts:22095:44, 22097:127                   | Public predicate         |
| 223    | commandLineParser.ts:2590:86                     | Built                    |
| 224    | commandLineParser.ts:1906:66                     | Built                    |
| 225    | commandLineParser.ts:2107:63                     | Built                    |
| 227    | checker.ts:28648:55                              | Public flags and writers |

The private createUnionOrIntersectionTypeNode worker initializes the
node through its existing mutable view. Its return now names the union
whose members already declare readonly kind. CommandLineOption's base
and each of its six members declare readonly type. All seven option
interfaces are internal. Option literals still initialize the tag.

Status.UpToDate.type is written after construction in tsbuildPublic.ts.
Stock tsc rejects that assignment with TS2540 under a readonly probe.
TypePredicate's kind is public. FlowType's Type.flags is also public,
and its checker and allocator writers fail the readonly probe with
TS2540. Family 104 is held for its own ruling.

The edits are type-only and stock transpileModule emits identical
JavaScript for both files. The adapter pins each changed declaration by
AST node and text and refuses a second application or drifted input.
The test reads this adapter's before and after refs and exercises that
refusal on a fixture.
