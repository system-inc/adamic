package worker

import "testing"

var wasmWorkerMutants = []workerMutation{
	{
		"original-js-body",
		"go/compiler/javascript/javascript.go",
		"if external, ok := options.ExternalFunctions[index]; ok {",
		"if external, ok := options.ExternalFunctions[index]; ok && false {",
		"TestWasmWorkers/transform",
		"selected JavaScript body ran instead of Wasm",
	},
	{
		"reversed-crossing-arguments",
		"go/compiler/javascript/javascript.go",
		`external, strings.Join(parameters, ", "))`,
		`external, strings.Join([]string{parameters[1], parameters[0]}, ", "))`,
		"TestWasmWorkers/transform",
		"Wasm/source oracle mismatch",
	},
	{
		"accept-console",
		"go/internal/worker/purity.go",
		"case ir.WriteLine:\n\t\t\t\treturn fmt.Errorf(\"calls console\")",
		"case ir.WriteLine:\n\t\t\t\t// Mutant ignores logging.",
		"TestWasmPurity/console",
		"expected refusal",
	},
	{
		"accept-host",
		"go/internal/worker/purity.go",
		"case ir.ProcessCall:\n\t\t\t\toperation := \"process.\" + node.Operation\n\t\t\t\tif node.Operation == \"cwd\" {\n\t\t\t\t\toperation = \"host_cwd\"\n\t\t\t\t}\n\t\t\t\treturn fmt.Errorf(\"impure: host operation %s\", operation)",
		"case ir.ProcessCall:\n\t\t\t\t// Mutant ignores host operations.",
		"TestWasmPurityRefusesHostOperations",
		"expected located host refusal before Wasm build",
	},
	{
		"result-not-released",
		"go/internal/worker/wasm/generate-crossing.mjs",
		"if (handle !== undefined) context.invoke('adamic_result_release', handle);",
		"if (false) context.invoke('adamic_result_release', handle);",
		"TestWasmWorkerMemory",
		"linear memory grew at request",
	},
}

func runWasmWorkerMutantsShard(test *testing.T, shard int) {
	requireMutants(test, true)
	for _, mutant := range wasmWorkerMutants {
		if familyOwns("TestWasmWorkerMutants", shard, mutant.name) {
			test.Run(mutant.name, func(test *testing.T) { test.Parallel(); runWorkerMutant(test, mutant) })
		}
	}
}
