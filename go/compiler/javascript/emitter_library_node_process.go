package javascript

import "github.com/system-inc/adamic/go/compiler/ir"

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
