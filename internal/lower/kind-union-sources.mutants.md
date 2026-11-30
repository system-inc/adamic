# Kind-union writes through a union source, and their mutants

`castRoad` (cast_proof.go) routes a union source to `kindUnionCast` only where `unionMemberProof`'s writable-union
gate would refuse the cast (`unionMemberWriteGate`, asked by both). `kindUnionCast` admits a union source whose
every member is an object type with a required literal tag, and `kindUnionExpressionCast` answers for a union source
only where `castProof` routes the cast to the kind-union road, so a write is never judged by a tag the cast didn't
test. A source that isn't a union is answered as B was. Each mutant below was run on Codex lane 6b0d8e66, round 5,
and turned its pin red as the last column says (#1h9rbbr).

| Mutant | Patch | Red | Run | What goes red |
| --- | --- | --- | --- | --- |
| The routing dropped: a union source never reaches kindUnionCast | `internal/lower/mutants/kind-union-sources-no-union-source.patch` | `TestKindUnionSources` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestKindUnionSources$'` | mutable.ts refuses at the writable-kind gate, 12:6 |
| Every union source routed, not only what the writable-union gate refuses | `internal/lower/mutants/kind-union-sources-route-all-unions.patch` | `TestKindUnionSources` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestKindUnionSources$'` | blast-radius-probe.ts stops at its write on the carrier OtherA, 6:5 |
| A source member's tag taken from its declared type, not its literal | `internal/lower/mutants/kind-union-sources-declared-tag.patch` | `TestKindUnionSources` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestKindUnionSources$'` | open-tag.ts no longer refuses at 12:6, and stops elsewhere at 17:7 |
| The written target no longer held to an assignment's left side | `internal/lower/mutants/kind-union-sources-assignment-left.patch` | `TestKindUnionSourceAssignmentReadUsesWideProof` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestKindUnionSourceAssignmentReadUsesWideProof$'` | read-right.ts's read takes two tags in place of the wide proof's three |
| An erased cast's write proof asks castProof, as round 3 built it | `internal/lower/mutants/kind-union-sources-erased-asks-castproof.patch` | `TestKindUnionSources` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestKindUnionSources$'` | erased-cast.ts stops at its write on the carrier D, 11:5 |
