# Typed arrays runtime contract

October 7, 2026: Uint8Array, Uint16Array, Int32Array and Float64Array. The C contract is
`go/compiler/native_runtime/c/adamic.h`; reads return `adamic_maybe_number`, agreed
with the compiler so lowering can reuse plain-array read paths.

`adamic_typed_array` begins with `adamic_heap`, followed by element `kind`,
fixed element `length`, `data` and `owner`. Data is one flat buffer with 1, 2, 4 or
8 bytes per element, never boxed. An owning header has NULL owner; a subarray
has its own count, points into the original buffer, and retains its ultimate
owning header. Releasing the last header/view releases the buffer. Unlike
string sharing, even short or empty subarrays are views, never copies.

| Entry point                                                             | Contract                                                                                                                                             |
| ----------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `adamic_typed_array_new(kind, length)`                                  | Owned, zero-filled; JavaScript ToIndex of length, with RangeError panic for invalid length                                                           |
| `adamic_typed_array_from_numbers(kind, numbers)`                        | Owned; borrowed plain number[] copied with element conversion                                                                                        |
| `adamic_typed_array_get(array, index)`                                  | Present number at an existing integer index; absent (`present = false`, number initialized to 0) otherwise; numeric -0 addresses index 0             |
| `adamic_typed_array_check_write(array, index)`                          | Compiler write check; rejects absent indexes                                                                                                         |
| `adamic_typed_array_set(array, index, value)`                           | Checks index itself, then converts and writes                                                                                                        |
| `adamic_typed_array_length(array)`                                      | Element count as double                                                                                                                              |
| `adamic_typed_array_fill(array, value, start, end, has_start, has_end)` | Converts value, uses relative clamped indexes; returns borrowed self                                                                                 |
| `adamic_typed_array_set_from(array, source, offset, has_offset)`        | Same kind only; offset defaults to 0, ToIntegerOrInfinity, negative or insufficient room panics with RangeError; overlap behaves as a temporary copy |
| `adamic_typed_array_subarray(array, start, end, has_end)`               | Owned view; relative clamped indexes, omitted end is length; start defaults to 0 at call site                                                        |
| `adamic_typed_array_iterate(array)`                                     | Owned counted iterator retaining array                                                                                                               |
| `adamic_typed_array_iterator_next(iterator, value)`                     | Reads next current element; true with output value, false when exhausted                                                                             |

All arguments are borrowed. Constructors, subarray and iterate return one
reference that the compiler releases. Iterators must be released on normal,
early and exceptional exits. Fill returns no additional count. Optional numeric
arguments use explicit presence flags; an explicit undefined is lowered as absent.

Uint8 writes use ToUint8: truncate and wrap modulo 256, NaN and either infinity
become 0. Uint16 writes use ToUint16 with the same rules modulo 65536. Int32 writes truncate and wrap modulo 2^32 into signed range. Float64
stores the double unchanged, including negative zero and NaN. Out-of-range reads
are undefined. Out-of-range writes panic with the existing plain-array shape:
`adamic: panic: index <index> is outside an array of length <length>` and exit 70.
Node silently drops typed-array writes outside the buffer; the JavaScript backend
must insert this same Adamic check before its write.

ArrayBuffer, DataView, other element types, constructing views over another
view's buffer, and sharing across parallel tasks remain NotYet in the compiler.
This does not prohibit subarray on a subarray: it retains the ultimate owner
without growing an owner chain. No buffer property or buffer constructor is exposed.

## Original three-kind runtime validation

`TestTypedArrayRuntime` builds the C harness in release and ASan/UBSan modes,
with LeakSanitizer enabled on the finished sanitized run. Its stdout must
equal source Node's, including negative-zero spelling. The harness
also asserts one counted allocation per constructor and balanced heap values.
It covers all requested conversion edges through construction, writes, fill
and same-kind set; 121 relative start/end pairs per kind; overlapping copies
in both directions; nested, empty and surviving views; live iteration and
early iterator release. Invalid reads, write panic text and exit 70, constructor
ranges, set offsets, and same-kind rejection are checked separately. Node also
confirms that the numeric constructor and set failure probes are RangeErrors.

Run with the setup environment sourced:

```sh
go test ./go/compiler/native -run '^TestTypedArrayRuntime$' -count=1 -timeout 10m > /tmp/typed-arrays-focused-final.log 2>&1
python3 go/compiler/native/testdata/typed-arrays/run-mutants.py > /tmp/typed-arrays-mutants-final.log 2>&1
ADAMIC_GATE_UNCACHED=1 go test -count=1 -timeout 30m ./go/compiler/native ./go/tests/oracle > /tmp/typed-arrays-packages.log 2>&1
```

The runner restores every source mutation and writes individual logs under
`/tmp/adamic-typed-array-mutants`. All twelve independent mutants were caught,
with no build-warning failures:

| Mutant                           | Observed catcher                                           |
| -------------------------------- | ---------------------------------------------------------- |
| Missing conversion wrap          | Node output difference and UBSan float-to-integer overflow |
| Missing write bounds             | Exit-code assertion and ASan buffer overflow               |
| Subarray copies                  | Node output difference, parent element 2 instead of 44     |
| Missing view retain              | ASan use after free                                        |
| Missing iterator retain          | ASan use after free                                        |
| Missing buffer free              | LeakSanitizer                                              |
| Overlap uses memcpy              | ASan overlapping-copy diagnostic                           |
| Missing same-kind check          | Expected panic absent                                      |
| Missing set offset check         | UBSan float-to-integer overflow                            |
| Missing set capacity check       | ASan buffer overflow                                       |
| Missing constructor length check | UBSan float-to-integer overflow                            |
| Fractional index accepted        | Absent-read assertion                                      |

This runtime harness does not compile typed-array Adamic programs: lowering,
native emission, JavaScript write checks and their NotYet cases belong to the
compiler unit. Allocation exhaustion, platform allocation ceilings, and parallel
sharing are not exercised. The size multiplication guard is defensive; valid
ToIndex lengths on the tested 64-bit target cannot overflow at these widths.

Toolchain: Go 1.27.1, clang 20.1.8, Node 24.19.0, Linux, `nproc` 5,
CPU quota 4. The initial setup cache-warming run failed with
`vet: go/compiler/native/emit.go:86:30: emitter.requestABI undefined (type *emitter has no field or method requestABI)`.
Rerunning `bash go/setup/setup.sh` on the stable runtime checkout passed: Go,
clang, Node and submodules ready at 0s, build cache warm at 97s, done in 97s.
Every build/test shell sourced `/workspace/adamic-tools/env.sh`. Setup logs
are `/tmp/typed-arrays-setup.log` and `/tmp/typed-arrays-setup-final.log`.

Final observations, after restoring all mutants:

```text
focused runtime: ok github.com/system-inc/adamic/go/compiler/native 0.726s
mutant runner: all 12 caught; exit 0
complete native package, uncached: ok github.com/system-inc/adamic/go/compiler/native 315.219s
complete oracle package, uncached: ok github.com/system-inc/adamic/go/tests/oracle 145.456s
focused owner/array oracle, uncached: ok github.com/system-inc/adamic/go/tests/oracle 1.032s
go vet ./...: exit 0, no diagnostics
gofmt -l cmd internal: exit 0, no output
git diff --check: exit 0, no output
```

The complete package gate includes the existing recorded-counts check; no
existing counts rows changed. The whole repository gate was not run under the
worker-gate allowance. Its other packages were compiled by setup and vetted.
Complete logs are `/tmp/typed-arrays-packages.log`,
`/tmp/typed-arrays-oracle-focused.log`, `/tmp/typed-arrays-vet.log`,
`/tmp/typed-arrays-format.log`, and the focused/mutant logs in the commands above.

## Uint16Array runtime and compiler extension, original October 7 validation

Uint16Array uses the generic header unchanged apart from its new kind enum.
The runtime width is two bytes and every numeric store uses ToUint16. Lowering
and both emitters recognize the kind through the existing typed-array paths.
`byteLength` is the fixed Uint16 view length multiplied by two. Optional byteLength access remains NotYet.

The C harness and the two `typed_arrays_uint16*.a` fixtures hold construction,
stores, fill and set to Node at 0, 65535, 65536, -1, 1.5, NaN, -0, Infinity and
2^32 + 1. They also cover numeric reads, zero initialization, fixed length and
byteLength, bidirectional aliasing, relative fill, overlapping set in both
directions, live iteration, and a view surviving its owner's scope. The write
fixture pins the Adamic panic and independently verifies Node drops the write.

The Uint16-specific runner restores the runtime after each mutation:

```sh
python3 go/compiler/native/testdata/typed-arrays/run-uint16-mutants.py > /tmp/uint16-mutants.log 2>&1
```

All three mutants were caught independently by the C harness and backend
oracles. Saturating stores at 65536 instead of wrapping and copying subarrays
produce stdout differences from Node. Removing bounds checks fails the panic
exit assertion in release and triggers an ASan heap-buffer-overflow under the
sanitizers. Individual logs are in `/tmp/adamic-uint16-mutants`.

Linux counts regeneration adds only the two new fixture rows. The successful
fixture finishes with 173 allocations and 173 frees; the stopped write records
5 allocations and 4 frees at its panic. This extension adds no mutable static
runtime storage; see `runtime-statics.md`. Allocation exhaustion and parallel
sharing are not exercised; the previously unsupported facilities stay NotYet.

Setup passed with tools and submodules ready at 0s, cache warm at 120s and done
at 120s, using the same tool versions and CPU settings recorded above. Every
build shell sourced `/workspace/adamic-tools/env.sh`.

Final Uint16 validation, after restoring the mutants:

```sh
ADAMIC_GATE_UNCACHED=1 go test -count=1 -timeout 30m ./go/compiler/native ./go/compiler/lower ./go/tests/oracle > /tmp/uint16-packages.log 2>&1
go test ./go/tests/oracle -run TestCountsAreRecorded -count=1 -timeout 30m -args -update-counts > /tmp/uint16-counts.log 2>&1
go vet ./... > /tmp/uint16-vet.log 2>&1
gofmt -l cmd internal > /tmp/uint16-format.log 2>&1
git diff --check > /tmp/uint16-diffcheck.log 2>&1
```

Observed: native passed in 306.686s, lower in 25.986s and oracle in 136.195s.
The whole oracle package compares source Node, JavaScript emission, sanitized
native and release native, and checks Linux leaks on finished programs. The C
harness also runs release and ASan/UBSan with leak detection enabled. Counts
regeneration passed in 20.396s; vet, format and whitespace checks had no output.
The whole repository test suite was not run; the three requested packages were
run in full, uncached, and `go vet ./...` covered the repository.

## Uint16Array port onto main, October 13, 2026

Ported cb2773e7 onto cd7880cf as one commit on runtime/loom-uint16array.
Main had no Uint16 support to omit. The lowering conflict retains main's
optional-chain guard. The only production lowering changes add Uint16 to name,
type and constructor dispatch, remove it from unsupported lists, and lower
Uint16 byteLength as length times two. The other three kinds keep their current
member behavior. Optional Uint16 byteLength remains NotYet. IR Uint16Array is
18, appended after Float64Array 17 and main's reserved Record 14; runtime kind
is 4. No existing tags shift.

Setup passed: Go 0.070s, clang 0.452s, Node 0.060s, markdown dependencies
0.971s, submodules 268.455s, shared cache 274.111s, build 710.440s,
cache warm 710.538s, done 710.573s. nproc is 5, CPU quota 4.
Every gate shell sources /workspace/adamic-tools/env.sh. Tool versions are
Go 1.27.1, clang 20.1.8 and Node 24.19.0. No go.mod changes, cache deletion
or toolchain changes were made beyond the requested setup.

Build and vet pass with empty logs. Repository tracked Go files were formatted
with git ls-files '*.go' -z and xargs -0 gofmt -w, with no formatting diff.
The final commands, each test capped with timeout 59s, passed:

```sh
ADAMIC_GATE_UNCACHED=1 go test -count=1 -timeout 90s ./go/compiler/native -run TypedArray
ADAMIC_GATE_UNCACHED=1 go test -count=1 -timeout 90s ./go/compiler/lower -run TypedArray
ADAMIC_GATE_UNCACHED=1 go test -count=1 -timeout 90s ./go/tests/oracle -run TypedArray
ADAMIC_GATE_UNCACHED=1 go test -count=1 -timeout 90s ./go/tests/oracle -run 'TestNativeAgreesWithNode/internal/oracle/testdata/typed_arrays_uint16'
```

Observed durations: native 3.740s, lower 2.181s, oracle 3.303s,
explicit Node agreement 2.808s. Agreement covers source Node, JavaScript backend,
release native and sanitized native. The checked write fixture separately pins
Adamic's loud panic against Node's silent out-of-range write.

The Uint16 mutant runner caught all three in both C and backend harnesses:
wrap fails Node comparison (65535 instead of 0); missing bounds fails panic
exit assertions and ASan heap-buffer-overflow; copying subarray fails write-through
comparison (C reads 2 instead of Node's 300) and fixture stdout comparison.
All six test invocations completed below 60 seconds and failed on behavior,
not compiler warnings. Sources were restored before the final gate.

The full counts update reached the 59-second cap without completing. The supported
filtered writer regenerated all typed-array rows on Linux in 3.008s:

```sh
go test ./go/tests/oracle -run 'TestCountsAreRecorded/internal/oracle/testdata/typed_arrays_' -count=1 -timeout 90s -args -update-counts
```

Only two rows are added: typed_arrays_uint16array.a is
166/166/50/218/14/0 and typed_arrays_uint16_stop.a is 5/4/1/6/4/0,
in allocations/frees/retains/releases/peak/regions order. Existing rows are
unchanged. These are generated numbers, not hand edits; the successful fixture
omits the original port's unrelated three-kind byteLength probe.

Logs are /tmp/uint16-setup.log, /tmp/uint16-build.log, /tmp/uint16-vet.log,
/tmp/uint16-gofmt.log, /tmp/uint16-final-{native,lower,oracle,agreement}.log,
/tmp/uint16-mutants.log, /tmp/adamic-uint16-mutants/*.log,
/tmp/uint16-counts.log (capped), and /tmp/uint16-counts-focused.log.
The full repository test suite, complete package suites, complete counts
regeneration, allocation exhaustion, parallel sharing and optional byteLength
support were not covered by this port's focused gate.

## Wave B tag contract

On the batch 3 base, Promise already occupies representation 18. Uint16Array
uses the next free representation, 19, preserving every existing number. The
typed-array storage kind is independently numbered 4.

## Runtime invariants and GCC

The runtime remains C11. The checks below expose existing preconditions to
GCC without assuming undefined behavior or changing JavaScript arithmetic.
`adamic_invariant(what)` is a real panic with exit status 70, not a compiler
intrinsic promising that invalid state cannot happen. It uses the ordinary panic
path to flush pending output and prints exactly `adamic: panic: runtime invariant
broken: <what>` followed by a newline. The guards name `bignum digit count below
zero`, `argument reduction left no terms`, and `map iteration of a missing map`.
`adamic_unreachable` retains its existing function-return diagnostic.

### Decimal digit counts

`bignum_assign_bignum` follows V8 13.6.233.17's
[`AssignBignum`, `Zero`, and `Clamp`](https://github.com/v8/v8/blob/13.6.233.17/src/base/numbers/bignum.cc).
Counts start at zero. Assignment and growth preserve nonnegative counts, and
Clamp decrements only while the count is positive. Its clearing loop therefore
starts at a nonnegative index. An explicit negative-count stop makes that
precondition visible locally, including after inlining.

`TestGccInvariantDtoa` exercises a valid copy before injecting a negative count.
Its guard-removal mutant reaches the negative array index under UBSan.
The four `TestToExponentialAndToPrecisionMatchNodeValues*` ranges check valid
conversions against Node; `TestToExponentialAndToPrecisionValueRangesTile` holds
their complete partition.
The independent GCC dtoa audit rejects the removed guard as an array-bounds
error.

### Trigonometric argument reduction

The reduction follows fdlibm's
[`__kernel_rem_pio2`](https://netlib.org/fdlibm/k_rem_pio2.c), via V8's port.
Initially `jz = jk`, with `jk` positive. If the distilled remainder is zero,
recomputation continues until some `iq` term at or above `jk` is nonzero.
Chopping zero terms consequently cannot remove every term. Otherwise `jz`
stays positive or grows. The conversion and product loops therefore initialize
`fq[0]`; testing `jz < 0` before them makes the implication explicit to GCC.

`TestGccInvariantReduction` injects negative `jz` immediately before that stop
in a private copy. Removing the guard makes this copy return a result instead
of stopping. Only that fault-injection copy initializes `fq[0]` to a sentinel,
so the mutant's behavior is deterministic. Production still computes every
term. `TestIeee754MatchesNodeBitForBit` checks valid inputs, including huge
arguments and hard reduction cases, against Node. A separate GCC audit rejects
the guard's removal as a maybe-uninitialized error.

### Map iteration

Retaining NULL is defined for undefined values; iterating a NULL Map is not.
The null guard precedes allocation and the atomic iterator tally update.
`iterating` remains atomic and its ordering is unchanged. The GCC Map audit
rejects the removed guard's null-destination write. `TestGccInvariantMap` first
creates, exhausts, and releases a real iterator, then exercises the stop; its
mutant reaches a UBSan null access.

### Recursion and compiler coverage

Each runtime C file, including optional-feature files, has its own
`TestProduct_GCCRuntime*` and `TestGCCRuntime*` owner. The inventory test rejects
an unowned addition. The audit enables all runtime features, preserves the
production optimization and stack-call flags. It removes blanket `-Werror` and
all inherited `-Werror=...` options, then promotes only array bounds,
maybe-uninitialized reads, destination overflow, and infinite recursion to errors.
Every other warning is retained verbatim in each unit's `diagnostics` product and
logged by its reader without failing the audit. Compiler-only regex bodies, the
checker bridge and its keyed ABI header, all emitter features, counted paths and
Program regions are enabled. There are 76 explicitly owned C files.
GCC's lack of a warning is compiler-version dependent; it is not proof that
all recursion terminates. No recursion change is justified without a
reproducing site. `TestGccDiagnosticRecursionMutant` injects unconditional
self-recursion into the real sine implementation and requires GCC to reject
it with `-Winfinite-recursion`.

### Floating-point contraction

GCC ignores `#pragma STDC FP_CONTRACT OFF` in hypot.c, ieee754.c, and radix.c.
The audit records those ignored-pragma warnings without promoting them to
errors; it retains the pragmas for compilers that support them. Production `Flags` already supplies
`-ffp-contract=off`. `TestRuntimeCompilesEveryUnitUnfusedRelease`,
`TestRuntimeCompilesEveryUnitUnfusedSanitized`, and
`TestRuntimeCompilesEveryUnitUnfusedCounted` inspect the actual compiler
invocation for every runtime C file, including optional features. They require
the effective contraction option to be `off`, with no missing or duplicate
units. Each profile's archive is built once as a source-aware product.
`TestRuntimeUnfusedOmissionMutant` checks an actual dtoa compilation with that
option removed, reusing all other objects, and requires the same audit to
reject it. `TestArithmeticIsNeverFused` additionally checks observable arithmetic
on a processor supporting FMA. `TestGccArithmeticUnfused` holds the same
arithmetic to Node using GCC itself; `TestGccArithmeticContractionMutant`
requires allowing contraction to change the answer. Both use their own small
ahead-built product, independent of runtime archive construction.

### Platform and door policy

The shared GNU compiler helper skips only off Linux, with the fixed reason
`GNU gcc audits run on Linux; macOS gcc is clang`. On Linux it follows the
existing portability tests' executable lookup and version query, and fails hard
if gcc is absent or its version does not name the Free Software Foundation.
The GCC arithmetic witness reuses `fusingProcessor()` and `t.Skip(why)` exactly
as `TestArithmeticIsNeverFused`, including its existing capability reasons.
The exact new skip-census rows, generated by devtools/fast-gate's scanner,
are a classification hand-off on `evidence/runtime/gcc-skips`, at
`docs/runtime-gcc-skips.json`. They are not a durable source inventory or part of
this code change; Runtime routes them to the census owners.

`fusion_test.go` holds operation-specific fusion lists and oracle policy;
`TestArithmeticIsNeverFused` holds observable arithmetic, and
`TestReleaseFixtureKeepsArithmeticUnfused` holds ThinLTO link flags. None of them
inspects the effective contraction option for every runtime compilation, so the
three source-aware archive audits remain. The release profile uses main's
`Release: true` ThinLTO flags; the other profiles use ASan/UBSan and counting.
All optional runtime C files and the checker ABI header are included in each.
Archive compilation takes main's explicit jobserver and keeps its existing keys.

### Advisory warnings on GNU GCC 13.3

With Ubuntu GCC `13.3.0-6ubuntu2~24.04.1` and all native feature bodies
enabled, all 76 units pass and the full audit retains these six warnings.
The file, line and warning-class list is identical to GCC 14.2:

| File and line                   | GCC warning                                     |
| ------------------------------- | ----------------------------------------------- |
| `hypot.c:19`                    | `-Wunknown-pragmas`: ignored `STDC FP_CONTRACT` |
| `ieee754.c:40`                  | `-Wunknown-pragmas`: ignored `STDC FP_CONTRACT` |
| `radix.c:27`                    | `-Wunknown-pragmas`: ignored `STDC FP_CONTRACT` |
| `regexp_compile_bytecode.c:155` | `-Wmisleading-indentation`                      |
| `regexp_compile_runtime.c:21`   | `-Wmisleading-indentation`                      |
| `regexp_compile_runtime.c:26`   | `-Wmisleading-indentation`                      |

The compact regex statements retain their original meaning and layout. These
advisories are retained for their owners; no production warning policy or runtime
code outside the three guards and the invariant stop is changed.
