# Unknown element read mutants

Apply each patch independently from the repository root, run its test, then reverse the patch.

| Patch | Test selection for `go test ./internal/oracle/ -timeout 90m -count=1 -v -run` | Expected failure |
| --- | --- | --- |
| `v1-fixed-reference.patch` | `'^TestUnknownElementRead$/^numbers$'` | The sanitized native read treats raw number slots as having no references. It exits 0 and prints two `undefined undefined` lines where Node prints `number 7` and `number -2.5`. |
| `v2-no-backstop.patch` | `'^TestUnknownElementReadTupleStop$'` | Both backends bypass the tuple stop. They leave the expected exit-70 path. |
