package lower

import (
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// dateNowCall is Date.now(), as a direct call and as the body of its function value
// (library_function_values.go).
func dateNowCall() ir.Expression {
	return ir.NodeFsFile{Operation: "time_now", Of: ir.Number}
}

// A Stats' fields wasm32-wasi has an answer for are registered as any member is: Node's own numbers
// and the four Dates (#6xfkdwj), less nodeStatsField's, which aren't.
func init() {
	RegisterNodeLibraryMembers(
		"node:fs.mkdtempSync",
		"node:fs.rmSync",
		"node:fs.readSync",
		"node:fs.readFileSync",
		"node:fs.openSync",
		"node:fs.writeSync",
		"node:fs.closeSync",
		"node:fs.writeFileSync",
		"node:fs.existsSync",
		"node:fs.statSync",
		"node:fs.mkdirSync",
		"node:fs.unlinkSync",
		"node:fs.utimesSync",
		"node:fs.StatsBase.isFile",
		"node:fs.StatsBase.isDirectory",
		"node:fs.StatsBase.isSymbolicLink",
		"node:globals.ErrnoException.code",
	)
	RegisterNodeLibraryMembers(
		"node:fs.StatsBase.dev",
		"node:fs.StatsBase.nlink",
		"node:fs.StatsBase.ino",
		"node:fs.StatsBase.size",
		"node:fs.StatsBase.atimeMs",
		"node:fs.StatsBase.mtimeMs",
		"node:fs.StatsBase.ctimeMs",
		"node:fs.StatsBase.atime",
		"node:fs.StatsBase.mtime",
		"node:fs.StatsBase.ctime",
	)
}

// localeDateForm is whether a Date method reads or writes the host's locale or its local time zone, the
// forms documentation/rulings.md's host specifics refuse: the toLocale family, the local-time text forms, and every
// getter and setter that isn't its UTC twin.
func localeDateForm(name string) bool {
	if strings.HasPrefix(name, "toLocale") {
		return true
	}
	switch name {
	case "toString", "toDateString", "toTimeString", "getTimezoneOffset", "getFullYear", "getMonth", "getDate",
		"getDay", "getHours", "getMinutes", "getSeconds", "getMilliseconds", "getYear", "setFullYear", "setMonth",
		"setDate", "setHours", "setMinutes", "setSeconds", "setMilliseconds", "setYear":
		return true
	}
	return false
}
