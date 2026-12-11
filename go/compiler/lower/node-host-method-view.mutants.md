# Mutants for the host method view rule (#sn788gx)

Each is applied alone to go/compiler/lower/library_node.go. Run the command each names.

(a) The clause taken out. Replace

    if host && programDeclared(property) && len(absent) == 0 && lowering.nodeHostMethodOffShape(own, member) {

with

    if false && host && programDeclared(property) && len(absent) == 0 && lowering.nodeHostMethodOffShape(own, member) {

`go test ./go/tests/oracle -run 'TestNodeHostMethodViewNotYet' -count=1`: all seven pins go red. With ADAMIC_HOST_METHOD_MUTANT=1 each lowers and disagrees with Node (six die with "a method the checker proved is there is missing", and the optional view prints true where Node prints false). `go test ./go/compiler/lower -run 'TestNodeWatchInheritedOnMutant' -count=1` goes red too: under Library's mutant, ChildProcess's on view lowers again.

(b) performance's now dropped from the slot table. Replace

    "node:perf_hooks.Performance.now":           true,

with

    "node:perf_hooks.Performance.now":           false,

`go test ./go/tests/oracle -run 'TestNodeHostViewRegisteredAgrees' -count=1`: now_related goes red.

(c) FSWatcher's on dropped from the slot table. Replace

    "node:fs.FSWatcher.on":                      true,

with

    "node:fs.FSWatcher.on":                      false,

`go test ./go/compiler/lower -run 'TestNodeWatchTscShape' -count=1` goes red: tsc's FsWatchWorkerWatcher view of an FSWatcher reads on, which the runtime holds as a slot.

(d) The routed host binding's declaration admission judged as any view. Replace

    len(absent) == 0 && lowering.nodeHostMethodOffShape(own, member) {

with

    lowering.nodeHostMethodOffShape(own, member) {

`go test ./go/compiler/lower -run 'TestHostBindingProcessReads|TestHostBindingAliasesStayJudged' -count=1` goes red: core.ts's process binding names nextTick, whose reads route through node:process, and the direct-read control stops.
