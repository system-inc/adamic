# Mutants for #vt5112a's wave 1

Each is a wrong version of the runtime regex compiler planted on top of the head, with the row it must turn red. Wave 1
moves the compiler's walks and its V8 check onto heap stacks, so a pattern's nesting costs heap, not C stack. Until wave
2, the parser's descent and the bytecode compiler still recurse once per level, so the constructor witness
(`TestRegExpRuntimeCompilerDepth`) can only reach the depth they hold, where a recursive walk would fit too. The V8 check
is the one pass a program can run alone: `TestRegExpRuntimeV8CheckStack` parses and compiles on the main thread and runs
the check on a 256 KiB thread, which a check recursing once per level can't fit at the held depth.

**M1, regex_v8_visit recursive again.** The V8 check's walk goes back to calling itself once per disjunction, quantifier
and group, as it did before wave 1 (regexp_compile_v8.c), with every term's check unchanged. Its answers are the same, so
only its stack shows it: at the optional shape's 3,000 sanitized levels the 256 KiB thread overflows.

| Mutant | Patch | Red | Run |
|---|---|---|---|
| M1, regex_v8_visit recursive again | `internal/native/mutants/regexp-compile-depth/v8-visit-recursive.patch` | `TestRegExpRuntimeV8CheckStack/optional/sanitized` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/native; go test ./internal/native/ -count=1 -run '^TestRegExpRuntimeV8CheckStack$/^optional$/^sanitized$'` |
