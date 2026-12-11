package worker

import "testing"

// Each producer builds only one mutated test executable. Keep products top-level:
// independent overlays must never share a product's subtest trace.
var asyncWorkerMutants = []workerMutation{
	{
		"async-drop-await",
		"go/internal/worker/worker.go",
		`"output = await handle(input);"`,
		`"output = handle(input);"`,
		"TestAsyncBridgeAwaits",
		"async bridge:",
	},
	{
		"async-await-outside-try",
		"go/internal/worker/worker.go",
		`return strings.Replace(bridge, needle, "output = await handle(input);", 1), nil`,
		`return strings.Replace(strings.Replace(bridge, needle, "", 1), "try {", "output = await handle(input);\n\t\ttry {", 1), nil`,
		"TestAsyncBridgeCatchesRejectedPanic",
		"async bridge:",
	},
	{
		"async-accept-non-async",
		"go/internal/worker/worker.go",
		`if ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAsync) {`,
		`if ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAsync) || workerLibraryPromise(result) {`,
		"TestWorkerAsyncContract/non-async-promise",
		"async contract accepted=false:",
	},
	{
		"async-remove-wasm-refusal",
		"go/internal/worker/worker.go",
		`if refuseAsyncWasmError := refuseAsyncWasm(program, asyncHandle, options.Wasm); refuseAsyncWasmError != nil {`,
		`if refuseAsyncWasmError := refuseAsyncWasm(program, asyncHandle, options.Wasm); false {`,
		"TestWorkerAsyncWasmRefusals",
		"async Wasm refusal",
	},
	{
		"async-remove-needle-guard",
		"go/internal/worker/worker.go",
		`if count := strings.Count(bridge, needle); count != 1 {`,
		`if count := strings.Count(bridge, needle); false {`,
		"TestAsyncBridgeRequiresExactlyOneCall/missing",
		"async bridge needle must fail closed:",
	},
}

func TestProduct_WorkerAsyncAwaitMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, asyncWorkerMutants[0], false)
}
func TestProduct_WorkerAsyncTryMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, asyncWorkerMutants[1], false)
}
func TestProduct_WorkerAsyncContractMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, asyncWorkerMutants[2], false)
}
func TestProduct_WorkerAsyncWasmMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, asyncWorkerMutants[3], false)
}
func TestWorkerAsyncMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, mutant := range asyncWorkerMutants {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			runWorkerMutant(test, mutant)
		})
	}
}

func TestProduct_WorkerAsyncNeedleMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, asyncWorkerMutants[4], false)
}
