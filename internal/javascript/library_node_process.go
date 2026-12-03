package javascript

import "github.com/system-inc/adamic/internal/ir"

// process.memoryUsage()'s result has Object's prototype on Node, but native has no honest answer yet
// for four of its five fields, so a run-time key read stops on it as on a host object (Adamic's
// ruling on #ey7aysy). It keeps Node's own fields for lowering's static read of heapUsed, under a
// prototype that isn't Object's, so adamicDynamicGet's host test (dynamic_keyed.go) stops on it as
// native's host_object does. The helper takes the result rather than calling process itself, since
// every module carries it and one for Workers may name no Node global (workers_test.go).
const hostMemoryUsageRuntime = "class AdamicHostObject {}\nconst adamicHostMemoryUsage = usage => Object.setPrototypeOf(usage, AdamicHostObject.prototype);\n"

// process.stdout._handle is native's adamic_node_stdout_handle: absent where Node has no handle, and
// otherwise a host object whose one member, setBlocking, is a closure, since every call road here
// calls a closure's code (#qa1g5f3). Node's Pipe or TTY handle holds setBlocking on its prototype,
// which checks its receiver when called, so the closure is native's: its code throws Node's
// TypeError: Illegal invocation, which every detached call reaches (#0bxc4jh). adamicCallee, the call
// off an object, knows it by its code (stdoutHandleCallee) and calls Node's with the handle as this
// when the object is the handle; off any other object it's called as the field's value, and throws.
// It stays a host value for a key read, as Node's Pipe is, and it's made on the first read and kept,
// since Node's handle is one object for the process, so two reads are ===, as native's are.
const hostStdoutHandleRuntime = "let adamicStdoutHandleValue, adamicStdoutHandleNode;\nconst adamicIllegalInvocation = () => { throw new TypeError('Illegal invocation'); };\nconst adamicHostStdoutHandle = handle => handle === undefined ? undefined : adamicStdoutHandleValue ??= (adamicStdoutHandleNode = handle, Object.setPrototypeOf({ setBlocking: new AdamicClosure(adamicIllegalInvocation, []) }, AdamicHostObject.prototype));\n"

// stdoutHandleCallee is adamicCallee's splice in a program that reads the handle: the handle's own
// setBlocking, called off the handle, is Node's with the handle as its receiver.
const stdoutHandleCallee = "if (object === adamicStdoutHandleValue && object !== undefined && fn instanceof AdamicClosure && fn.code === adamicIllegalInvocation) return { code: (closure, values) => adamicStdoutHandleNode.setBlocking(...values) }; "

// stdoutHandleOptionalCall is adamicOptionalMethodCall's splice, the same test on what its lookup found:
// handle.setBlocking?.(true) doesn't go through adamicCallee, so without it the handle's own call reached
// the closure detached and threw where Node blocks (Runtime's must 1 on #0bxc4jh).
const stdoutHandleOptionalCall = "if (object === adamicStdoutHandleValue && object !== undefined && fn instanceof AdamicClosure && fn.code === adamicIllegalInvocation) return adamicStdoutHandleNode.setBlocking(...values()); "

// stdoutHandleOptionalAnchor is where stdoutHandleOptionalCall goes in adamicOptionalMethodCall: after
// the lookup's undefined test, before the call.
const stdoutHandleOptionalAnchor = "if (fn == null) return undefined; "

func (javascriptEmitter *emitter) nodeProcessCall(call ir.ProcessCall) (string, bool) {
	if call.Operation == "tmpdir" {
		return "adamicNodeTmpdir()", true
	}
	values := map[string]string{
		"performance":     "performance",
		"nextTickFeature": "!!process.nextTick",
		"eol":             "\"\\n\"",
		"handle":          "adamicHostStdoutHandle(process.stdout._handle)",
		"cwd":             "process.cwd()",
		"platform":        "process.platform",
		"pid":             "process.pid",
		"argv":            "process.argv",
		"execArgv":        "process.execArgv",
		"memoryUsage":     "adamicHostMemoryUsage(process.memoryUsage())",
		"now":             "performance.now()",
		"timeOrigin":      "performance.timeOrigin",
		"stackTraceLimit": "Error.stackTraceLimit",
	}
	if value, known := values[call.Operation]; known {
		return value, true
	}
	// The emitted program is an ES module, where Node binds neither __filename nor __dirname, so a
	// bundled image's two are the module's own path and its directory, read from import.meta as
	// Node's url documentation spells them. The emitted module is the whole program, so every module
	// gets them, as every module of a bundle gets the bundle's. Lowering makes these only for a build
	// that declares one bundled image (lower.ModuleFormatCommonJSBundle).
	switch call.Operation {
	case "filename":
		return "adamicNodeURL.fileURLToPath(import.meta.url)", true
	case "dirname":
		return "adamicNodePath.dirname(adamicNodeURL.fileURLToPath(import.meta.url))", true
	}
	if call.Operation == "setStackTraceLimit" {
		return "(Error.stackTraceLimit = " + javascriptEmitter.value(call.Arguments[0]) + ")", true
	}
	methods := map[string]string{
		"chdir":         "process.chdir",
		"stdoutWrite":   "process.stdout.write",
		"mark":          "performance.mark",
		"measure":       "performance.measure",
		"clearMarks":    "performance.clearMarks",
		"clearMeasures": "performance.clearMeasures",
	}
	if method, known := methods[call.Operation]; known {
		return method + "(" + javascriptEmitter.values(call.Arguments) + ")", true
	}
	return "", false
}
