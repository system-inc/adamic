# Tracker generic context

Compiler ruled on #51804mx on Nov 30 2026 at 21:55:48Z to build G.
GW would make the tracker writable. It added an invariant mutable view
at checker.ts:1556:63 on the factory's NodeBuilderContext type argument,
so the tracker remains readonly.

The internal creator, resolver and returned builder each gain one
type parameter, `C extends SyntacticTypeNodeBuilderContext`. Their
context parameters take C and the checker selects NodeBuilderContext.
The 18 assertions disappear, with the existing aliases and order
intact. All three files emit identical JavaScript under stock tsc.
Public declaration lines changed: 0.

These are the 18 refusal-scan sites in the final applied base.
| Method | Position |
| --- | --- |
| shouldRemoveDeclaration | checker.ts:6323:27 |
| createRecoveryBoundary | checker.ts:6326:47 |
| serializeExistingTypeNode | checker.ts:6353:50 |
| serializeReturnTypeForSignature | checker.ts:6356:33 |
| serializeTypeOfExpression | checker.ts:6363:33 |
| serializeTypeOfDeclaration | checker.ts:6369:33 |
| serializeNameOfParameter | checker.ts:6385:106 |
| serializeEntityName | checker.ts:6388:33 |
| serializeTypeName | checker.ts:6395:42 |
| getJsDocPropertyOverride | checker.ts:6398:33 |
| enterNewScope | checker.ts:6407:42 |
| enterNewScope | checker.ts:6412:42 |
| markNodeReuse | checker.ts:6416:37 |
| trackExistingEntityName | checker.ts:6419:54 |
| trackComputedName | checker.ts:6422:83 |
| getModuleSpecifierOverride | checker.ts:6425:33 |
| canReuseTypeNode | checker.ts:6455:41 |
| canReuseTypeNodeAnnotation | checker.ts:6458:33 |

Their full reason, wrapped for display:

> a value of type SyntacticTypeNodeBuilderContext seen as
> NodeBuilderContext, whose readonly field tracker becomes writable:
> a readonly field may hold something narrower than
> Required<Pick<SymbolTracker, "reportInferenceFallback">>, which a
> write of SymbolTrackerImpl would replace

The Loom full entry comparison measured base J-2mc4dkz, G J-gn0mvbz
and GW J-p6tmacv. Base had all 18 reasons, 4,737 checker.ts findings
and 336 expressionToTypeNode.ts findings. G had 4,719 and 13 findings,
respectively. All 18 reasons disappeared, with 0 added and 341 gone
overall. GW added one finding at checker.ts:1556:63. On both base and
G, createNodeBuilder first stops at checker.ts:6608:18, NotYet
"a function returning Declaration & HasModifiers" (simplifyModifiers).
The 18 cast sites are a blocker removed in the refusal scan.

The FINDING-line compare is the record. Loom cuts a log line at
49,152 bytes, so the long JSON RECORD lines were truncated and
census-report.py could not run. Why expressionToTypeNode.ts lost 323
findings remains open. The unit census distinguishes cleared stops from
earlier stops that prevented the scan from reaching them.

Compiler's conditions for acceptance:

> - both passes, with 0 newly stopping;
> - no unit whose first stop moved earlier in its own file;
> - the moved list printed with its sites (Performance's units-compare
>   fix on #hj3ajhz, if it has landed by then, or by hand).

Under Compiler's 16:54:09Z text-pin rule, the adapter pins the whole
text along every path the resolver crosses. It pins the creator's
normalized declaration by SHA256, including the body, and the resolver
interface, builder interface, both context declarations, resolver
object declaration, createNodeBuilder return, nodeBuilder statement,
factory-call statement, each enclosing cast statement and the ordered
additional builder-reference statement list by exact normalized text.
A pin mismatch identifies its file and pin. A mixed LF and CRLF input
or bare CR is rejected before parsing. An adapted header is rejected
before the text pins. All plans and unchanged-input checks precede
writes. The fixtures mutate pinned text outside G's edited byte ranges.

Optimizer reads for engine 3. The build machines still owe both unit
census passes and the printed moved list, the base/head site census,
declarations-identical, stock-js-identical, the wrong-version red job,
the whole lane and every-head gates. Compiler accepts after the unit
conditions are satisfied.

## Binding and reference guards

The creator's binding reaches checker.ts over two relative hops, from
checker.ts through ./_namespaces/ts.js to ../expressionToTypeNode.js.
No file is pinned by a digest of its whole text, since an earlier
adapter may edit any of them. Instead:

- The checker import block is pinned by SHA256 after CRLF
  normalization.
- TypeScript's own resolver follows both hops under the options
  `ts.parseJsonConfigFileContent` computes from the compiler's
  tsconfig, with every config it extends. A hop that resolves anywhere
  else refuses, and so does a config that doesn't parse or can't be
  read.
- The barrel holds exactly one
  `export * from "../expressionToTypeNode.js"`, and that statement is
  the only pinned span in it.
- The creator's name is counted with the edited type names, so an
  occurrence outside a pinned or edited span refuses anywhere in
  `src`, an alias in another star-exported module included.

package.json isn't pinned: a relative specifier with its extension
doesn't read it. The planner reports non-relative hops, drift and parse
errors before writing.

Compiler's 23:34:37Z rule counts both builder names in identifiers and
whole string or no-substitution template literals anywhere in
checker.ts. The ordered list keeps each innermost statement once.
Each builder's own pinned declaration is exempt from the receiver
check. Every other use must be the receiver of a plain dot access.
Element access, aliases, destructuring, optional access, spreads and
argument uses refuse. A substituted template in any statement touching
either receiver also refuses.

Both stock checker files had 27 plain nodeBuilder receivers, one
declaration, zero invalid uses, zero name literals, zero substituted
templates touching either builder and eight additional reference
statements matching the ordered pin. For a fixture rejected by both
the reference and receiver checks, the test admits either exact
diagnostic so it stays green with either check disabled.

Compiler's rule (c) from 00:37:30Z and 00:51:14Z pins value-name
occurrences and type-name declarations in checker.ts. Both stock files
have these counts and no matching whole-name literals.

| Name | Pinned sites and count |
| --- | --- |
| createSyntacticTypeNodeBuilder | Import and factory call (2) |
| createNodeBuilder | Declaration and initializer call (2) |
| nodeBuilder | Declaration and plain property receivers (28) |
| syntacticBuilderResolver | Declaration, return and factory argument (3) |
| syntacticNodeBuilder | Declaration and plain property receivers (12) |
| createTypeChecker | Declaration (1) |
| NodeBuilderContext | Interface declaration (1) |
| SyntacticTypeNodeBuilderContext | Type import specifier (1) |
| SyntacticTypeNodeBuilderResolver | Type import specifier (1) |
| SyntacticNodeBuilder | No local declaration (0) |

Compiler's 02:25:58Z, 02:39:20Z, 15:19:23Z and 16:49:42Z rulings
split type names by the declarations G edits. The planner derives the
edited type names from the AST declarations its edits touch. Under
src/ it scans the compiler project's .ts, .tsx, .mts and .cts files,
including declarations. Each file is parsed with its own script kind.
Matching identifier and quoted module-name occurrences must fall
within a pinned or edited source span. The quoted count
follows the grammar: both name fields of import and export specifiers
and the name of a namespace export. Resolution plays no part. An
uncovered occurrence reports its name, file, line and column. The whole import
statement in expressionToTypeNode.ts has a SHA256 pin with CRLF read
as LF. Import drift names that pin and file.

Source discovery checks each entry under src/ by file kind before
planning. It visits regular files and directories and refuses links,
FIFOs and other entry kinds by path. It also refuses a linked src/
or a linked checkout root.

Uses of unedited type names may occur elsewhere. New declarations,
including aliased imports and type parameters, refuse. A whole string
or no-substitution template literal in checker.ts naming any entry
also refuses. The substituted template guard uses the nearest
statement. Optional invocation of a plain property is allowed.
Optional access on the receiver refuses.

The resolver method names are exempt from the occurrence check. G
replaces each assertion with a context already typed NodeBuilderContext,
so the callee's binding and the argument's type are preserved. This
depends on the resolver object's whole-text pin, which keeps the
callee spelling and surrounding text fixed.
