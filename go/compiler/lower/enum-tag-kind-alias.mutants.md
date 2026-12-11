# Enum tag kind aliases (#s8gy89r U7, an application of #00rd54t)

tsc's checkExpressionWorker saves `const kind = node.kind;` and switches on
kind, and the checker narrows node by that switch as by `switch (node.kind)`.
The walk's switch-clause step now asks switchField: directField of the switch's
expression, or kindAliasField's answer for a name. kindAliasField returns the
field only when the name is one unannotated const (not let, var or using) whose
initializer fieldRead accepts on the walk's reference, when its statement is an
earlier statement of a list on the switch's road out with only blocks, ifs,
switches, case clauses, labels, try and catch between (no function, class or
loop), and when no name for the reference's binding is written from the alias's
end to the switch's start. A reference that isn't a plain name gets "". If
conditions over the alias are unchanged, and rule 3350 judges every read.

Each producer is a top-level TestProduct_KindAlias<Name>Mutant: t.Parallel(),
one build_cache.GoTestMutated build, no subtests and no other assertions.
TestKindAliasMutantsAreCaught runs the named rows in the mutant binary and
requires each row's direct recognizer witness, so a later lowering stop cannot
hide a fail-open recognizer. The rows also run unmutated in the focused suite
and in the whole go/compiler/lower.

| Mutant                                                     | Patch                                                    | Red                                   | Run                                                                                                                                                                                                                                              | Condition      | Catching test                                                           | Catch line in enum_tag_kind_alias_test.go       |
| ---------------------------------------------------------- | -------------------------------------------------------- | ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------- | ----------------------------------------------------------------------- | ----------------------------------------------- |
| Initializer: take the initializer's name without fieldRead | `go/compiler/lower/mutants/kind-alias-initializer.patch` | `TestKindAliasFallbacksKeepFamilyOne` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/lower; go test ./go/compiler/lower/ -count=1 -run '^TestKindAliasFallbacksKeepFamilyOne$'` | 1              | TestKindAliasFallbacksKeepFamilyOne/(other_reference\|getter)           | 101, `kind-alias fallback <row> was recognized` |
| RunsFirst: skip kindAliasRunsFirst                         | `go/compiler/lower/mutants/kind-alias-runs-first.patch`  | `TestKindAliasFallbacksKeepFamilyOne` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/lower; go test ./go/compiler/lower/ -count=1 -run '^TestKindAliasFallbacksKeepFamilyOne$'` | 2              | TestKindAliasFallbacksKeepFamilyOne/(after\|other_function\|loop)       | 101, `kind-alias fallback <row> was recognized` |
| Rewritten: skip kindAliasRewritten                         | `go/compiler/lower/mutants/kind-alias-rewritten.patch`   | `TestKindAliasFallbacksKeepFamilyOne` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/lower; go test ./go/compiler/lower/ -count=1 -run '^TestKindAliasFallbacksKeepFamilyOne$'` | 3              | TestKindAliasFallbacksKeepFamilyOne/(assigned\|destructured\|shorthand) | 101, `kind-alias fallback <row> was recognized` |
| Let: accept any block-scoped alias                         | `go/compiler/lower/mutants/kind-alias-let.patch`         | `TestKindAliasFallbacksKeepFamilyOne` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/lower; go test ./go/compiler/lower/ -count=1 -run '^TestKindAliasFallbacksKeepFamilyOne$'` | 1, the let row | TestKindAliasFallbacksKeepFamilyOne/let                                 | 101, `kind-alias fallback <row> was recognized` |

The catcher requires every listed row's witness, not one failing row. Each row is also in the machine form verify's Mutants step
runs by its name, `go/compiler/lower/enum-tag-kind-alias.mutants.md:<row>`: its patch is the row's mutation of
enum_tag_kind_alias.go (kindAliasMutations), and TestKindAliasFallbacksKeepFamilyOne goes red with it applied.

Rows the checker narrows by their alias (after, other_function, loop, getter,
assigned, destructured, shorthand) are also refused at full Lower with the
family 1 words, as they are on main ac79b0b5. The loop row holds an alias
outside a loop whose body writes the reference after the switch, which the
back edge carries into the next switch; condition 3's source range can't see
it, so condition 2 refuses any loop between.

The checker narrows nothing by a let alias or by an alias of another reference
(getCandidateDiscriminantPropertyAccess asks for a const whose initializer reads
the reference): TestKindAliasCheckerIgnoresLetAndOtherReference pins TS2339 for
both. So no let or other-reference program reaches the walk through its alias.
Those two rows read n.a under their own comparison, which proves it on main and
here alike; they agree with Node on JavaScript and sanitized native, and only
the direct recognizer line can see the Initializer and Let mutants there.

Step zero ran TestKindSetPredicateLieStopsAtCheckedRead with a switch in place
of the predicate, directly and through an alias. Its union has no open tag, so
the walk is never asked, and both forms behave alike on main ac79b0b5 and here.
Native's crash there is #svtsk2x, another owner's; no U7 test pins it.

TestKindAliasKeepsRule3350: a module-level let written by swap(), called
between the alias and the read, is recognized by the alias and then judged by
3350, as the direct switch is: since #qjcwp8v the read goes in .ts through A's
checked view, so the stale B stops loudly at current.a on every backend, and
in .a it's refused in 3350's words.

TestKindAliasClosureRebindKeepsRule3350 pins the closure-rebind roads: a
closure that rebinds the reference, called between the alias and the switch.
Language's a01 declares it in a parameter default (Node throws reading .a of
the B); Optimizer's two declare it before the alias, over a parameter and over
a let (Node prints undefined). No name in the alias-to-switch range writes the
reference, so kindAliasRewritten passes and the alias is recognized. These
roads are held by rule 3350 alone: since #qjcwp8v each reads in .ts through the
narrowed member's checked view and stops loudly at node.a on every backend, and
.a refuses each with `a read of node narrowed to A` (a01) or `to NA`
(Optimizer's) `where a call may have rewritten it (node is assigned inside a
function)`. No mutant here covers them;
they are 3350's rows, not kindAliasRewritten's. The never-rebound control
lowers in .ts and .a, agrees with Node and prints yes on sanitized native.
default_parameter, parameter_open and let_open use kindPredicateTypes' open
tag, so they reach the walk; parameter and let use closed tags and only show 3350.

The premise pin: TestKindAliasTagWriteThroughWiderViewIsRefused writes the readonly
tag through a wider view `{ kind: K }` between the alias and the switch, and must be
refused at that call as a readonly field made writable (family 4; family 3 holds a
mutable tag). The road rests on those refusals, not on its own walk.
