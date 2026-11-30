# Unknown element read mutants

Each patch is an intentionally wrong version of the change, kept unapplied. Apply one from the repository root,
run its test, then reverse it.

| Patch | Test selection for `go test ./internal/oracle/ -timeout 90m -count=1 -v -run` | Expected |
| --- | --- | --- |
| `v3-no-tuple-reach.patch` | `'^TestUnknownElementReadKeptStops$/^tuple-field$'` | Red. A held object's tuple field reaches the decoded read, so tuple-field.ts lowers where the pin wants the handoff's tuple stop (natively its JSON then stops at run time, "JSON union lacks proven container metadata", where Node prints the object). |
| `v4-scalar-admitted.patch` | `'^TestUnknownElementReadKeptStops$/^(numbers\|json-scalar)$'` | Red. A `number[]` handed to `readonly unknown[]` lowers, so numbers.ts and json-scalar.ts miss their handoff stop (natively json-scalar.ts's JSON faulted under the sanitizer, Language's must 1). |
| `v1-fixed-reference.patch` | `'^TestUnknownElementRead$/^mixed$'` | Survives, by design. Since scalar arrays stop at the handoff, only reference storage reaches a read with no target, so the fixed reference layout this patch forces is the one layout there is. It went red on numbers.ts in lane unknown-reads round 4, before the scalar admission was dropped. |
| `v2-no-backstop.patch` | `'^TestUnknownElementReadKeptStops$/^tuple-brand$'` | Survives, by design. A tuple in an element's reach now stops at compile time (unknownElementView), so the run-time backstop for a tuple or an undecodable slot can't be reached. It went red on both backends in round 4, before the compile-time stop. |
