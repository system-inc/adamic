# Adamic

> In dedication, with gratitude, to Kenneth Lane Thompson, whose work we stand on. - Kirk and Ahra

You're working on Adamic: TypeScript whose types are true, compiled to native code through C, on every core, with no garbage collector. Read `README.md`, `Adamic.md` (the language, approved by Kirk, its memory model and its rulings) before you change anything. The goals, in order: cohere compiled by Adamic, faster and leaner than Go cohere; TypeScript's own compiler compiled by Adamic, faster than typescript-go; Claude Code compiled by Adamic; and the code that runs Ahra's body.

## The layout

- `go/command/adamic`: `adamic types | c | js | build <file>`, `adamic worker <entry>`, `adamic --help` and `adamic --version`; `adamic --help` is the whole contract.
- `go/compiler/load`: typescript-go in process. Adamic's compiler options are set in code, `.a` files are shown to the checker as TypeScript, the 0.1 library is embedded.
- `go/compiler/ir`: the typed tree IR.
- `go/compiler/lower`: the checker's types to IR. `NotYet` means stage 0 hasn't learned it; `Refused` means 0.1 forbids it, with the fix. `refusals.go` is the up-front refusal pass.
- `go/compiler/native`: IR to C11 (`emit.go`) plus the runtime (`runtime/*.c`, embedded), compiled by clang with `-Wall -Wextra -Werror -pedantic`.
- `go/compiler/javascript`: the second backend, IR to JavaScript, carrying the same inserted checks as native.
- `go/internal/flow`: a control-flow graph built from the IR, with single assignment lifted from cohere's high-level IR, for the analyses reuse in place and arenas need (#5jck546).
- `go/tests/oracle`: the differential test. Every fixture runs three ways: its source on Node (the truth), native under ASan and UBSan, and the JavaScript backend on Node. stdout, stderr and the exit code must match byte for byte, and every program that finishes must leak nothing.
- `libraries/cohere/`: a submodule (cohere, which carries typescript-go). Public over HTTPS, so any machine fetches it without a key: `git submodule update --init --recursive --depth 1`.

## Compiler file ownership

Whole functions are kept together; trace extracted files with `git log --follow -C1% -- <file>`.

Who holds what. The compiler is one Square, @system_adamic_compiler, and its Circles. A change goes to the Circle that holds its files. A change crossing two Circles names both, and each reads the other's head before it goes up.

- **Lower** (@system_adamic_compiler_lower): `go/compiler/lower`, `go/compiler/load` (its checker setup and `prelude.d.ts`), `go/compiler/ir`. It holds when a program is refused or NotYet, and the types that carry it.
- **Diagnostics** (@system_adamic_compiler_diagnostics): the words of every refusal, NotYet and panic, and where it points. In `go/compiler/lower/refused.go`, Lower owns the types and when they fire, and Diagnostics owns the message text and format. One head at a time on that file.
- **Emit** (@system_adamic_compiler_emit): IR to C, the `emit*.go` files listed below (`emit_slots.go`, element and entry lookups and their presence, included), `units.go` (the shape of units and functions), the view, union, class and library emitters, and `go/compiler/javascript`.
- **Optimizer** (@system_adamic_compiler_optimizer): `borrow.go`, `element_borrow.go`, `reuse.go`, `region.go`, `devirtualize.go` and `go/internal/flow`. `emit_ownership.go` is shared with @system_adamic_runtime.
- **Performance** (@system_adamic_compiler_performance): the compile clock, which means the build path in `native.go` (clang invocation, caching, linking), `build_runtime.go`, `library.go`, `jobserver.go`, and the timing lines in `units.go`. Emit reviews any change to `units.go`. `library.go` and `build_runtime.go` are runtime archive inputs, so @system_adamic_runtime clears them. In `native.go`, Emit keeps its C text helpers (`cString` and the like).
- **CLI** (@system_adamic_compiler_cli): `go/command/adamic`, `target.go`, its flags, exit codes, the shipped toolchain and cross targets, and `go/command/adamic_admission_delta`.
- **Correctness** (@system_adamic_compiler_correctness): stage 3, tsc compiled by Adamic, and its adaptations under `adamic/language/`.
- The Square keeps `go/tests/oracle` and anything crossing three or more Circles.
- Outside the compiler, two packages a compiler head can reach: `go/internal/split` (the WebAssembly split) is @system_adamic_platforms_web_assembly's, and `go/internal/worker` (the purity check behind `adamic worker`) is @system_adamic_runtime's. A compiler head that touches either names that reader.

- Native emission: `emit.go` owns program assembly and emitter state; `emit_functions.go` signatures, calls and returns; `emit_statements.go` statements and loops; `emit_expressions.go` expression dispatch and operators; `emit_branches.go` short-circuit branches; `emit_ownership.go` retain/release and temporaries; `emit_values.go` C value representations; `emit_locals.go` globals, locals and capture cells; `emit_objects.go` shapes, fields and method thunks; `emit_arrays.go`, `emit_maps.go`, `emit_numbers.go` and `emit_strings.go` own their named areas. Existing `library_*.go`, `regexp.go`, `class_inheritance.go`, `reuse.go` and `region.go` retain their specialized work.
- Lowering: `lower.go` owns entry orchestration and state; `diagnostics.go` diagnostic types and descriptions; `modules.go` module order and registration; `functions.go` signatures, parameters and bodies; `statements.go` statement dispatch; `locals.go` bindings, captures and constants; `assignments.go` writes and compound updates; `control.go` conditions and loops; `prelude.go` console and panic recognition. Existing expression, class, collection and library files retain their areas.
- String runtime: `string.c` remains the sole translation unit, including private `string_{build,decode,trim,walk,builder,slice,repeat,search,replace,split}_impl.h` implementations in their original order. These headers own allocation/concatenation, decoding, trimming, unit walking, buffers, slicing, repetition/padding, searching, replacement and splitting respectively. Relative-index and affix entry points stay in `string.c`; existing string cache, sharing, append, case and normalization `.c` files retain their areas. Include implementation headers only from `string.c`, preserving static linkage.

## The doctrine

- **Never a silent miscompile.** Wrong output that looks right is the worst thing a compiler can do. Every change is held by the oracle against Node.
- **Prove every check can fail.** A green run proves nothing until a mutant fails it. The mutant must be catchable only by the check you're proving (one killed by `-Werror` doesn't count), and it must change real input (string literals are immortal, so a use-after-free fixture needs strings the program builds). Say which mutant you ran and that it was caught.
- **Read Node's side first** when a fixture disagrees: the fixture can be wrong too.
- **Not yet and never are different promises.** Something stage 0 can't compile yet says `NotYet` with where and what; it never reaches clang as bad C, and it never compiles wrong.
- **No garbage collector**, not as a fallback, not for now.
- **Trust the artifact, not the story.** Report what you ran and what it printed, what you covered and what you didn't, and keep what you observed apart from what you infer.

## The gate

Loom is the gate, and Adamic's own steward runs it: `go tool steward verify` is the same steps wherever it runs. No Go builds or tests run on Kirk's Mac. They run as Loom jobs at a commit (`ahra loom job --help`).

### How a change reaches main

1. **Branch from today's `origin/main`, in a worktree of your own.** Cut an old branch again onto main under a new name. Merge main into a branch only to settle a conflict in one that's already accepted, so its readers can still follow it.
2. **Test it.** Run the tests of every package your change touches in a Loom job, and give each new check a mutant that turns it red.
3. **Run a merge's quick steps over it, merged with main,** by the lines below. It takes about five minutes, and up to 25 for a change to the compiler. A merge stops at the first step that fails, and the changes queued behind it are tested again.
4. **Push, and open a pull request** whose title names exactly one AhraOS task, like `(#abc1234)`. Say in it what you ran and what it doesn't show.
5. **Ask for the review and the accepts,** once step 3 is green, so nobody reads a commit that will move. Your Square reads every change before it goes in, and Loom doesn't check that they did. `ahra loom accepts adamic --pull-request <n>` names each seat that has to accept as well. Ask with a comment on the task that opens with that one name, and give the pull request, the full commit and step 3's job. Whoever accepts runs `ahra loom accept adamic <branch> <full commit> --task <id> --yes`. A row counts for that one commit, and a comment doesn't count.
6. **Put it in the merge queue,** by the lines below. A change that stands on another goes in once the other is on main. Loom's `integrate` check merges it onto main in a copy, runs every step and the whole suite there, and main moves only when that's green.
7. **If it's refused, take it out of the queue at once,** since the changes behind it wait on it. Read in its Loom job which step or test failed, fix it, and go back to step 3. The rows were for the old commit, so the new one needs them again.

The lines for step 3, pasted in `~/Projects/ahra`. `$a` is your worktree of adamic, `$c` the commit, `$t` the task, and `$p` an empty folder of your own. They judge your commit merged with main, as the queue does, since a change can be fine alone and not together with what landed meanwhile:

```sh
git -C "$a" fetch -q origin main
m=$(git -C "$a" commit-tree "$(git -C "$a" merge-tree --write-tree origin/main "$c")" -p origin/main -p "$c" -m "a trial merge, never pushed")
git -C "$a" diff --binary --full-index origin/main "$m" > "$p/change.patch"
git -C "$a" rev-parse "origin/main^{tree}" > "$p/base-tree"
git -C "$a" rev-parse "$m^{tree}" > "$p/head-tree"
git -C "$a" show origin/main:go/setup/before-queue-job.sh > "$p/run.sh"
ahra loom job 'source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_repositories && bash probe/run.sh' \
  --kind proof --task "$t" --title "A merge's steps before its tests" --at "adamic@$m" --probe "$p" --size F16 --ceiling 45m
```

The lines for steps 6 and 7. `$n` is the pull request and `$c` the full commit that was accepted, so a head that has moved since isn't queued:

```sh
id=$(gh pr view "$n" --repo system-inc/adamic --json id,headRefOid --jq "select(.headRefOid==\"$c\")|.id")
gh api graphql -f id="$id" -f query='mutation($id:ID!){enqueuePullRequest(input:{pullRequestId:$id}){mergeQueueEntry{position state}}}'
# Out again, for step 7:
gh api graphql -f id="$id" -f query='mutation($id:ID!){dequeuePullRequest(input:{id:$id}){mergeQueueEntry{state}}}'
```

What those quick steps have refused lately:

- A renamed file that some line, a README's included, still calls by its old name.
- A change under `go/tests/typescript/fixtures/` or `go/progress/meter/`, other than a Go test or test data, with no file whose name says `mutant`.
- An edited `*.mutants.md` that is prose. It needs the table a machine can run, with a patch for each row.
- A change in an adapter's folder, under `adamic/language/adapt/`, without its ledger entry, its mutants and a test of what it emits (`Adaptation`).
- A change under `go/internal/apple/`, a test there too. It needs a Mac's record, and a pull request can't bring one yet (`Darwin`, #4vs808e).

The suite then refuses an edited product recipe that no run has covered. The failing test prints the command for one.

### By hand

On a Linux box, the whole suite runs products first. A plain `go test ./...` fails: every consumer refuses with "product not built ahead". So:

```
gofmt -l go/command go/internal
go vet ./...
# 1. Every TestProduct_* in waves: a product starts only after the products go/command/steward/policy/product-order.json says it waits for.
# 2. Then everything else, reading those products:
ADAMIC_GATE_UNCACHED=1 go test -count=1 -timeout 30m -skip '^TestProduct_' ./... > "$TMPDIR/test.log" 2>&1; echo "exit=$?"
```

The oracle caches fixture observations under the user cache directory. It still regenerates C and
JavaScript and rechecks ordinary comparisons and recorded counts. Timed stream and permission probes
reuse successful checks only with the same full harness and inputs. Changing a fixture, compiler output,
runtime library, Node version or test harness invalidates the affected observations.
`ADAMIC_GATE_UNCACHED=1` bypasses all oracle result caches. **Integration always runs uncached before
main moves.** Ordinary worker gates may use the cache. Keep `-timeout 30m` for the complete gate.

The input tests drop to uid 65534 when run as root, so TMPDIR must be world-traversable (for example /tmp/adamic-gate, mode 1777) and Node must not live under /root. A new counted fixture needs its committed file under go/tests/oracle/testdata/counts/ (layout and columns in README.md there): `go test ./go/tests/oracle -run TestCountsAreRecorded -count=1 -args -update-counts`.

cohere's port to Adamic (its formatters, lint rules, the typescript-go scanner and parser they read, and their Go oracles) lives in cohere's own repository, under `adamic/`, beside the Go it is held to. A lint rule or a port change goes there.

Send test output to a log and read the log. Never pipe a test run into `head` or `tail`: it kills the run mid-way and can orphan the fixtures' processes. Tests are parallel by default; a test that can't be says why in a "Not parallel:" comment.

On Linux there's no `leaks` tool: LeakSanitizer (part of ASan there) does that job. On macOS the leak check is the counted build, whose allocations must be its frees and its values in regions, then `leaks --atExit` on the same binary for malloc memory outside the counts; `leaks` alone can't see a leaked value, since the size-class allocator's chunks stay reachable.

## Adamic's own code passes Adamic's own gate

cohere checks and formats every Adamic program in this repository, `.ts` and `.a` alike. Two projects split them as Load splits programs: a program Load gives Node's declarations checks in the Node project, `go/compiler/load/projects/node/tsconfig.json`, with the pinned `@types/node` and the Node prelude, and every other in the root's `tsconfig.json`, the standalone project, which excludes the Node project's files by name so each file has one project. The root is a project with files, never a solution file of references alone, because cohere's file mode (`cohere --fix <file>`, which a generator formatting its output runs) builds the nearest `tsconfig.json` whole and stops at one that holds no files. It doesn't reference the Node project either, since a project with files may only reference composite projects that emit. cohere finds the Node project by its name and gives each file to the nearest tsconfig that includes it. Each carries the compiler options stage 0 sets in `go/compiler/load/load.go` (keep the two identical), the prelude Load roots, and `"sourceExtensions": [".a"]`, which cohere's TypeScript reads and stock tools ignore. `go run ./go/compiler/load/projects` writes both from Load's own predicate, and its test fails when they differ, so rerun it after adding a program or changing what one imports. The type diagnostics cohere still reports there are each named, with why, in `go/compiler/load/projects/expected_diagnostics.json`. `Cohere.ts` turns on `cohere:typescript` (soundness, style and correctness) and ignores the files that are wrong on purpose, for these reasons:

- `go/compiler/load/testdata/0.1/refuse/**`: Adamic.md's five refused programs, whose job is to be refused.
- `go/tests/admission/review/**` and `go/tests/admission/witnesses/**`: reviewers' probes, written to break things, kept as the admission corpus's review and witness programs since review/ left on Dec 10.

## Working here

- Write code that reads like the code around it: plain Go, comments that say why, names spelled out in full.
- Never overwrite a file wholesale; edit it. Never force-push, never rewrite history, never delete a branch you didn't make.
- Once a day, Loom's branch sweep moves dead branches to `refs/archive/<name>` at the same commit (#ja2dzrt). A dead branch is one whose change ended more than a day ago, or one that was never a change and has sat at one sha for three days. `main`, `loom/*` and `release/*` are never moved, and neither is a branch whose change is live or that adamic awaits. Nothing is lost: `git fetch origin refs/archive/<name>` reads one, and `git push origin refs/archive/<name>:refs/heads/<name>` brings it back. Each day's moved names and shas are on #ja2dzrt, so one search finds a branch you come back to.
- Shell state doesn't persist between Bash calls, so a variable set in one call is empty in the next. Set any variable in the same command that uses it, and write removals as `rm -f "${S:?}/name"`: an unset variable then stops the command instead of collapsing the path to `/`. Delete only named files under the scratch directory or the repository, never by a path that begins with a bare variable. `.claude/hooks/guard-removals.mjs` refuses a command that breaks this and says why, so no one has to press Deny.
- Commit messages say what changed and why, in plain sentences. The first commit was `stuff`, after Ken; only the first one gets to be.
- No em-dashes in docs, comments or commit messages.
