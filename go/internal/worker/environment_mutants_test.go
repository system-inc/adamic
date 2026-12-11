package worker

import "testing"

var environmentMutants = []workerMutation{
	{
		"environment-drop-validation",
		"go/internal/worker/environment.go",
		`if (typeof value !== 'string') {`,
		`if (false) {`,
		"TestEnvironmentBridgeRejectsBindingsPrivately",
		"environment bridge:",
	},
	{
		"environment-drop-projection",
		"go/internal/worker/environment.go",
		`"handle(input, environment)"`,
		`"handle(input, env)"`,
		"TestEnvironmentBridgeProjectsDeclaredNames",
		"environment bridge:",
	},
	{
		"environment-accept-number",
		"go/internal/worker/environment.go",
		`if types.GetTypeOfSymbol(field) != types.GetStringType() {`,
		`if false {`,
		"TestWorkerEnvironmentContract/number",
		"environment contract accepted=false:",
	},
	{
		"environment-log-value",
		"go/internal/worker/environment.go",
		`console.error('environment binding ' + JSON.stringify(name) + ' is missing or not a string');`,
		`console.error('environment binding ' + JSON.stringify(name) + ' is missing or not a string: ' + String(value));`,
		"TestEnvironmentBridgeRejectsBindingsPrivately",
		"environment bridge:",
	},
	{
		"environment-remove-wasm-needle-guard",
		"go/internal/worker/wasm.go",
		`if count := strings.Count(bridge, needle); count != 1 {`,
		`if count := strings.Count(bridge, needle); false {`,
		"TestInitializeWasmBridgeRequiresExactlyOneExport/missing",
		"Wasm bridge needle must fail closed:",
	},
}

func TestProduct_WorkerEnvironmentValidationMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentMutants[0], false)
}
func TestProduct_WorkerEnvironmentProjectionMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentMutants[1], false)
}
func TestProduct_WorkerEnvironmentContractMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentMutants[2], false)
}
func TestProduct_WorkerEnvironmentPrivacyMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentMutants[3], false)
}
func TestWorkerEnvironmentMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, environmentMutant := range environmentMutants {
		test.Run(
			environmentMutant.name,
			func(test *testing.T) { test.Parallel(); runWorkerMutant(test, environmentMutant) },
		)
	}
}

func TestProduct_WorkerEnvironmentWasmNeedleMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentMutants[4], false)
}
