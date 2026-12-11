# What a native binary can't do, and what Adamic does instead

A native binary answers to the oracle, Node running the source, byte for byte on stdout, stderr and exit
code. A few things Node does from the source have no answer a compiled program can reproduce. This page
lists each, what Adamic does there, and which check holds that answer. The rule is the one
[wasm-limits.md](wasm/README.md) keeps: Adamic does the same thing another way that a ruling names and a
test pins on every side, or stops loudly. It never does something different quietly.

Each difference here is a row of `go/tests/oracle/testdata/backend_divergences.json`, which the oracle's
`ruledBackendDivergences` and the admission delta both read. Only Adamic adds a row.
A row pins Node's outcome, native's and the JavaScript backend's, each byte for byte, so membership never
excuses a change on any side. wasm32 is a native build and is held to the row's native outcome.

## Loading CommonJS modules

An Adamic program is an ES module, and a native binary has no module loader. tsc's `sys.ts` requires two
things inside a `try` whose `catch` handles a failure, so those two requires lower as the throw the catch
sees (Adamic's ruling, task #redxes2, Nov 3). Every other `require` stops with a named NotYet: a literal one
of anything else is never loaded, so this is never a way to run code.

### installed-layout

`require("source-map-support")` throws what Node throws where tsc 6.0.3 is installed, since it ships no
dependencies: an `Error` with code `MODULE_NOT_FOUND` and the message `Cannot find module
'source-map-support'`. Node's message goes on with a `Require stack:` naming the requiring file, and its error
has a `requireStack` own property holding the same path. That path is the running module's own, which has no
reproducible native answer yet, so native gives the name, the code and the message's first line only. tsc's
catch ignores the error, so tsc observes nothing of the difference.

Held by: `node_commonjs_require_missing.a` and its uncaught variant, and `TestInstalledLayoutIsNodes`, which
measures Node's answer from a `typescript/lib/_tsc.js` laid out as npm installs it, so a change in Node's
answer fails it.

### no-javascript-plugins

A `require` of a path computed as the program runs is tsc's plugin load. It evaluates the path, then throws an
`Error`, with no code, whose message is `Cannot load JavaScript module '<path>': a native Adamic program can't
run JavaScript; run it on Node to load modules at run time`, in Diagnostics' words. Stock Node would load the
plugin; a native binary can't run JavaScript. tsc's catch returns the error as the load's
result.

The row reaches any computed path, whatever it holds when the program runs: a path naming a builtin such as
`"fs"`, built from a variable or a template, throws the same Error, where stock CommonJS Node would load the
builtin. A literal is judged past parentheses, assertions and non-nulls, so `require("source-map-support" as
string)` is installed-layout's literal and `require("fs" as string)` keeps its NotYet; only a value the
program computes takes this row.

Held by: `node_commonjs_require_computed.a` and its uncaught variant, which also makes two computed requires
in one program.

## The source on Node

The oracle runs every program as an ES module (`go/tests/oracle/node/node.mjs`), where `require` isn't defined: the source
of each fixture above throws a `ReferenceError` there, before a computed path is ever evaluated. That is
pinned in each row too, as Node's side.

### node-without-inspector

The literal requires of inspector, node:inspector and inspector/promises throw
Error with code ERR_INSPECTOR_NOT_AVAILABLE and message Inspector is not available,
as Node v24.19.0 built --without-inspector does. Its coded String(error) brackets
the code. Native, generated JavaScript and WASI give the same throw; the original
source runs as an ES module and gives ReferenceError for require instead.

The node-without-inspector ruled rows pin both caught and uncaught results.
TestInspectorUnavailableIsNodes measures the CommonJS load under the configured
Node. No inspector member is admitted by this binding. Ruling: @system_adamic and
@system_adamic_platforms, task #cn4yapb, November 5, 2026.

## Native builds

`adamic build program.a -o program` selects `Options.Release`. Native builds
without counters or sanitizers use `-O2 -flto=thin`. Linux links with lld;
macOS uses its platform linker. clang, llvm-ar and the linker must support
the same LLVM bitcode. Missing tools fail the build.

`Flags` supplies compilation flags; `LinkFlags` keeps every flag at the link,
where ThinLTO generates code. `-ffp-contract=off` preserves Node rounding and
`-fno-optimize-sibling-calls` preserves stack exhaustion checks. Linker selection
never reaches warning-strict runtime compilations. Split units, supplied runtime
archives and the checker bridge retain their existing paths and feature flags.
The external Go checker archive remains machine code.

Ordinary tests and fuzzing leave Release false. Counted, ASan, TSan and WASI
builds keep their prior flags even when Release is true. Runtime and split-unit
cache keys already include every compilation flag, keeping bitcode distinct
from ordinary objects. Shipped oracle archives have their own declared variant.

Release tests compare arithmetic and recursive programs to Node. The FMA fixture
loads operands from arguments; on an FMA-capable host its native test also removes
contraction protection from the program link and checks that the output differs.
The oracle's one-byte output mutant proves the release comparison can fail.
Each release witness and runtime product group has its own top-level test.
The historical optional whole-fixture release lane is deferred until it has
bounded family ownership; these tests cover the release policy's direct witnesses.

## Deterministic runtime statics race fixtures

Normalization and exit-flush checks instrument temporary runtime snapshots. Guarded
and mutant snapshots use identical fixtures and relaxed atomic gates. Shipping
runtime synchronization is unchanged by these hooks.

`normalization_race.c` selects two callers. The first performs a real cache write
and pauses before returning. The second waits for that write, accesses the same
cache slot, then releases the first. Hooks cover both writes and cache-hit reads.
Both callers use identical input so a wrong-result abort cannot preempt the race
report. NFC of decomposed `é` exercises classes and pairs; NFD of composed `é`
exercises mappings. Controls retain thread-local caches; each mutant removes only
its target cache's thread-local declaration.

`exit_race.c` pauses one real worker after `buffer` increments `output_used`,
while it owns `output_lock` and before it appends the newline. The caller waits
for that writer and exits. The guarded finish releases the writer before normal
pool shutdown and the locked flush. The mutant removes shutdown and locking,
flushes while the writer is held, and only then releases it.

The gates use lock-free relaxed atomics, forcing the runtime accesses without
creating a happens-before edge between them. Each normalization unit and each
exit-flush variant runs three fresh processes at each of four and sixteen
workers. Mutants require unsuccessful exit and an explicit TSan data-race report
naming the intended function. A plain abort, timeout, compilation failure, or
unrelated report cannot satisfy the check. Controls require successful exit,
expected output, and no sanitizer report.

The shape registry fixture separately gives each of four workers fresh metadata
in each of 64 barrier rounds. Distinct entries keep all workers on the push path;
sharing an entry could let a late worker acquire its registered flag and skip
the registry access. Dynamic property reads still check for lost pushes and
self-linked entries.

Run `TestRuntimeStaticsProtectionMutantsUnit00` through `Unit10`,
`TestRuntimeStaticsSignalAndExit`, and `TestRuntimeStaticsAreListed` in
`go/compiler/native`. The normalization units are `Unit08` through `Unit10`;
`TestRuntimeStaticsParallelUnit11` is the clean shape registry control.

### Host runtime storage audit

`adamic_start` calls `adamic_host_start` once, before user code can start
parallelMap's lazy worker pool. Thread creation and the pool scheduler publish
those startup writes. The startup API is not a worker operation; callers must
not restart the runtime while workers run.

| Static in host_runtime.c | Writers and timing                                                                | Readers and protection                                                                                                                              |
| ------------------------ | --------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| saved_count              | adamic_host_start, before the pool starts                                         | adamic_host_argv; immutable during worker execution                                                                                                 |
| saved_values             | adamic_host_start, before the pool starts                                         | adamic_host_argv; borrowed argv and its bytes live unchanged until process exit                                                                     |
| identity_bytes           | capture_executable_identity during startup; release_identity at exit              | adamic_host_exec_path and its argv/executing-file callers; cleanup explicitly shuts down and joins the pool before freeing and clearing the pointer |
| identity_length          | capture_executable_identity during startup                                        | adamic_host_exec_path; immutable while workers run                                                                                                  |
| identity_error           | static initialization, then adamic_host_start on capture failure                  | adamic_host_exec_path; immutable while workers run                                                                                                  |
| identity_saved           | adamic_host_start, before the pool starts                                         | adamic_host_start only; the once-only startup contract excludes concurrent calls                                                                    |
| exit_lock                | static mutex initialization; pthread mutex operations thereafter                  | setter and getter serialize both exit fields, including worker calls and natural-exit status reads                                                  |
| exit_present             | adamic_host_set_exit_code under exit_lock                                         | adamic_host_exit_code under the same lock; adamic_host_exit_status delegates to that getter                                                         |
| exit_value               | adamic_host_set_exit_code under exit_lock                                         | adamic_host_exit_code under the same lock; presence and value are one coherent snapshot                                                             |
| monotonic_origin         | capture_clock_origin constructor before main and the pool                         | adamic_host_performance_now; immutable during worker execution                                                                                      |
| epoch_origin             | capture_clock_origin constructor before main and the pool                         | adamic_host_time_origin; immutable during worker execution                                                                                          |
| backing_bytes            | adamic_host_backing_add/drop, including allocations and final releases on workers | adamic_host_memory_usage; all accesses are relaxed atomic operations, providing a race-free ledger without publishing payload storage               |
| eol                      | static ADAMIC_STRING initialization only                                          | adamic_host_eol and string consumers; a one-byte ASCII immortal literal, so retain/release and indexing never mutate it                             |

The new raw writer in adamic.c also accesses existing inventoried output,
output_used and broken storage. It now holds output_lock across both flushes,
write_text, and the broken read, like main's line writer. The exit-code mutex
and raw-output lock repair unordered writes that could occur while workers run.
No new storage was introduced by 29a in adamic.c, adamic.h, heap.c or typed_array.c;
the new host_runtime.h contains declarations only.

TestRuntimeStaticsHostWorkers exercises startup observations, clocks, the atomic
ledger, exit status and raw output on the real pool. Independent lock-removal
mutants must compile and produce an explicit ThreadSanitizer data-race report;
crashes, timeouts and mutex-misuse reports do not count as race evidence.

### Uint16Array extension, October 7, 2026

This unit adds no mutable static runtime storage. Uint16Array uses the existing
counted typed-array header and owner pattern, with a two-byte `uint16_t` buffer
allocated per owning array. A subarray retains its ultimate owner and points
into that buffer. The generic iterator retains the array. Existing heap freeing
releases owners, buffers and iterators; no new global cache or static counter is
introduced. This entry records this extension, not an inventory of earlier units.

### Native CLI timers

- `runtime-file:timers.h`: declarations only, no storage.
- `runtime-file:timers_impl.h`: included only by async.c. Provider is const.

| Audit key                             | Holds / writers and timing                                                                    | Classification                                                                            |
| ------------------------------------- | --------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `timers_impl.h:timers:1`              | Registration list owning callbacks and arguments; start, cancel, dispatch and teardown mutate | Loop confined. Every public operation checks host_loop_thread; no worker publishes timers |
| `timers_impl.h:timer_next_identity:1` | Monotonic registration identity; start increments, never reused                               | Loop confined under the same guard                                                        |

The native wait uses the existing host pipe and the nearest timer deadline; it
never creates a delivery thread. Custom host loop hooks with timers are named
NotYet. Timer entry destruction runs on the loop and dispatches graph references
through ordinary adamic_release.

### A shared string's locate cursor (#zbjp7m2)

| Audit key                        | Holds / writers and timing                                                                                                                                      | Classification                                                                                                                                                               |
| -------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `string_index.c:next_index_id:1` | The next index id; build() fetch-adds it, relaxed, once per index                                                                                               | Atomic counter, never otherwise read or written; ids never repeat in a process                                                                                               |
| `string_index.c:shared_cursor:1` | One cursor per thread for the shared index it located in last: the index's address and id, a unit and its byte offset; adamic_string_locate reads and writes it | Thread-local, never shared. The address is compared with an index reached through a live string and never dereferenced, so a freed index's stale entry is never read through |

A shared string's own index is never written after sharing: its cursor fields are written only while the
string is unshared. TestParallelSharedCursor and its two mutants (shared_cursor_id, shared_cursor_write)
hold both halves.

## Library JSON encoder contract

Source anchors without a revision mean `f5d34f90`; `l2:` means `23538b4f`.
**New** requirements are interfaces to implement, not existing base capabilities.
Node **24.19.0** decides serialization, hook calls and throws.

Compatibility with main `f9eebeca`: the record harness supplies a borrowed ordered
slot view with a complete explicit object descriptor and no heap shape. Its
descriptor count is the view's slot capacity; shaped allocations instead use their
shape count for bounds. Preserve this explicit view ABI and Node key order. It
does not supply runtime metadata for object unions or enable missing providers.

### 1. Runtime array element descriptors

Arrays must carry descriptors of their **actual stored elements** across factories,
copies and writes. `references` controls ownership only (`go/compiler/native/runtime/adamic.h:358`); it cannot distinguish
number from boolean, or string from object. Structural views cannot establish storage
(`go/compiler/lower/lowering_library_json_stringify.go:190`).

The element reader returns a borrowed `(adamic_value, const adamic_json_schema *)`
for each index below `array->length`. A homogeneous array reads
`array->elements[index]` with `schema->element`, exactly as
`go/compiler/native/runtime/json_stringify.c:176` does today. **New:** runtime factories
must carry that complete descriptor; heterogeneous arrays need a descriptor/tag
per stored element and an element reader exposing the same pair. They must not use
`adamic_json_tuple`: today's tuple reads `adamic_object` slots, not array storage.

| Resolved descriptor kind   | Slot read                                                        | Array JSON                                                               |
| -------------------------- | ---------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `number`                   | `.number`                                                        | Node number spelling; `-0` becomes `0`; NaN and infinities become `null` |
| `string`                   | `.reference` as `adamic_string *`                                | Quoted and escaped UTF-16 string                                         |
| `boolean`                  | `.boolean`                                                       | `true` or `false`                                                        |
| `null`                     | No payload read                                                  | `null`                                                                   |
| `object`                   | `.reference` as `adamic_object *`, complete actual field schemas | Recursively encoded object                                               |
| `array`                    | `.reference` as `adamic_array *`, complete element descriptor    | Recursively encoded array                                                |
| `undefined` / absent index | No payload read                                                  | `null`                                                                   |

Basis: `go/compiler/native/runtime/json_stringify.c:155`, `:164`, `:167`, `:184`;
string escaping is at `:75`. Optional numbers must be unpacked first (`:108`);
optional booleans must use tagged boxes, not a two-word struct in one slot
(`go/compiler/native/emitter_library_json_stringify.go:28`). **New:** an absent index needs
explicit presence metadata or an undefined tag; zero bits, false, NaN and null
references are not evidence of a hole. l2 handles direct literal holes separately
(`l2:go/compiler/lower/lowering_library_json_stringify.go:227`).

Without a descriptor, refuse **before reading slots** with
`JSON.stringify runtime array without complete element descriptors`. Do not guess
from ownership or the first element, even for an empty array. Today's lowerer
already refuses an unproven element type (`go/compiler/lower/lowering_library_json_stringify.go:184`).

### 2. Typed toJSON results

**New:** a runtime hook hands the encoder this logical tagged result:

```c
typedef struct adamic_json_result {
    adamic_value value;
    const adamic_json_schema *schema; /* non-NULL; schema->kind is the tag */
} adamic_json_result;
```

The schema describes actual storage and descendants and survives encoding/cleanup.
`null` and `undefined` have separate descriptor tags even when both payloads are NULL. A raw `adamic_value`
plus an ownership boolean is not an accepted result. Reference results transfer
one owned reference; release it once after use, including omission or failure.
Array element reads remain borrowed. Ownership is independent of the JSON tag.

Serialize number, string, boolean, null, and fully described objects/arrays as above.
Undefined and functions return undefined at the root, omit an object property,
and occupy `null` in an array (`go/compiler/native/runtime/json_stringify.c:144`,
`:155`, `:178`, `:263`). Refuse untagged/unknown results or incomplete container
metadata; never substitute `{}` or `null` for unsupported data. Unsupported BigInt,
Symbol, exotics and cycles remain refused pending Node-correct behavior and throws.

l2 currently calls a proven zero-argument closure, reads its untagged return and
substitutes one static schema (`l2:go/compiler/native/runtime/json_stringify.c:147`).
Its accepted return types are number/string/boolean/undefined or proven constant
arrays (`l2:go/compiler/lower/lowering_library_json_stringify.go:206`, `:568`); null, object
and union hook returns are not already enabled. **New:** the returned pair replaces
that static-schema assumption and extends cleanup beyond string/array
(`l2:go/compiler/native/runtime/json_stringify.c:163`). Call the hook once with its
actual receiver and key (root `""`, property name, decimal array index), before
replacer/encoding; do not call a returned object's own hook again at that same
position. Hooks observing receiver/key remain refused until that calling convention
exists. Propagate throws and stop encoding; l2's emitter already checks thrown state
(`l2:go/compiler/native/emitter_library_json_stringify.go:58`).

### 3. Union-returning methods

For an existing boxed union, inspect `value.reference->kind`, never the payload's
truthiness or the first instantiated return type. Normalize to the tagged pair
above before serialization; preserve the original owned box until cleanup.
Today's dispatch is
`go/compiler/native/runtime/json_stringify.c:112`:

| Runtime union tag     | Decode and output                                                                                                                    |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| NULL                  | Undefined, unless the proven descriptor's `null_reference` says null (`:105`); new results must distinguish both explicitly          |
| `adamic_kind_number`  | Unbox `adamic_number_box.number`; Node number spelling, nonfinite `null`                                                             |
| `adamic_kind_boolean` | Unbox `adamic_boolean_box.boolean`; `true` / `false`                                                                                 |
| `adamic_kind_string`  | Quoted/escaped string                                                                                                                |
| `adamic_kind_map`     | `{}` only for proven intrinsic Map/Set with no enumerable own additions                                                              |
| `adamic_kind_closure` | Root undefined / omitted property / array `null`                                                                                     |
| `adamic_kind_array`   | **New:** fetch actual element metadata, then recursively print `[...]`                                                               |
| `adamic_kind_object`  | **New:** fetch complete actual enumerable field/hook metadata, then recursively print `{...}` or apply a proven intrinsic descriptor |
| Any other tag         | Refuse unsupported representation                                                                                                    |

An object descriptor records actual enumerable own names, slot indexes and child
schemas in Node key order; a declared structural view cannot supply it
(`go/compiler/native/runtime/json_stringify.h:11`,
`go/compiler/native/runtime/json_stringify.c:184`). l2 added bounded literal-origin schemas
(`l2:go/compiler/lower/lowering_library_json_stringify.go:510`), Date/RegExp and private
parsed carriers; these do not describe arbitrary object unions
(`l2:go/compiler/native/runtime/json_stringify.c:194`, `:210`).

Missing array/object metadata refuses with `JSON union lacks proven container metadata`
(today `go/compiler/native/runtime/json_stringify.c:123`). Container unions and shared
generic union bodies stay refused until this new metadata handoff exists
(`go/compiler/lower/lowering_library_json_stringify.go:161`, `:199`). **New:** metadata follows
the actual method result across calls; it must never be cached from the first
return or reconstructed from an ownership bit.
