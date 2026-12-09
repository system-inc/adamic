# MultiMap composition

Rule class: JavaScript-changing established-shape composition, Adamic task b5w3ycg, wave row 7. The original cast in createMultiMap cannot be checked at runtime; installing methods on Map adds own enumerable properties and reads functions as values. The final representation is a native Map<K, V[]> plus exported internal free helpers.

The approved split is additive first. 94-correctness-multimap adds multiMapAddValue and multiMapRemoveValue before 95; 95h rewrites the two calls within its pinned createProgram owner; this directory rewrites every other checker-resolved call, changes the MultiMap interface into a type alias, simplifies createMultiMap and removes the legacy this-based helpers. The helper bodies preserve the original logic. The interim names remain because a later rename would edit 95h's whole-owner pin.

The completed checker census is in CENSUS.md and census.json: 27 add calls, 5 remove calls, 24 factory calls, 70 flow observations, zero value reads and zero typed own-key enumerations. It covers all src files, including the harness and test runner callers needed to build the lane. The prior owner-pin and pipeline-order stop reports are historical; the user's subsequent split design resolves both.

Records this page linked were removed from the tree on Dec 7 and Dec 9 and are kept in git history before those dates.

owners.json pins every complete edited function, the interface/type alias, removed functions and changed import declarations, before and after. Planning and validation finish before writes. Drift, missing or duplicate owners and partial adaptation refuse. LF/CRLF survive and replay preserves bytes and mtime. The new contracts pass 44 checks. 95h's two calls and import gap have their own symbol checks, while its original createProgram before-pin remains and its after-pin includes both calls.

COUNT.json is the completed 398-unit lane union: 4,355,837 calls, zero counterexamples and zero own-key enumerations. Every accepted unit passes its ordinary identity, baseline and API guards. Failed preparation attempts are excluded. The final accepted recorder-3 audit also excludes one concurrent timeout and 26 disk-exhaustion failures; every affected unit passed its unchanged guards on retry. The recorder compares original and free-helper bodies on cloned inputs for every call, including returned array contents and all Map entries. Array aliasing is preserved. Registered factory Maps are watched at emitted for-in/spread operations and Object/Reflect own-key APIs; Object.assign watches sources and preserves spread arguments. Probes are measurement-only and never part of an adapter. The intended observable representation difference is Object.keys returning [] instead of ["add", "remove"]. Any real enumeration is a stop.

Node witnesses cover missing, empty, singleton and multiple buckets, present/absent and duplicate values, undefined, NaN and sparse arrays. Each add returns the stored bucket in both implementations; all witnesses have equal return and Map contents. Own-key differences are shown explicitly. Witness and preparation calls do not enter the lane count.

PROOF.md and the compressed evidence archives record the proof results. The required checks are both full applies, every semantic adapter at its own step, paired replay, all 79 roots at zero diagnostics, complete emitted JavaScript scope, identical declarations, full core site census and the original-factory mutant. Evidence packs have SHA-256 manifests; no compiler, lane runner or oracle guard is modified.

or predicate import amendment (task 1w5bve2, Adamic and Compiler, Nov 7
19:51Z): the whole checker import after-pin also introduces orPredicate2 and
orPredicate3, retaining or for its six-predicate rest call. The import's before
pin and all MultiMap owner pins are unchanged. The helpers, overload deletion
and nineteen caller rewrites belong to 99-correctness-core-or-predicate.

Diagnostic read-view import amendment (base 8e3a784aa): the whole utilities.ts
namespace import before/after pins now retain type DiagnosticReadView.
diagnostic-owners.json pins the complete old/new import at both this adaptation
input and output. Binding-views invokes these owner pins atomically with the
other diagnostic edits; no import pin is bypassed. The paired variants preserve
the correct MultiMap runtime imports on replay and restoration. No MultiMap
runtime owner, body or call changes. Proofs: typescript/diag-read-view-evidence.

## Dynamic watch interval amendment (#cyjqp5f)

On ceadba1d (#8581h73), the internal watch-file path admits number | undefined. The public factory result takes pollingInterval?: number; only the dynamic priority poller validates membership in PollingInterval and otherwise calls Debug.fail naming the interval. Other modes retain arbitrary numeric intervals such as symlinkWatching's 10. System and watchDirectory are unchanged. This directory's owned portion is amended in its exact after pin and digest; downstream getNodeSystem pins carry the widened Node worker. The guard is JavaScript-changing; the remaining interval edits erase. Full census, count, fixture/mutant, contracts, stock/Adamic checks, per-file JavaScript, declarations and unfiltered lane receipts are on typescript/watch-functions-1532-evidence under watch-functions-1532-evidence/cead-check-1532/.
