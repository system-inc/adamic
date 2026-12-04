# testdata

The tail of `cohere_side_test.go` is cohere 5360753e's own case makers, copied byte for byte but for the `adamic` prefix on each name: `generateTree`, `writeTreeTolerant`, `generatePatterns` and `escapeName` from `internal/gitignore/differential_test.go`; `matchLines` and `shellWords` from `internal/gitignore/glob_test.go`; and `checkIgnoreExpectation`, its expressions, `checkIgnoreExpectations` and `buildCheckIgnoreFixture` from `internal/gitignore/check_ignore_corpus_test.go`. They make the generated trees at the request's seed and read git's t0008 and t3070 scripts into cases.

cohere has since replaced those live differentials with recorded trees and cases of its own (a23026e0, 91380dc6) and deleted the files, so stage1 keeps the makers as its own, and the comparison asks what it asked before.
