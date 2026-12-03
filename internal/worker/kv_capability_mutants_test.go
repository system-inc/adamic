package worker

import "testing"

var kvCapabilityMutants = []workerMutation{
	{
		"kv-slot-symbol",
		"internal/lower/worker_environment.go",
		`(!kvOnly && r.exact(t)) || r.kv(t)`,
		`(!kvOnly && r.exact(t))`,
		"TestWorkerKVCapabilityStops/let",
		"KV capability boundary let",
	},
	{
		"kv-function-value",
		"internal/lower/worker_kv.go",
		`if r.kvFunction(symbol) {`,
		`if false && r.kvFunction(symbol) {`,
		"TestWorkerKVCapabilityStops/callback",
		"KV capability boundary callback",
	},
	{
		"kv-registration",
		"internal/lower/library_node.go",
		`if load.WorkerKV(l.checker, proven) {`,
		`if false && load.WorkerKV(l.checker, proven) {`,
		"TestWorkerKVCapabilityStops/object_literal",
		"KV capability boundary object_literal",
	},
	{
		"kv-ingress",
		"internal/worker/environment.go",
		`return nil, &lower.NotYet{Where: "worker", What: "environment field " + strconv.Quote(field.Name) + ": a Workers binding in the environment waits on the bridge's KV check"}`,
		`_ = (*lower.NotYet)(nil); fields = append(fields, field.Name); continue`,
		"TestWorkerKVIngressWaitsForBridge",
		"KV ingress contract",
	},
	{
		"kv-field-name",
		"internal/worker/environment.go",
		`load.WorkerKV(types, types.GetTypeOfSymbol(field))`,
		`types.GetTypeOfSymbol(field).Symbol()!=nil && types.GetTypeOfSymbol(field).Symbol().Name=="KvNamespace"`,
		"TestWorkerKVFieldIdentityIsPreludeSymbol",
		"KV field identity",
	},
	{
		"kv-suspended",
		"internal/lower/worker_kv.go",
		`if err := r.kvSuspended(n); err != nil {`,
		`if err := r.kvSuspended(n); false && err != nil {`,
		"TestWorkerKVSuspendedResultsWait/held_promise",
		"KV suspended result held_promise",
	},
	{
		"kv-suspended-callee",
		"internal/lower/worker_kv.go",
		`if !handsBinding || !r.suspendedResult(r.l.checker.GetTypeAtLocation(n)) {`,
		`if !handsBinding || !r.suspendedResult(r.l.checker.GetTypeAtLocation(n)) || ast.SkipParentheses(n.Expression()).Kind != ast.KindIdentifier {`,
		"TestWorkerKVSuspendedResultsWait/held_iife",
		"KV suspended result held_iife",
	},
	{
		"kv-purity",
		"internal/worker/purity.go",
		`if capabilities[program.Functions[index].Position] {`,
		`if false && capabilities[program.Functions[index].Position] {`,
		"TestWorkerKVPurityRefusesOpaqueBindings",
		"KV purity",
	},
}

func TestProduct_WorkerKVSlotMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[0], false)
}
func TestProduct_WorkerKVFunctionMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[1], false)
}
func TestProduct_WorkerKVRegistrationMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[2], false)
}
func TestProduct_WorkerKVIngressMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[3], false)
}
func TestProduct_WorkerKVFieldMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[4], false)
}
func TestProduct_WorkerKVSuspendedMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[5], false)
}
func TestProduct_WorkerKVSuspendedCalleeMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[6], false)
}
func TestProduct_WorkerKVPurityMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[7], false)
}
func TestWorkerKVCapabilityMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, index := range []int{0, 1, 2, 3, 4, 5, 6, 7} {
		kvCapabilityMutant := kvCapabilityMutants[index]
		test.Run(
			kvCapabilityMutant.name,
			func(test *testing.T) { test.Parallel(); runWorkerMutant(test, kvCapabilityMutant) },
		)
	}
	test.Run("slot-callback", func(test *testing.T) {
		test.Parallel()
		kvCapabilityMutant := kvCapabilityMutants[0]
		kvCapabilityMutant.check = "TestWorkerKVCapabilityStops/callback"
		kvCapabilityMutant.witness = "KV capability boundary callback"
		runWorkerMutant(test, kvCapabilityMutant)
	})
}
