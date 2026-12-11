# Family 19 resolution entries

The nine casts counted on #ea28rtc in checker.ts:11528:41 through
11544:37 reach castUnionWrites in go/compiler/lower/cast_proof.go:765.
The refusal at go/compiler/lower/cast_stop.go:97-98 names the writable
flags field: "a cast the runtime can't check: a cast over
TypeSystemEntity, whose writable field flags some member can't hold
every value of, so a write through the cast could break that member".
The second fix in that diagnostic is to cast from one member at a
time. Restoring readonly flags would undo family 12 A (#vff7sjk).

Each of thirteen producers already holds the type it needs. It builds
an entry with readonly target and propertyName fields. Switching over
the entry's own name narrows its target, removing all nine casts.
The walk binds one asserted indexed read per iteration, down from two
assertions on the edited lines. Probe order, original target identity,
the result stack, and the cached boolean's !== undefined test stay as
upstream. findResolutionCycleStartIndex keeps its signature and its
three direct queries (F1 through F3).

This changes JavaScript. Each push allocates one entry object, and the
stack holds entries in place of the separate target and name arrays.
Form A and form B both agreed with Node on the plain JavaScript and
native probes. Form B keeps the property name passed to
Debug.assertNever, preserving the tenth-name failure. The declarations
and all edits stay local to checker.ts.

The adapter follows 99-cli-resolution-cycle-length and
99-correctness-axolotl-r. The first adapter's length read stays the
same. The second adapter's pinned P12 owner is read before this
adapter edits its call. The adapter pins the alias, enum, stack,
local function statements, producer calls, query calls, P12 parameter
and stack readers. Drift and mixed adaptation refuse before writing.
A complete replay writes nothing. No declared table contributes
values, so adapter-table-mentions does not apply.

The nine sites share createTypeChecker, which first-stops earlier at
checker.ts:1996:17, NotYet "an array of any". The expected first-stop
count is zero units cleared. The site-level census can see the nine
sites go. These are counts from the brief, pending Loom's measurement.

The wrong versions target the name comparison, probe order, boolean
presence, P3 name, and first marked result. The snapshot statement
rows catch the name comparison, presence and P3 changes. The
filled-entry repeat catches probe order. The independent byte
comparison catches the out-of-scope cycle loop edit. Behavioral rows
also cover same target under two names, cached false, P3 and a cycle.

Loom owes the two unit passes, the site-level census including column
moves, the full lane, stock-js-identical (expected false),
declarations-identical, the value count, every-head gates and the
five wrong versions with a control. The audit holds the measurements,
the stock JavaScript comparison, and the unapplied patches.
