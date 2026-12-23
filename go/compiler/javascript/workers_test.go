package javascript

import (
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
	"os/exec"
	"testing"
)

func TestNodeGlobalUseMatchesOnlyNodeGlobals(test *testing.T) {
	test.Parallel()
	for code, want := range map[string]string{
		"Buffer.from(text)":                       "Buffer.",
		"(process.env.HOME)":                      "process.",
		`import { readFileSync } from "node:fs";`: "node:",
		"!ArrayBuffer.isView(value)":              "",
		"adamicProcess.exit(0)":                   "",
	} {
		if got := NodeGlobalUse(code); got != want {
			test.Errorf("NodeGlobalUse(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestWorkersCalleeWithoutNodeGlobals(test *testing.T) {
	test.Parallel()
	for _, one := range []struct {
		name  string
		count int
	}{{"ordinary", 0}, {"argument count", 1}} {
		test.Run(one.name, func(test *testing.T) {
			test.Parallel()
			program := &ir.Program{
				Source: "worker.a",
				Locals: []ir.Local{{Name: "count", Type: ir.Number, Function: 0}},
				Functions: []ir.Function{{
					Name:           "handle",
					ArgumentsCount: one.count,
					Returns:        ir.Number,
					Body:           []ir.Statement{ir.Return{Value: ir.NumberConstant{Value: 1}}},
				}},
			}
			runtime := "const noop=()=>{}; export {noop as encodeJson,noop as decodeJson,noop as fileStatus,noop as panic,noop as programArguments,noop as readBinaryFile,noop as readDirectory,noop as readTextFile,noop as utf8At,noop as utf8ByteLength,noop as writeTextFile};"
			code := JavaScriptWith(program, Options{RuntimeImport: "data:text/javascript," + runtime})
			if forbidden := NodeGlobalUse(code); forbidden != "" {
				test.Fatalf("Workers module uses unavailable %s", forbidden)
			}
			code += `
globalThis.process=undefined; globalThis.Buffer=undefined;
const own={run:{code:(_closure,values)=>values[0]+1}};
console.log(adamicCall(adamicCallee(own,'run'),[41]));
const inherited=Object.create({run:(receiver,value)=>receiver.base+value}); inherited.base=2;
console.log(adamicCall(adamicCallee(inherited,'run'),[40]));
`
			stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), exec.CommandContext(
				test.Context(),
				"node",
				"--input-type=module",
				"-e",
				code,
			))
			if captureError != nil || string(stdout) != "42\n42\n" || len(stderr) != 0 {
				test.Fatalf(
					"Workers method dispatch without Node globals: %v\nstdout %q\nstderr %q",
					captureError,
					stdout,
					stderr,
				)
			}
		})
	}
}
