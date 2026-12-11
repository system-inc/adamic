package worker

import "testing"

var kvCapabilityMutants = []workerMutation{
	{
		"kv-slot-symbol",
		"go/compiler/lower/worker_environment_rules.go",
		`(!kvOnly && rules.exact(subjectType)) || rules.kv(subjectType)`,
		`(!kvOnly && rules.exact(subjectType))`,
		"TestWorkerKvCapabilityStops/let",
		"KV capability boundary let",
	},
	{
		"kv-function-value",
		"go/compiler/lower/worker_environment_rules.go",
		`if rules.kvFunction(symbol) {`,
		`if false && rules.kvFunction(symbol) {`,
		"TestWorkerKvCapabilityStops/callback",
		"KV capability boundary callback",
	},
	{
		"kv-registration",
		"go/compiler/lower/lowering_library_node.go",
		`if load.WorkerKv(lowering.checker, proven) {`,
		`if false && load.WorkerKv(lowering.checker, proven) {`,
		"TestWorkerKvCapabilityStops/object_literal",
		"KV capability boundary object_literal",
	},
	{
		"kv-ingress",
		"go/internal/worker/environment.go",
		"return nil, &lower.NotYet{Where: \"worker\", What: \"environment field \" +\n" +
			"\t\t\t\tstrconv.Quote(field.Name()) +\n" +
			"\t\t\t\t\": a Workers binding in the environment waits on the bridge's KV check\"}",
		`_ = (*lower.NotYet)(nil); fields = append(fields, field.Name()); continue`,
		"TestWorkerKvIngressWaitsForBridge",
		"KV ingress contract",
	},
	{
		"kv-field-name",
		"go/internal/worker/environment.go",
		`load.WorkerKv(types, types.GetTypeOfSymbol(field))`,
		`types.GetTypeOfSymbol(field).Symbol()!=nil && types.GetTypeOfSymbol(field).Symbol().Name()=="KvNamespace"`,
		"TestWorkerKvFieldIdentityIsPreludeSymbol",
		"KV field identity",
	},
	{
		"kv-suspended",
		"go/compiler/lower/worker_environment_rules.go",
		`if kvSuspendedError := rules.kvSuspended(node); kvSuspendedError != nil {`,
		`if kvSuspendedError := rules.kvSuspended(node); false && kvSuspendedError != nil {`,
		"TestWorkerKvSuspendedResultsWait/held_promise",
		"KV suspended result held_promise",
	},
	{
		"kv-suspended-callee",
		"go/compiler/lower/worker_environment_rules.go",
		`if !handsBinding || !rules.suspendedResult(rules.lowering.checker.GetTypeAtLocation(node)) {`,
		`if !handsBinding || !rules.suspendedResult(rules.lowering.checker.GetTypeAtLocation(node)) ||` +
			` ast.SkipParentheses(node.Expression()).Kind != ast.KindIdentifier {`,
		"TestWorkerKvSuspendedResultsWait/held_iife",
		"KV suspended result held_iife",
	},
	{
		"kv-purity",
		"go/internal/worker/purity.go",
		`if capabilities[program.Functions[index].Position] {`,
		`if false && capabilities[program.Functions[index].Position] {`,
		"TestWorkerKvPurityRefusesOpaqueBindings",
		"KV purity",
	},
}

func TestProduct_WorkerKvSlotMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[0], false)
}
func TestProduct_WorkerKvFunctionMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[1], false)
}
func TestProduct_WorkerKvRegistrationMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[2], false)
}
func TestProduct_WorkerKvIngressMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[3], false)
}
func TestProduct_WorkerKvFieldMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[4], false)
}
func TestProduct_WorkerKvSuspendedMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[5], false)
}
func TestProduct_WorkerKvSuspendedCalleeMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[6], false)
}
func TestProduct_WorkerKvPurityMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, kvCapabilityMutants[7], false)
}
func TestWorkerKvCapabilityMutantsAreCaught(test *testing.T) {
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
		kvCapabilityMutant.check = "TestWorkerKvCapabilityStops/callback"
		kvCapabilityMutant.witness = "KV capability boundary callback"
		runWorkerMutant(test, kvCapabilityMutant)
	})
}
