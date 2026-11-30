# Fixed-tag write scan

Run the measurement from the repository root with an absolute tsconfig or entry TypeScript path.

```sh
ADAMIC_TAG_WRITE_SCAN=/absolute/path/to/tsconfig.json go test ./internal/lower -run '^TestTagWriteScan$' -count=1 -v
```

A function handed in from outside the program (a host callback or an API caller's transformer) that writes `kind` is outside the contract, since `kind` is readonly in the public `.d.ts`. Such a function counts as non-writing. Within the program, the proof holds only while no writing builtin is used as a value. One such use keeps calls through function values in the report.

`TAGWRITE` is a surviving row. `TAGCLEAR` records a computed write cleared by allocation reach and contributes to the type-cleared summary count. Reach uses the allocation flow graph on private measurement IR. An untracked producer keeps the write in the report. A row with unknown reach lists up to 20 source producers with their locations, excerpts and unprojected forms.
