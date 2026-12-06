# 99r toSorted readonly-arm proof

Adamic authorized the pure upcast on task b5w3ycg, Nov 6 at 20:05Z, applying documentation/rulings.md:14. Only toSorted's after text and after hash change in owners.json; its before state and all eight other owners are unchanged. The source edit is `emptyArray as readonly T[]`.

Main moved under 95-checker-axolotl-h, so the branch was rebased onto 73cdea837469a7a9e27ff692e747421646a068dd before editing. The published measurement commit is retained as an ancestry parent to permit plain pushes without force. All authored changes stay inside 99r. Step 1's original archive and closeout remain historical evidence.

| Check                                               | Result                                                                                                                           |
| --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| Full before/after apply, --build-product            | Both exit 0; before is exact main 73cdea837                                                                                      |
| Owner contract                                      | 86 no-write refusals; pristine before and new after accepted; bytes/mtime and LF/CRLF preserved                                  |
| Compiled sound-relation contract                    | Actual extracted cast and satisfies witness pass adamic types and adamic c for unconstrained T instantiated as number and string |
| Required readonly [] mutant                         | Relation contract red; no owner-hash gate used                                                                                   |
| Other downcast, never[] plus required branded field | Checker accepts actual cast; castProof refuses it; relation contract red                                                         |
| Mutable T[] control                                 | Checker accepts both probes; Adamic refuses both with invariant-mutable                                                          |
| Complete paired adapter replay                      | All 82 adapters attempted in order on both complete trees; every non-99r outcome identical                                       |
| adamic types after                                  | All 79 roots together; exit 0, zero diagnostics                                                                                  |
| Complete core JavaScript                            | Byte-identical with comments kept and removed                                                                                    |
| All nine emitted JavaScript files                   | Byte-identical                                                                                                                   |
| Both public declarations                            | Byte-identical                                                                                                                   |
| Complete source comparison                          | 746 files; only the exact toSorted owner edit differs                                                                            |
| FlatMap and other emptyArray sites                  | Unchanged                                                                                                                        |
| Mutable-arm mutant                                  | Exact core.ts:1049:34 stop in both standard ordinary rows; all source bytes equal the fresh main-before source                   |
| Per-file census                                     | All 79 roots; groups 20, 20, 20, 19 committed and pushed individually                                                            |
| 73-root wall                                        | Moves to core.ts:1076:100, Refused: a cast the runtime can't check                                                               |
| Batched meter control                               | Standard tool's two binder rows equal the batched observation, excluding elapsed time                                            |

The contract extracts the exact adapted empty-array cast and declaration from core.ts. For each generated probe, adamic types demonstrates checker admission and adamic c invokes ordinary Load and LowerWithOptions. The actual cast follows castProof's upcast candidate path at cast_proof.go:219-229 and provenRelation at proven_relations.go:11-30, including mutable invariance, optional-field compatibility and nominal identity. The relation-only satisfies witness forbids acceptance merely as a checked downcast. The probes carry the shared declaration and unconstrained T; they isolate this arm from unrelated compiler dependencies. The required mutants call this same relation contract directly, bypassing owner hashes, and the mutable-view control proves the test is stronger than checker assignability.

TOSORTED-CENSUS.md contains both complete grouped tables, the exact unchanged elementAt declaration for the new stop, and the refusal line/function. No native compilation of the blocked roots is claimed. The runtime oracle is not rerun because the full emitted JavaScript and public declarations are byte-identical.

The before and after apply processes froze their ordered adapter lists and executed unchanged transformation inputs. Later evidence files change apply's product key, not these source transformations. Compiler provenance, exact commands, input roots, complete logs, comparison hashes, mutant probes and outputs are packed in tosorted-step2.tar.gz with internal SHA256SUMS and an external archive hash. Each census group has its own verified archive. All Go evidence files use .go.txt.
