# The fork's corpus

`TestCssPrinterAgreesWithTheFork` holds Go cohere's printer to cohere's Prettier fork, reading the fork's answers
from `../fork_answers`. The fork left cohere (cohere c075b4a19bd), and its bundles live only in old objects, so its
answers can't be recorded again once those are gone. The comparison therefore reads the inputs it was recorded for
from these copies, never from the live files, which follow cohere's pin. Go's answers to them stay live.

Each file is a byte-for-byte copy at its repository path, with `.txt` after its name, so no stylesheet or Go walk
reads it as its own:

- `cohere/internal/format/css/**/*_test.go.txt`: cohere's css test files at cohere ffafaaf2. The corpus takes every
  string constant in them, keyed by its place (`pinned/...`).
- `cohere/internal/format/css/testdata/**` and `cohere/internal/typescript_language/rules/tailwind/**`: the
  stylesheets of the two cohere corpus roots at cohere ffafaaf2, keyed `repository/<path>:0`. The Prettier tests
  among them keep Prettier's `LICENSE` beside them. The usage comment in tailwind's `independent_theme.css` names a
  theme path under a home directory; it is carried as cohere has it, since the copy and the fork's answers hold its
  bytes.
- `stage1/cohere/css/testdata/audit-form-feed.css.txt`: the stylesheet of stage 1's own corpus root, at adamic
  c1b002fe82.

The rest of the corpus is stage 1's own: the parse fixtures (`../parse_fixtures`), their truncations, and the
generated texts. The overlay laid into cohere's postcss package (`../cohere_side_test.go`) enumerates the corpus
from these copies when its request names this directory as `Frozen`, under the same keys as the live corpus, so
the fork's recording answers exactly these cases.
