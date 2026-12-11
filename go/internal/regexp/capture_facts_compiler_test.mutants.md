# Mutant for the compiler capture table test (#g7nnryf)

`go/internal/regexp/capture_facts_compiler_test.go`, `TestCaptureFactsCompilerTable`, where it asks `go/internal/submodules`
for the TypeScript submodule's path before walking `tsc/testdata/fixtures/compiler` under it. Old:

```go
	typeScript, err := submodules.Path("../../..", "TypeScript")
```

New, a name no `.gitmodules` declares, as a reader would that spelled the path or looked it up wrong:

```go
	typeScript, err := submodules.Path("../../..", "TypeScriptX")
```

Run: `go vet ./go/internal/regexp/ && go test -count=1 ./go/internal/regexp/ ./go/internal/submodules/ ./go/internal/compiler_census/ ./go/command/adamic_gate/parallel_census/`, sealed, after `sandboxed_repositories`, at the mutant's commit a3e680bdc1 (Loom job J-5xsrnpd).

Red, exit 1, one test, in the helper's refusal: `TestCaptureFactsCompilerTable`, at
`capture_facts_compiler_test.go:34: ../../..: no submodule is named "TypeScriptX"; found "TypeScript" at cohere/TypeScript
(cohere/.gitmodules), "cohere" at cohere (.gitmodules)`. The rest of `go/internal/regexp`, and `go/internal/submodules`,
`go/internal/compiler_census` and `go/command/adamic_gate/parallel_census`, stay green, so the test walks the path the helper
reads and never falls back to one of its own.
