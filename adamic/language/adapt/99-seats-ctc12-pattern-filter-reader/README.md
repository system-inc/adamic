# Family 200 pattern filter reader

Compiler assigned this refusal-scan site on #bbssdcy on Nov 30, 2026 at
07:52:13Z, under the corrected removal rule from 07:49:22Z. The head
queues behind Diagnostics' two lowering stops on #6xwsjdh.

The base cast is src/compiler/checker.ts:18232:27 in
removeStringLiteralsMatchedByTemplateLiterals. Its filter returns
Type[]. The local is read for length and through some's readonly
array parameter. The adapter drops the mutable array assertion and
types the private reader's template parameter as Type. Its bit test,
existing TemplateLiteralType assertion, and body stay byte-identical.

The standalone pinned-source reader probe builds with both parameter
types and agrees with Node on both branches using plain native Adamic.
The sole stock checker caller accepts the new parameter. This is
type-only and stock TypeScript 6.0.3 emits byte-identical JavaScript.

Built one refusal-scan site and zero lowering-phase sites. No site was
left with a stop. The site census verifies removal and checks for new
stops. No unit's first stop is this cast. The adapter pins the two
declarations by their AST and text, and rejects replay or drift before
writing. The test reads the adapter's own before and after refs.
