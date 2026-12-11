package javascript

import (
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func (javascriptEmitter *emitter) nodeFileSystemFile(call ir.NodeFsFile) string {
	arguments := make([]string, len(call.Arguments))
	for index, argument := range call.Arguments {
		arguments[index] = javascriptEmitter.value(argument)
	}
	switch call.Operation {
	case "set_timeout":
		return "adamicSetTimeout(" +
			arguments[0] +
			", " +
			arguments[1] +
			", [" +
			strings.Join(arguments[2:], ", ") +
			"])"
	case "clear_timeout":
		return "adamicClearTimeout(" + arguments[0] + ")"
	case "host_watch_file":
		return "adamicNodeFSFile.watchFile(" +
			arguments[0] +
			", {persistent:" +
			arguments[1] +
			", interval:" +
			arguments[2] +
			"}, adamicWatchFileListener(" +
			arguments[3] +
			"))"
	case "host_watch":
		return "adamicFSWatch(" + strings.Join(arguments, ", ") + ")"
	case "host_watch_on":
		return "adamicFSWatchOn(" + arguments[0] + ", " + arguments[1] + ")"
	case "host_unwatch_file":
		if len(arguments) == 2 {
			arguments[1] = "adamicWatchFileListener(" + arguments[1] + ")"
		}
		return "adamicNodeFSFile.unwatchFile(" + strings.Join(arguments, ", ") + ")"
	case "host_stdout_columns":
		return "adamicNodeProcess.stdout.columns"
	case "host_stdout_is_tty":
		return "adamicNodeProcess.stdout.isTTY"
	case "host_stdout_write":
		return "adamicNodeProcess.stdout.write(" + arguments[0] + ")"
	case "host_realpath":
		return "adamicNodeFSFile.realpathSync.native(" + arguments[0] + ")"
	case "host_env_set":
		return "adamicHostEnvironment(" + arguments[0] + ", 'set', " + arguments[1] + ")"
	case "host_env_delete":
		return "adamicHostEnvironment(" + arguments[0] + ", 'delete')"
	case "host_env":
		return "adamicHostEnvironment(" + arguments[0] + ")"
	case "host_join":
		return "adamicNodePath.join(" + strings.Join(arguments, ", ") + ")"
	case "host_tmpdir":
		return "adamicNodeOS.tmpdir()"
	case "host_cwd":
		return "adamicNodeProcess.cwd()"
	case "host_platform":
		return "adamicNodeProcess.platform"
	case "host_chdir":
		return "adamicNodeProcess.chdir(" + arguments[0] + ")"
	case "host_inspector_unavailable":
		return "(() => { class Unavailable extends Error { constructor() { super('Inspector is not available'); this.code = 'ERR_INSPECTOR_NOT_AVAILABLE'; } toString() { return this.name + ' [' + this.code + ']: ' + this.message; } } throw new Unavailable(); })()"
	case "host_require_missing":
		// Node's error for a module that isn't installed, with the first line of its message: native's
		// answer, which the JavaScript backend gives too, since the generated module could find one that is.
		return "(() => { throw Object.assign(new Error(\"Cannot find module '\" + " +
			arguments[0] +
			" + \"'\"), {code: 'MODULE_NOT_FOUND'}); })()"
	case "date_new":
		return "new Date(" + arguments[0] + ")"
	case "date_now":
		return "new Date()"
	case "time_now":
		return "Date.now()"
	case "date_iso_string":
		return "(" + arguments[0] + ").toISOString()"
	case "date_time":
		return "(" + arguments[0] + ").getTime()"
	case "is_file":
		return "(" + arguments[0] + ").isFile()"
	case "is_directory":
		return "(" + arguments[0] + ").isDirectory()"
	case "is_symbolic_link":
		return "(" + arguments[0] + ").isSymbolicLink()"
	case "stats_mode":
		return "(" + arguments[0] + ").mode"
	case "stats_uid":
		return "(" + arguments[0] + ").uid"
	case "stats_gid":
		return "(" + arguments[0] + ").gid"
	case "stats_rdev":
		return "(" + arguments[0] + ").rdev"
	case "stats_blksize":
		return "(" + arguments[0] + ").blksize"
	case "stats_blocks":
		return "(" + arguments[0] + ").blocks"
	case "stats_birthtime_ms":
		return "(" + arguments[0] + ").birthtimeMs"
	case "stats_birthtime":
		return "(" + arguments[0] + ").birthtime"
	case "read_buffer", "read_buffer_fd":
		return "adamicNodeFSFile.readFileSync(" + arguments[0] + ", {flag:" + arguments[1] + "})"
	case "read_file", "read_fd":
		return "adamicNodeFSFile.readFileSync(" + arguments[0] + ", {encoding:'utf8', flag:" + arguments[1] + "})"
	case "open":
		return "adamicNodeFSFile.openSync(" + arguments[0] + ", " + arguments[1] + ", " + arguments[2] + ")"
	case "read_sync":
		return "adamicNodeFSFile.readSync(" +
			arguments[0] +
			", " +
			arguments[1] +
			", " +
			arguments[2] +
			", " +
			arguments[3] +
			", " +
			arguments[4] +
			")"
	case "write":
		return "adamicNodeFSFile.writeSync(" + arguments[0] + ", " + arguments[1] + ", " + arguments[2] + ", 'utf8')"
	case "close":
		return "adamicNodeFSFile.closeSync(" + arguments[0] + ")"
	case "write_file", "write_fd", "write_buffer", "write_buffer_fd":
		return "adamicNodeFSFile.writeFileSync(" +
			arguments[0] +
			", " +
			arguments[1] +
			", {flag:" +
			arguments[2] +
			", mode:" +
			arguments[3] +
			", flush:" +
			arguments[4] +
			", encoding:'utf8'})"
	case "exists":
		return "adamicNodeFSFile.existsSync(" + arguments[0] + ")"
	case "stat":
		return "adamicNodeFSFile.statSync(" + arguments[0] + ", {throwIfNoEntry:" + arguments[1] + "})"
	case "mkdir":
		return "adamicNodeFSFile.mkdirSync(" +
			arguments[0] +
			", {recursive:" +
			arguments[1] +
			", mode:" +
			arguments[2] +
			"})"
	case "mkdtemp":
		return "adamicNodeFSFile.mkdtempSync(" + arguments[0] + ")"
	case "rm":
		return "adamicNodeFSFile.rmSync(" +
			arguments[0] +
			", {recursive:" +
			arguments[1] +
			", force:" +
			arguments[2] +
			"})"
	case "unlink":
		return "adamicNodeFSFile.unlinkSync(" + arguments[0] + ")"
	case "utimes", "utimes_dates", "utimes_atime_date", "utimes_mtime_date":
		return "adamicNodeFSFile.utimesSync(" + arguments[0] + ", " + arguments[1] + ", " + arguments[2] + ")"
	}
	// Invariant: lowering names an fs file operation only from the set above (lower's node:fs file calls).
	panic("javascript: unknown fs file operation " + call.Operation)
}
