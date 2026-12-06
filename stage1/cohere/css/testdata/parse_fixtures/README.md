# Parse fixtures

Stage 1's CSS corpus takes cohere's inline PostCSS parse fixtures as inputs: every text, and every truncation of each
`postcss.json` text at a character boundary. Cohere held them as Go literals until its fixtures moved to recorded files
(cohere c075b4a19bd), and later cut its recorded inputs to the rows its own mutants need, so stage 1 keeps the whole
set here, as cohere 5360753e held it:

- `postcss.json` is `parseFixtures` in `internal/format/css/postcss/oracle_test.go`, 140 inputs.
- `postcss_scss.json` is `scssParseFixtures` in `internal/format/css/postcss/scss_oracle_test.go`, 123 inputs.

Each input keeps its name and text, in the order cohere listed them. The corpus reads only those two fields, so the
`malformed` flag cohere kept beside them is left out.

The overlays laid into cohere's `postcss` package (`../cohere_side_test.go` and `../composition_corpus_side_test.go`)
read these files from the repository the request names. The corpus keys each text as
`parse_fixtures/<file>/<name>` and each truncation as `truncations/postcss/<name>/<byte offset>`.
