# Family 59 wildcard RegExp mutants

Use `git apply --unidiff-zero` for each patch on the wildcard RegExp change. The expected failure is a behavioral assertion within the named test.

| Mutant | Patch | Red | Run |
| --- | --- | --- | --- |
| Admit escaped `1` through the shared recognizer | [widen.patch](testdata/regexp_wildcard/mutants/widen.patch) | `TestWildcardRegExpStop` | `go test ./internal/oracle -run '^TestWildcardRegExpStop$' -count=1` |
| Omit the JS grammar check | [javascript.patch](testdata/regexp_wildcard/mutants/javascript.patch) | `TestWildcardRegExpStop` | `go test ./internal/oracle -run '^TestWildcardRegExpStop$' -count=1` |
| Compare the utility owner with the command-line owner's digest | [owner.patch](testdata/regexp_wildcard/mutants/owner.patch) | `TestWildcardRegExpOwner` and opt-in `TestWildcardRegExpAdaptedPins` | `go test ./internal/lower -run '^TestWildcardRegExpOwner$' -count=1` |
