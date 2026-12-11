# Mutants for the host-binding table (#00qn5az head 2)

Each mutant is one exact edit, run on Golem against the tests it names, then put back from a saved copy. The oracle rows run with `ADAMIC_GATE_UNCACHED=1`. The lower tests are in go/compiler/lower/host_bindings_test.go, the audit in go/compiler/load/host_bindings_test.go, and the oracle's in go/tests/oracle/host_bindings_test.go.

Adamic's isNodeLikeSystem mutant, `process` folded Absent turning isNodeLikeSystem's pin red, waits on Correctness's 99q amendment, which drops `typeof require` from it. While that test holds, isNodeLikeSystem is false on the oracle whatever `process` says, so the pin would be vacuous. Mutant (d) is its replacement on each row's own held-to-Node program, as Adamic moved it (Nov 6 00:27Z).

| Mutant | Edit | Red |
|---|---|---|
| (a) A read admitted with its guard removed | lower/host_bindings.go, `hostBindingDominated`: the final `return false` made `return true` | TestHostBindingReadsOutsideTheirGuardAreNotYet, all six rows: a guard bound to a local, a negated guard, an early return and the else branch of a test for "undefined" reach lowering and stop as the identifier's compiler-bug backstop ("a read of the host binding onProfilerEvent reached lowering"), `\|\|` stops as a BinaryExpression as a statement, and the guard in a called function as an optional call. None stops as the read it is. The oracle's TestHostBindingsAgreeWithNode stays green: its four programs read only under a guard |
| (b) A row's ruling dropped | go/compiler/load/host_bindings.json, onProfilerEvent's `"ruling"` made `""` | TestHostBindingsAudit, at its first line: the table doesn't parse ("load: host binding row 1 (onProfilerEvent): no ruling or task names what made the row"). Every reader of the table fails closed with it, so ambientRefusal reports that error at the first ambient value declaration of any program |
| (c) The guard matched by name, not by symbol | lower/host_bindings.go, `hostBindingOf`: `row := lowering.hostBindingRow(symbol.Declarations()[0])` made `var row *load.HostBinding; if rows, err := hostBindingRows(); err == nil { for index := range rows { if row == nil && rows[index].Name == node.Text() { row = &rows[index] } } }`, the first row of the read's name, the one hostBindingNameKnown vouched for above it, in place of the row of the declaration the symbol is | Restated on cli/tracing-process-row-1, to be measured. The old edit's `named` is gone: that branch keys a row by its name and its file, and hostBindingOf's name gate became hostBindingNameKnown, which names no row. Expected red: TestHostBindingShadowingLocalIsTheLocal's parameter row, the parameter onProfilerEvent's guarded call lowering as the host binding's placeholder, and TestHostBindingsAgreeWithNode's shadow/main.ts, native, sanitized and javascript printing "undefined" where Node prints "fired one" and "function". The local performance row and TestHostBindingWritesAreRefused's `globalThis['performance']` are to be seen: performance's row is Provided now, not pending as it was when (c) was measured, so a read taken as the row is admitted and routed rather than stopped. History, measured against the old edit, `row := named`, before cli/tracing-process-row-1 removed it: TestHostBindingShadowingLocalIsTheLocal, both rows: the parameter onProfilerEvent's guarded call lowers as the host binding's placeholder, and the local performance stops as the pending row. TestHostBindingsAgreeWithNode, shadow/main.ts, native, sanitized and javascript: they print "undefined" twice where Node prints "fired one", "function" and "undefined", the silent miscompile the symbol match stops. TestHostBindingWritesAreRefused's `globalThis['performance']` row goes red with them: its import of perf_hooks' performance now reads as the row |
| (d) `process` folded Absent | go/compiler/load/host_bindings.json, process's native, javascript and wasm32 columns each made `{"answer": "Absent"}`, and its model's path `""` (a row with no Provided column names no model) | TestHostBindingsHeldToNode/process: each column says Absent where Node's typeof is "object", and the row, Absent on every target, now lowers, so native, sanitized and javascript print "undefined" where Node prints "object". TestHostBindingPendingRowsAreNotYet/process goes red with it: isNodeLikeSystem's `!process.browser` stops as an unguarded read of an Absent name instead of as the pending row, since the left of its `&&` is `typeof process !== "undefined" && !!process.nextTick`, not a guard alone |
| (e) Rule 50's receiver judged by its spelling | lower/host_bindings.go, `hostBindingGlobalThisRefusal`: `if !lowering.globalObject(receiver) && !lowering.globalObjectOperand(receiver) {` made `if !ast.IsIdentifier(receiver) \|\| receiver.Text() != "globalThis" {` | TestHostBindingWritesAreRefused, nine rows: a parameter of the global object's type, globalThis.globalThis, Node's global, the two unions and the intersection, the union and intersection parameters and the constrained type parameter, and TestGlobalObjectAsAReceiverIsAdmitted's write through global with them. Each stops elsewhere than rule 50's refusal: namespaceRefusal's not yet ("a namespace object used as a value"), or the global object as a value at a later node (the globalThis arm of the union, the cast's operand, the call that passes globalThis). The globalThis spelling's rows stay green. (Head 2 pinned an alias here; since head 3 an alias stops before, as the global object as a value, so a parameter typed typeof globalThis is the row that reaches rule 50 under another name) |
| (f) The receiver's type judged by its own symbol alone | lower/global_object.go, `globalObject`: `lowering.globalObjectType(lowering.checker.GetTypeAtLocation(node), global, map[*checker.Type]bool{})`, the second operand of its `return global != nil &&`, made `lowering.checker.GetTypeAtLocation(node).Symbol() == global` | TestHostBindingWritesAreRefused, three rows: a parameter of a union with the global object and the type parameter constrained to it stop as namespaceRefusal's not yet, and a parameter of an intersection with it reaches the call that passes globalThis, two lines later. A union's and an intersection's symbol is nil and a type parameter's is its own, so none is the global object to that comparison. TestGlobalObjectAsAValueIsNotYet's Object.assign on globalThis goes red with them: its call's value, an intersection holding the global object, is no longer seen, so it stops at the argument instead. The expression forms, `(flag ? globalThis : other)` and `(globalThis as typeof globalThis & ...)`, stay green: globalObjectOperand finds the globalThis inside them |
| (g) The operands of the receiver not judged | lower/host_bindings.go, `hostBindingGlobalThisRefusal`: `if !lowering.globalObject(receiver) && !lowering.globalObjectOperand(receiver) {` made `if !lowering.globalObject(receiver) {` | TestHostBindingWritesAreRefused, the union the checker reduces to its other member: `(flag ? globalThis : other).process = other.process`, where other's type is a supertype of typeof globalThis, so the conditional's type is other's alone. Rule 50 lets it by, and it stops only as the global object as a value at its globalThis arm (head 2 alone: lowering's "reading process" at other's initializer, a line before) |
| (h) A widening to object admitted | lower/global_object.go, `globalObjectAdmitted`: `case ast.KindParenthesizedExpression:` made `case ast.KindParenthesizedExpression, ast.KindVariableDeclaration:`, so an initializer may take the global object | TestGlobalObjectAsAValueIsNotYet, nine rows. The object and empty-object views with Reflect.set, Object.assign and defineProperty carry the global object past the stop as an `object` and stop only on lowering's "reading globalThis", the Reflect.set road through. The Record and index-signature views fall back to the record view's not yet, and the alias's three rows stop a line later, at the call that takes the alias, no longer where the global object became a value |
| (i) No result of the global object judged | lower/global_object.go, `globalObjectResult`: `return global != nil && lowering.checker.IsTypeAssignableTo(`, with the two arguments and the closing parenthesis on the lines after it, made `return global != nil && false` | TestGlobalObjectAsAValueIsNotYet, the nine valueOf rows: Reflect.set on globalThis.valueOf() (Language's p01), and through globalThis.globalThis, an element-access callee, an optional call and valueOf of valueOf, stop as "a namespace member without a lowered binding"; Object.assign on it (p02) as Object.assign's shape stop; Object.defineProperty on it (p03) as defineProperty's refusal; the widening to object (p08) as lowering's "reading globalThis"; and global.valueOf() (p04) as node:globals.global. None stops as the global object as a value, so lifting any of those would reopen Reflect.set's road |

| (j) `performance` folded Absent | go/compiler/load/host_bindings.json, performance's native, javascript and wasm32 columns each made `{"answer": "Absent"}`, and its model's path `""` (a row with no Provided column names no model) | TestHostBindingsHeldToNode/performance: all three columns disagree with Node's `object`; native, sanitized and javascript print `undefined` where Node prints `object` |

Measured for (j) on Nov 8, 2026, against the performance Provided change on cd42fd2126b63e1647f6ee2e6c3dd2c87bdda2fe:

```sh
ADAMIC_GATE_UNCACHED=1 go test ./go/tests/oracle -count=1 -run '^TestHostBindingsHeldToNode$/^performance$'
```

Exit 1. The failing assertion lines, verbatim:

```text
        host_bindings_test.go:74: the native column says Absent where Node's typeof is "object"
        host_bindings_test.go:74: the javascript column says Absent where Node's typeof is "object"
        host_bindings_test.go:74: the wasm32 column says Absent where Node's typeof is "object"
        host_bindings_test.go:91: native: stdout differs, stdout "undefined\n", stderr ""
        host_bindings_test.go:91: sanitized: stdout differs, stdout "undefined\n", stderr ""
        host_bindings_test.go:91: javascript: stdout differs, stdout "undefined\n", stderr ""
```

The mutant was undone immediately after the run; performance's Provided row and node:perf_hooks model were restored byte for byte.

## Process Provided row (#zqz01vh, Nov 8 2026)

Measured on managed Cloud from 3d30fc641ca71e2025c72bfbcdfa5a6c3578fa69, with Node v24.19.0,
Go 1.27.1, `GOFLAGS=-buildvcs=false`, `ADAMIC_GATE_UNCACHED=1`, and
`ADAMIC_TYPESCRIPT_SOURCE` at adamic/language/source.json's 050880ce59e30b356b686bd3144efe24f875ebc8.
These (a) through (e) belong to #zqz01vh, independently of the older letters above.
Each edit was applied alone, its command below exited 1, and its file was restored byte for byte
in a finally block before the next edit. The restored tree then ran the whole lower package.

| Mutant | Exact edit | Red test |
| --- | --- | --- |
| (a) Drop export= lookup | host_bindings.go: `return lowering.hostBindingExportEqualsModel(module, row.Name)` becomes `return nil` | TestHostBindingProcessReads: the model export cannot be found, stop 1 |
| (b) Empty the absent table | host_bindings.go: remove the `"node:process.process": {"browser": true},` entry | TestHostBindingProcessReads: the model doesn't have browser, stop 2 |
| (c) Claim a present member absent | host_bindings.go: the entry becomes `"node:process.process": {"browser": true, "version": true},` | TestHostBindingAbsentMembersHeldToNode: version is own and in the object in both module modes |
| (d) Read browser as true | library_node_process.go: `return ir.Undefined{Of: ir.Object}, true, nil` becomes `return fit(ir.BooleanConstant{Value: true}, ir.Object), true, nil` | TestHostBindingsAgreeWithNode/process_provided: native, sanitized and javascript disagree with Node; TestWasmtimeHostBindingProcessAgreesWithNode: wasmtime disagrees with Node |
| (e) Admit every optional member | hostBindingModelRefusal: immediately before `absent := map[string]bool{}`, insert the all-optional admission below | TestHostBindingProcessModel/unlisted_release: admission returns nil, losing the named release stop |

Mutant (e)'s inserted code, exactly:

```go
optional := true
for _, property := range lowering.checker.GetPropertiesOfType(view) { optional = optional && property.Flags()&ast.SymbolFlagsOptional != 0 }
if optional { return nil }
```

The altered-type pins call hostBindingModelRefusal directly: otherwise the real table's exact
inline declaration text would reject bogus, required browser and release before model admission.
Mutant (e) therefore measures that judgment admitting release, rather than an unrelated row-text stop.
The negative pins inspect NotYet.What, not the temporary path; release must be the member reached,
not merely a name in the declared type. The mutation and view pins likewise inspect the diagnostic
payload, so a subtest directory containing browser cannot make a pin pass.

### (a)

```sh
timeout 900 go test ./go/compiler/lower -count=1 -run '^TestHostBindingProcessReads$'
```

Exit 1. Failing assertion excerpt:

```text
        host_binding_process_test.go:39: want it to lower, got /tmp/adamic-gate/TestHostBindingProcessReadsconst_browser_=_process.browser_con1075817021/001/core.ts:1:15: stage 0 can't lower the host binding process's model export node:process.process, which lowering can't find, yet
```

### (b)

```sh
timeout 900 go test ./go/compiler/lower -count=1 -run '^TestHostBindingProcessReads$'
```

Exit 1. Failing assertion excerpt:

```text
        host_binding_process_test.go:39: want it to lower, got /tmp/adamic-gate/TestHostBindingProcessReadsconsole.log(typeof_process.browser)497628677/001/core.ts:1:15: stage 0 can't lower the host binding process, declared as { nextTick?: unknown; browser?: unknown; }, whose browser its model export node:process.process doesn't have, yet
```

### (c)

```sh
timeout 900 go test ./go/compiler/lower -count=1 -run '^TestHostBindingAbsentMembersHeldToNode$'
```

Exit 1. Failing assertion excerpt:

```text
        host_binding_process_test.go:191: Node: exit status 1, output {
              value: 'v24.19.0',
              writable: false,
              enumerable: true,
              configurable: true
            }
            true
            true
```

### (d)

```sh
timeout 900 go test ./go/tests/oracle -count=1 -run '^TestHostBindingsAgreeWithNode$/^process_provided$'
```

Exit 1. Failing assertion excerpt:

```text
        host_bindings_test.go:110: native: stdout differs, stdout "false\nobject\ntrue\nfalse\n", stderr ""
        host_bindings_test.go:110: sanitized: stdout differs, stdout "false\nobject\ntrue\nfalse\n", stderr ""
        host_bindings_test.go:110: javascript: stdout differs, stdout "false\nobject\ntrue\nfalse\n", stderr ""
```

### (e)

```sh
timeout 900 go test ./go/compiler/lower -count=1 -run '^TestHostBindingProcessModel$/^unlisted_release$'
```

Exit 1. Failing assertion excerpt:

```text
        host_binding_process_test.go:161: want stop containing "which reaches node:process.Process.release", got <nil>
```

### (f) Fit the absent read to its representation

The read now uses `of, known := lowering.representation(lowering.checker.GetTypeAtLocation(node))`,
a member-named NotYet when unknown, then `fit(ir.Undefined{Of: ir.Object}, of)`.
This uses the canonical absent `ir.MaybeOf` for a maybe-scalar and fit's own reference/union arms.
No backend or runtime C change is needed.

The typed fixtures use isolated lower-test subprocesses with synthetic host rows; the real table's
exact declaration-text rule is unchanged. Boolean and string reads into typed constants agree
with Node natively, sanitized and on JavaScript (and WASI). Their assignment consumers already
fit the value, so they are agreement pins only: they do not kill (f). An initial mutant that left
`of` unused was invalid Go and is not counted as a kill.

Mutant (f) replaces only the fitted return with the original Object result, discarding `of` so
the mutant remains valid Go:

```go
_ = of // mutant: ignore the consumer representation
return ir.Undefined{Of: ir.Object}, true, nil
```

The number fixture reads `process.browser` directly in `?? 0`, without an intervening assignment
that could fit the absent read. Node prints `0`; the fixed head agrees on native, sanitized,
JavaScript and WASI.

```sh
ADAMIC_GATE_UNCACHED=1 timeout 900 go test ./go/tests/oracle -count=1 -run '^TestHostBindingsAgreeWithNode$/^process_browser_number$'
```

Exit 1. Native C generation fails before emission (not an unused-variable Go build failure):

```text
--- FAIL: TestHostBindingsAgreeWithNode (16.42s)
    --- FAIL: TestHostBindingsAgreeWithNode/process_browser_number (16.42s)
panic: native: no conversion from 4 to 1 [recovered, repanicked]
```

The bare Object value reaches native's union conversion instead of a correctly held absent
maybe-number. The mutant was restored byte for byte after this run.

### Second-head remeasurement

All six mutants were applied alone and restored byte for byte on the second head, Nov 8, 2026,
with the same Node, Go, TypeScript source and uncached setting above. Every named command exited 1;
the runner exited 0 only after verifying all six red results and restorations. (a), (b), (c) and
(e) use exactly the edits and commands above. (d) now changes
`return fit(ir.Undefined{Of: ir.Object}, of), true, nil` to
`return fit(ir.BooleanConstant{Value: true}, of), true, nil`;
its same process_provided oracle command still reports the same native, sanitized and JavaScript
stdout disagreement. (f) uses the direct numeric command above. The whole lower package and
HostBinding oracle suites with and without WASI run on the restored tree.

### (g) Preserve assertion and alias coverage in the gate

The third head uses `ast.SkipOuterExpressions(node, ast.OEKAll)` and passes every
identifier spelling to processPath's symbol lookup. Property and element arms are unchanged.
The q4 import-alias pin and all assertion pins require rule 70's exact diagnostic payload,
`process.browser outside a plain property read`, rather than accepting a later unrelated stop.

Mutant (g) replaces only the SkipOuterExpressions line with the old loop:

```go
for {
    node = ast.SkipParentheses(node)
    if node.Kind != ast.KindAsExpression { break }
    node = node.AsAsExpression().Expression
}
```

```sh
ADAMIC_GATE_UNCACHED=1 timeout 900 go test ./go/compiler/lower -count=1 -run '^TestHostBindingProcessBrowserRoadsStop$/^assert_(non-null|satisfies)'
```

Exit 1. The non-null and satisfies pins stop on the wrong rules:

```text
--- FAIL: TestHostBindingProcessBrowserRoadsStop (0.00s)
    --- FAIL: TestHostBindingProcessBrowserRoadsStop/assert_satisfies_assign (0.43s)
        host_binding_process_test.go:140: want rule 70's browser stop, got /tmp/adamic-gate/TestHostBindingProcessBrowserRoadsStopassert_satisfies_assign2154581929/001/core.ts:4:15: stage 0 can't lower Object.assign on a shape not proven by a plain literal or its const binding yet
    --- FAIL: TestHostBindingProcessBrowserRoadsStop/assert_non-null_write (0.44s)
        host_binding_process_test.go:140: want rule 70's browser stop, got /tmp/adamic-gate/TestHostBindingProcessBrowserRoadsStopassert_non-null_write2775091635/001/core.ts:4:1: stage 0 can't lower writing a possibly absent optional own field yet
    --- FAIL: TestHostBindingProcessBrowserRoadsStop/assert_non-null_assign (0.47s)
        host_binding_process_test.go:140: want rule 70's browser stop, got /tmp/adamic-gate/TestHostBindingProcessBrowserRoadsStopassert_non-null_assign205515346/001/core.ts:4:15: stage 0 can't lower Object.assign on a shape not proven by a plain literal or its const binding yet
FAIL
FAIL	github.com/system-inc/adamic/go/compiler/lower	0.488s
FAIL
```

All seven process mutants (a) through (g) were reapplied separately on the third head,
each named test exited 1, and every mutated file was restored byte for byte in a finally block.
The restored tree then ran formatting, vet, load, whole lower, both HostBinding oracle modes
and the parallel/census guards. Boolean/string remain agreement pins only for (f).

## The require row (#00qn5az, Nov 8 2026)

These belong to #00qn5az's require row, after the letters above.

| Mutant | Edit | Red |
|---|---|---|
| (k) The require row removed | go/compiler/load/host_bindings.json, the require row deleted, and its row in documentation/axioms/host-bindings.md with it | Codex task_e_6af0dc38807483218f6a101feb682943 (Linux x86_64, at b78087a1, Nov 8 2026): core.ts's declaration is refused again as an ambient value declaration. TestHostBindingRequireIsAbsent ("want core.ts's require to lower by its row, got .../core.ts:1:1: Adamic 0.1 refuses an ambient value declaration") and TestHostBindingRowsStopInACommonJsBundle/core.ts's_require (its ES build), in lower; TestHostBindingsAgreeWithNode/node_like (node_like/core.ts:5:1, the same refusal) and TestHostBindingsHeldToNode (typeof holds a program for require, which no row names), in the oracle. TestHostBindingsAudit stays green, since the audit's row went with the JSON's |
| (l) A bundle build folding a row measured in ES module mode | lower/host_bindings.go, `hostBindingStopIn`: `if l.moduleFormat == ModuleFormatCommonJSBundle && row.Node.Module == "ES" {` made `if false {` | Codex task_e_6af0dc38807483218f6a101feb682943 (at b78087a1): TestHostBindingRowsStopInACommonJsBundle, both rows: the bundle build lowers core.ts's require and performance.ts's onProfilerEvent as Absent ("the bundle build: got <nil>") where each should stop by name, the fold Node's CommonJS answer for require ("function") would contradict |

## The tracing.ts process row (#00qn5az, Nov 11 2026)

These belong to the second process row, tracing.ts's, after the letters above. A row is its name and its declaration's file together, and these two mutants each put the name back alone. (m) was measured on Nov 11, 2026, on a copy of go/compiler/load's host_bindings.go, host_bindings.json and host_bindings_test.go with documentation/axioms/host-bindings.md, run alone with Go 1.27.1, since that package's other files need the TypeScript shim; its output is below. (n) is not measured yet: lower and the oracle need the shim, and wait on a Linux run of the commands below.

| Mutant | Edit | Red |
|---|---|---|
| (m) Rows keyed on the name alone | load/host_bindings.go, `parseHostBindings`: `key := [2]string{row.Name, row.Declaration.File}` made `key := [2]string{row.Name, ""}` | TestHostBindingsKeyANameByItsFile: the same name in another file is refused as a second row. The real table stops parsing with it, so TestHostBindingsAudit fails at its first line and every reader of the table fails closed, as under (b) |
| (n) A declarator's row taken by name alone | lower/host_bindings.go, `hostBindingNamed`: `if rows[index].Name == name && rows[index].Declaration.File == file {` made `if rows[index].Name == name {` | TestHostBindingTracingProcessIsItsOwnRow, both rows: tracing.ts's declaration meets core.ts's row, the first process row, whose type text it isn't, and is refused as an ambient value declaration at tracing.ts:4:1. TestHostBindingUnmatchedDeclarationIsRefused/another_file goes red with them: main.ts's onProfilerEvent declaration meets performance.ts's row, whose keyword and type text it has, and lowers. In the oracle, TestHostBindingsHeldToNode/process/tracing.ts: a row cleared on every target stops |

```sh
go test ./go/compiler/load -count=1 -run '^TestHostBindingsKeyANameByItsFile$'
go test ./go/compiler/lower -count=1 -run '^(TestHostBindingTracingProcessIsItsOwnRow|TestHostBindingUnmatchedDeclarationIsRefused)$'
ADAMIC_GATE_UNCACHED=1 go test ./go/tests/oracle -count=1 -run '^TestHostBindingsHeldToNode$/^process$/^tracing.ts$'
```

(m), exit 1, the failing assertion lines verbatim:

```text
    host_bindings_test.go:184: the same name in another file: got load: host binding row 2 (process): a second row for the name in tracing.ts, want two rows
    host_bindings_test.go:19: load: host binding row 3 (process): a second row for the name in tracing.ts
```

## CommonJS answers (#93w9rtz, Nov 13 2026)

Measured through `ahra loom job` on the scratch boxes, Go 1.27.1, Node v24.19.0, `GOFLAGS=-buildvcs=false`, `ADAMIC_GATE_UNCACHED=1`: J-nnq15xv for (l) to (r) at 5f01e471, J-0ezjwa3 again for (l), (n) and (o) with only the failing lines kept, and J-j5xqkdd for (l), (n), (o) and (s) at 113cc81e, after Platforms' equality must. Each edit was applied exactly once (perl counts the substitution and refuses otherwise), its tests ran, and the file was restored from a saved copy before the next. All three jobs exited 0, which the script gives only when every mutant went red and `git diff --quiet` held after the last. (l) restates the row above for hostBindingStopIn's new shape: its format test is now the whole bundle branch.

| Mutant | Exact edit | Red |
| --- | --- | --- |
| (l) A bundle build judged as an ES one | lower/host_bindings.go, `hostBindingStopIn`: `	if lowering.moduleFormat == ModuleFormatCommonJSBundle {` made `	if false {` | TestHostBindingRowsStopInACommonJsBundle/core.ts's_require: the bundle build lowers require Absent (got `<nil>`), and TestHostBindingStopInJudgesTheCommonJsAnswer's bundle cases all get `""` |
| (n) An unmeasured row admitted | the same function: `		if row.Node.CommonJs == "" {` made `		if false {` | TestHostBindingStopInJudgesTheCommonJsAnswer, "unmeasured, bundle": got `""`, want "the host binding process in a build declared one CommonJS bundle, its row measured in ES module mode only (#redxes2)," |
| (o) The columns not judged against the CommonJS answer | the same function: `		if !hostBindingColumnsGive(row, row.Node.CommonJs) {` made `		if false {` | Remeasured at 113cc81e (J-j5xqkdd), where the equality test stands before it: TestHostBindingStopInJudgesTheCommonJsAnswer, "Provided columns, undefined in both", got `""`, want the columns stop. require no longer reaches the columns test, since its two answers differ. At 5f01e471 (J-nnq15xv, J-0ezjwa3), before the equality test, (o) reddened "Absent columns, function", "Provided columns, undefined" and TestHostBindingRowsStopInACommonJsBundle/core.ts's_require |
| (p) A recorded CommonJS answer flipped | go/compiler/load/host_bindings.json, the first `"commonjs": "object"` (core.ts's process) made `"commonjs": "undefined"` | TestHostBindingsHeldToNode/process/core.ts: Node as a CommonJS script prints `object` |
| (q) The probe run as a module, not a script | go/tests/oracle/host_bindings_test.go, `onNodeCommonJs`: `"probe.cjs"` made `"probe.mjs"` | TestNodeCommonJsProbeIsAScript: stdout "undefined undefined undefined undefined", want the module wrapper's names; TestHostBindingsHeldToNode/require/core.ts: stdout "undefined", want the row's CommonJS typeof "function" |
| (r) A row naming a Node the test doesn't run | go/compiler/load/host_bindings.json, the first `"version": "v24.19.0"` (onProfilerEvent's) made `"version": "v24.21.0"` | TestHostBindingsHeldToNode: "onProfilerEvent in performance.ts: the row names Node v24.21.0, and this test runs v24.19.0" |
| (s) A row whose two answers differ judged by its columns alone | lower/host_bindings.go, `hostBindingStopIn`: `		if row.Node.CommonJs != row.Node.TypeOf {` made `		if false {` (Platforms' must) | J-j5xqkdd at 113cc81e: TestHostBindingStopInJudgesTheCommonJsAnswer, "Provided columns, object then function", got `""`: the synthetic Provided row answering object as a module and function as a script lowers under the bundle. "Absent columns, function" and "Provided columns, undefined" get the columns stop where the both-answers stop is wanted, and TestHostBindingRowsStopInACommonJsBundle/core.ts's_require goes red the same way |
