# getFunctionName move proof

Complete, JavaScript-changing. Base 2a95448b. All fresh full applies pass.
Historical stop records remain visible and are superseded by this proof.

| Proof item                                           | Result                                                                                      |
| ---------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| Head 1 and head 2 full applies                       | exit 0; 653.843s and 1335.028s                                                              |
| Checkpoint after each full apply                     | pushed; SHAs in PROOF.json                                                                  |
| Source function body                                 | byte-identical; raw SHA256 a63700ea6b975334c1e31665dd2ba328f594e3860ba73993c2fbb1b8bfbfc9aa |
| Earlier apply path                                   | 30, 41, 45 and road (b) Git patches byte-identical to baseline                              |
| Full paired replay                                   | 98 adapters; all existing exits and writes identical                                        |
| Recognition output                                   | only 41's source positions change from line 16 to 18; same rule-31 refusal                  |
| Move replay                                          | exit 0, zero writes                                                                         |
| Drift and half-state contracts                       | reject at both homes; missing and duplicate homes reject                                    |
| Road (b) original contract mutants                   | all eight still reject without writes                                                       |
| Actual adamic types                                  | all 79 roots, exit 0, zero diagnostics                                                      |
| Actual compiler import boundary                      | all 79 roots seen in file trace; zero deprecatedCompat accesses                             |
| Stock compiler graph                                 | zero deprecatedCompat imports                                                               |
| Own compiler and harness build                       | exit 0, zero diagnostics; adds 0 diagnostics                                                |
| All normal emitted JavaScript                        | only moved helper, old namespace assignment and caller wiring differ                        |
| Public declarations                                  | both byte-identical                                                                         |
| Stock find-references                                | only module-local definition and deprecate call                                             |
| Old Debug name in src and all own emitted files/maps | zero                                                                                        |
| Normal ts object                                     | Debug loses only getFunctionName; no root re-export                                         |
| Full debug census                                    | 105 to 104 units; 355:26 gone, no new sites                                                 |
| Reflection restoring mutant                          | original Debug bytes restored; every original site returns                                  |
| Cast restoring mutant                                | stock tsc exit 2 and adamic types exit 1, TS2339 at 1789:97                                 |
| Fresh whole lane                                     | 398 units exactly once; 106366 pass, one expected failure, zero skip                        |
| Actual helper calls                                  | 6, all own-data-name functions; name noop in every case                                     |
| Original/proposed body counterexamples               | 0 on all six actual arguments                                                               |
| Actual moved-tree call witness                       | same six input/name records and ordinary unit guards pass                                   |
| Cast failure-branch executions                       | 0, firing control 1                                                                         |
| Comparison negative control                          | deliberately wrong name caught; excluded from real counts                                   |
| Edge name witnesses                                  | named, arrow, bound, empty name, deleted own name and nonfunction agree                     |
| Ledger                                               | exact ruled destination and reflection deferral recorded                                    |

Records this page linked were removed from the tree on Dec 9 and are kept in git history before that date.

All 20 lane archives, 797 process/thread records, outer and inner hashes and
ordinary reports were independently reconciled. Sequential piece times sum to
2008.623s; largest piece 147.489s.
The after move replays stage3-lane-file-293, where all six calls occur, against
the actual moved normal build. Each actual call also evaluates the old pinned
body on that exact function object and lexical hasProperty, with no difference.
Function text, name descriptors and returned-name multisets match before/after.

## Census interpretation

The unchanged guarded meter uses LATENT_FULL=1, LATENT_ONLY_FILE=debug.ts and
LATENT_ASSERT_NO_OUTPUT=1. No meter logic changes. Physical scratch Go files
are .go.txt. Every run has zero checker diagnostics. Raw historical labels are
retained even when their diagnostic list is empty.

The removed declaration contains 12 newlines; subsequent source positions
are mapped by that exact amount for site comparison. No reason, kind or phase
is normalized. Six distinct non-Boundary findings disappear, all recorded by
the getFunctionName unit: five in its Debug body and its hasProperty dependency
at core.ts:1275:12. No site is added. Restoring the entire original Debug file
restores the entire original site set, including both 355:26 observations.
The exact refusal-scan reason is `a method read as a value (toString would lose
its object, and this with it)`.

cast itself remains an uninstantiated generic, so its revised mutant restores
the original complete owner on head 2, not a nonexistent core census stop.
Both real checkers reject the missing Debug member. The actual line is 1789;
1791 was the older forecast before elementAt's declaration cut.

## Bootstrap grep scope, reported rather than hidden

An exhaustive grep with ignore files disabled finds 15 old implementation
matches in unchanged lib/_tsc.js and lib/typescript.js. These are TypeScript's
bootstrap tools, not the new emitted product. Their bytes match before the
move, their Debug object is distinct from the normal product's Debug, and they
cannot reference this module-local source symbol. All matches and hashes are
in head2-text-reference-cross-check.json. src and every newly emitted artifact,
including maps and declarations, have zero old Debug member names. Installed
node_modules copies are separate build tooling as well. No literal zero is
claimed over those independent compiler copies.

## Evidence and verification details

Every normal JavaScript hunk is in all-emitted-javascript-hunks.patch. The
normal artifacts and public declarations have inner SHA manifests in the
before/after archives. The JavaScript check parses AST tokens, preserving
literal contents; a naive scanner initially misread a template tail and its
failure is retained. Corrected comparison passes with only the approved
move/wiring and code trivia differences. Normal artifacts were rehashed after
all tests, and all 746 source inputs per tree still match each apply checkpoint.

The full replay keeps raw outcomes and write bytes. Only repository/source
roots are canonicalized. Adapter 41's exact source positions 16 to 18 are
checked separately, including its error header and stack, with no reason or
exit normalization. Head 1's adapter-49 no-op write hashes reflect only its
inherited cast-message input difference and are independently proved there.

The old -9 applies were manually stopped after the old proof blockers. They
were not observed memory failures or environment timeout kills. Fresh steps
all finish. Peak child RSS and actual child exits are in their result records.
No force-push or main push is used; already-published checkpoint history is
preserved when the two finished heads are joined.
