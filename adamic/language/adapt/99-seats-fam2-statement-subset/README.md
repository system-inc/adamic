# Family 2 statement subset

Compiler approved this type-only head on #bbssdcy on Nov 30, 2026 at
11:48:49Z, behind Diagnostics' lowering head on #6xwsjdh.

This head touches only family 2's checker.ts:10244:129 at a45dc6bb.
Family 186's :133 on the same statement stays held. Its cast text,
AST position within the initializer, and probe refusal words stay
the same. One refusal-scan site is built, with zero lowering-phase
sites. The project site census verifies removal.

Measured at the cut 6a987968 on main ab608c11 (site census J-9cmy6jx
main, J-j7sn6rh cut, J-1r2jjmb restore): :129 clears, and family 186's
cast moves from :133 to :155 on the same line, 22 columns right of
where it was, because the inserted `: readonly Statement[]` is 22
columns. Its kind and its reason text are identical, so it is the
held site moved, not a new stop. The restore matches main site for
site, and both unit census passes show 0 units newly stopping.

The local exportModifierStripped holds a readonly Statement[].
The affected map result has one push. The readonly factory consumer
copies or decorates its array without writing an element. The pins
cover the serializer, helper declarations and writer paths. There
are no other target sites or stops in this head.

Stock TypeScript 6.0.3 emits byte-identical JavaScript. The adapter
refuses a second application, drift, mixed line endings, or a bare
CR before writing. The tests read the adapter's own two refs.
