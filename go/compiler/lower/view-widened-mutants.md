# Widened reads checked where they're made: their mutants (#zpzm9ta head 1)

checkViewWidenedReads (view_widened.go) finds a read of a field a view checks, through a receiver type that doesn't
check it, whose receiver's value may come from a view. It marks the read in Program.WidenedReads under WidenedReadKey
(its CheckedFieldKey and its place), and Program.CheckedRead answers yes for a marked read, so readiness keeps the read's
view and the read is checked: a lie stops at exit 70 with "field read failed", on native, sanitized native and the
JavaScript backend alike. A method read and a getter-named read stay NotYet. Before this, #80cs7rz made every such read
NotYet, and four recorded outcomes paid for it. They come back:

| Program                                                                   | Under #80cs7rz                        | Now                                              |
| ------------------------------------------------------------------------- | ------------------------------------- | ------------------------------------------------ |
| go/tests/typescript/interface_downcasts/lane1/objects-good.ts             | NotYet at 4:92, its count row dropped | lowered, its count row back at 5\|5\|5\|11\|4\|0 |
| go/tests/typescript/fixtures/predicates/03_void_zero.a                    | status.json `NotYet` at 23:12         | status.json `Compiles`                           |
| go/tests/oracle/testdata/review/agree/9xam9ds_predicate_closed_enum_tag.a | review/refused, NotYet at 14:43       | review/agree                                     |
| go/tests/oracle/testdata/predicate_direction_uses/inferred_call.ts        | NotYet at 46:66                       | lowers, in TestPredicateDirectionUsesLower       |

Each mutant was applied alone in the change's tree at 8baa3907 (main cee37397) on a sealed Loom job, its tests run
with ADAMIC_GATE_UNCACHED=1, every failing row listed, then restored and checked with `cmp`. The control, the head as
built, was green first in the same job (J-evwpyt4). Correctness ran both again and found them the same each run
(J-e0rkyva, J-9vwpgjf, on #6ep0tqt).

M1 and M2 ran `go test ./go/tests/oracle -run 'TestViewWidened|TestIntersectionViewWidened|TestCheckedViewObjects|TestReviewProgramsRefuse|TestReviewProgramsAgree|TestHonestWidened|TestSourceSlotCertificate'`,
`go test ./go/compiler/lower -run 'WidenedReadIsChecked|KindReadIsChecked|KindUnionCastRecursiveReadIsChecked|ClosedRemainderWithNodeFieldsIsChecked|ViewWidenedReadKeyCollision'`
and `go test ./go/tests/typescript/fixtures -run TestFixturesPredicates`.

## M1: CheckedRead stops answering for WidenedReads

The three lines at the top of Program.CheckedRead (go/compiler/ir/views.go) are removed, so readiness strips each marked
read's view and the read is plain. Red:

| Test                                                                                                                 | Failing                                                        |
| -------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------- |
| TestViewWidenedReadIsChecked                                                                                         | 24 roads, every row but the generic reader and the method read |
| TestBrandedSupertypeWidenedReadIsChecked                                                                             | 18 roads                                                       |
| TestIntersectionViewWidenedReadIsChecked                                                                             | all 14 roads                                                   |
| TestOverloadResultViewWidenedReadIsChecked                                                                           | 4                                                              |
| TestBrandedSupertypeKindReadIsChecked                                                                                | 3                                                              |
| TestSourceSlotCertificate                                                                                            | road_destructure_assignment.ts                                 |
| TestKindUnionCastRecursiveReadIsChecked, TestClosedRemainderWithNodeFieldsIsChecked, TestViewWidenedReadKeyCollision | each                                                           |

## M2: checkViewWidenedReads returns nil at once

No read is weighed or marked. Red: every test M1 reds, TestViewWidenedReadIsChecked at 25 rows (view_widened_method.ts
too, whose method read the pass alone keeps NotYet), and TestViewWidenedRoadsHeld at view_widened_held_getter.ts,
whose getter-named read the pass alone keeps NotYet.

view_widened_generic.ts goes red under neither: its read is made through T at Lit, so Lit's own view checks it, with
or without this pass.

## M3: 03_void_zero's status row back to NotYet

The row is put back to main's `NotYet` at 23:12, so the head's change to go/tests/typescript/fixtures/predicates/status.json is
what the fixture test reads. `go test ./go/tests/typescript/fixtures -run TestFixturesPredicates`. Red: TestFixturesPredicates at
predicates/03_void_zero.a/stage0 (J-nvgasnk).

## A read dispatched to a getter

A read finishAccessors makes a getter dispatcher's call (#3jj9dzg) is weighed each round from l.dispatchedReads, and
since a getter answers its name it stops NotYet in the getter's words, never marked. TestDispatchedReadOfAViewedValueStops
holds that, and TestUndispatchedTwinOfAViewedValueIsChecked holds its twin without the getter to the checked stop.
