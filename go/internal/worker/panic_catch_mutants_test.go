package worker

import "testing"

var panicCatchMutants = []workerMutation{
	{
		"panic-catch-identity",
		"go/compiler/javascript/emitter.go",
		`javascriptEmitter.line("if (adamicIsPanic(%s)) throw %s;", caught, caught)`,
		`_ = caught`,
		"TestWorkerPanicIsNeverCaught/catch",
		"a panic reached the program catch",
	},
	{
		"panic-finally-guard",
		"go/compiler/javascript/emitter.go",
		`javascriptEmitter.line("if (!adamicProcessExiting() && !%s) {", panicking)`,
		`javascriptEmitter.line("if (!adamicProcessExiting()) {")`,
		"TestWorkerPanicIsNeverCaught/finally",
		"a finally ran while a panic unwound",
	},
	{
		"panic-finally-unset",
		"go/compiler/javascript/emitter.go",
		`javascriptEmitter.line("\tif (adamicIsPanic(%s)) %s = true;", unwinding, panicking)`,
		`javascriptEmitter.line("\tif (adamicIsPanic(%s)) %s;", unwinding, panicking)`,
		"TestWorkerPanicIsNeverCaught/finally_return",
		"a finally return swallowed a panic",
	},
	{
		"panic-wasm-trap",
		"go/internal/worker/wasm.go",
		`if (error instanceof WebAssembly.RuntimeError) throw new AdamicPanic('Wasm trap: ' + error.message); `,
		``,
		"TestWorkerPanicIsNeverCaught/wasm_trap",
		"a Wasm trap reached the program catch",
	},
}

func TestProduct_WorkerPanicCatchMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, panicCatchMutants[0], false)
}
func TestProduct_WorkerPanicFinallyMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, panicCatchMutants[1], false)
}
func TestProduct_WorkerPanicUnsetMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, panicCatchMutants[2], false)
}
func TestProduct_WorkerPanicTrapMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, panicCatchMutants[3], false)
}
func TestWorkerPanicCatchMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, mutant := range panicCatchMutants {
		test.Run(mutant.name, func(test *testing.T) { test.Parallel(); runWorkerMutant(test, mutant) })
	}
}
