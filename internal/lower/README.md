# Fixed-tag write scan

Run the measurement from the repository root with an absolute tsconfig or entry TypeScript path.

```sh
ADAMIC_TAG_WRITE_SCAN=/absolute/path/to/tsconfig.json go test ./internal/lower -run '^TestTagWriteScan$' -count=1 -v
```

The tsconfig selects source roots. Adamic’s loader supplies the checker options, bundled library and embedded Node declarations. The first output line reports whether Node declarations loaded and gives the checker type of the `_fs` namespace import in `sys.ts`.

A function handed in from outside the program (a host callback or an API caller's transformer) that writes `kind` is outside the contract, since `kind` is readonly in the public `.d.ts`. Such a function counts as non-writing. Within the program, the proof holds only while no writing builtin is used as a value. One such use keeps calls through function values in the report.

`TAGWRITE` is a surviving row. `TAGCLEAR` records a computed write cleared by allocation reach and contributes to the type-cleared summary count. Reach uses the allocation flow graph on private measurement IR. An untracked producer keeps the write in the report. A row with unknown reach lists up to 20 source producers with their locations, excerpts and unprojected forms.

`TAGCALLEE` records the checker’s callee type, signature declaration file and optional-chain lookup for the two transformer map calls. `TAGGENERIC` lists direct call sites for surviving computed writes in `core.ts`’s `assign` and `extend`, with the checker’s instantiated `T` and a carrier witness when available. The escape flag records observed uses of the function as a value.
