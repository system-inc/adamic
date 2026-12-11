# Mutant for the TypeScript pin test (#g7nnryf)

`go/compiler/load/pin_test.go`, `TestTypeScriptIsThePinnedCommit`, where it asks `go/internal/submodules` for the TypeScript
submodule's path. Old:

```go
	path, err := submodules.Path("../../..", "TypeScript")
```

New, a name no `.gitmodules` declares, as a reader would that spelled the path or looked it up wrong:

```go
	path, err := submodules.Path("../../..", "TypeScriptX")
```

Run: `go vet ./go/compiler/load/ && go test -count=1 ./go/compiler/load/ ./go/internal/submodules/ ./go/internal/compiler_census/ ./go/command/adamic_gate/parallel_census/`, sealed, after `sandboxed_repositories`, at the mutant's commit 5e26ff1e81 (Loom job J-jkf6d5e).

Red, exit 1, one test, in the helper's refusal: `TestTypeScriptIsThePinnedCommit`, at `pin_test.go:26: ../../..: no
submodule is named "TypeScriptX"; found "TypeScript" at cohere/TypeScript (cohere/.gitmodules), "cohere" at cohere
(.gitmodules)`. The rest of `go/compiler/load`, and `go/internal/submodules`, `go/internal/compiler_census` and
`go/command/adamic_gate/parallel_census`, stay green, so the test reads the path through the helper and never falls back to
one of its own.
