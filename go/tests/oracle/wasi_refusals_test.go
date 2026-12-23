package oracle

import "testing"

// These are asserted outcomes, never skips. Each runner checks both directions:
// a new refusal fails, and a listed fixture that runs must leave its table.
var wasiInputRefusedFixtures = map[string]string{
	"go/tests/oracle/testdata/node_process_host.a": "wasm32-wasi refuses process.platform: WASI has no Node host platform; use a native Node host target",
}

var wasiFileRefusedFixtures = map[string]string{
	"write_buffer": "file creation permission bits are not supported",
	"write_file":   "file creation permission bits are not supported",
	"mkdir":        "directory creation permission bits are not supported",
}

var wasiRefusedFixtures = map[string]string{
	// fs.watch's fixtures, refused at their first host entry `WASI` lacks.
	"go/tests/oracle/testdata/host_watch/close_pending.a":        "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/close_twice.a":          "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/create.a":               "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/missing.a":              "wasm32-wasi refuses fs.watch: wasi preview1 has no file system event provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/mkdir.a":                "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/on_returns.a":           "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/self_close.a":           "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/self_delete.a":          "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/tsc_shape.a":            "wasm32-wasi refuses fs.watch: wasi preview1 has no file system event provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/unlink.a":               "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/unref.a":                "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/unwatch_file_pending.a": "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch/write.a":                "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	// The error-stringify fixture raises fs.watch's own error, refused at the same host entry.
	"go/tests/oracle/testdata/json_errors/watch.a": "wasm32-wasi refuses fs.watch: wasi preview1 has no file system event provider; use a native Node host target",

	"go/tests/oracle/testdata/host_watch_file/missing.a":                     "wasm32-wasi refuses fs.unwatchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/appearance.a":                  "wasm32-wasi refuses fs.unwatchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/mtime.a":                       "wasm32-wasi refuses fs.unwatchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/cancel_one.a":                  "wasm32-wasi refuses fs.unwatchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/cancel_all.a":                  "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/duplicate.a":                   "wasm32-wasi refuses fs.unwatchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/batch.a":                       "wasm32-wasi refuses fs.unwatchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/unref.a":                       "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/listener_throw.a":              "wasm32-wasi refuses fs.unwatchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/tsc_close.a":                   "wasm32-wasi refuses fs.watchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/interval_undefined.a":          "wasm32-wasi refuses fs.watchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	"go/tests/oracle/testdata/host_watch_file/interval_undefined_uncaught.a": "wasm32-wasi refuses fs.watchFile: wasi preview1 has no stat-polling watcher provider; use a native Node host target",
	// setTimeout called from source, refused at its one host entry `WASI` lacks.
	"go/tests/oracle/testdata/timers_source/callback_throw.a":       "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/clear_kinds.a":          "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/clear_then_set.a":       "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/fewer_parameters.a":     "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/forwarded.a":            "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/order.a":                "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_nan.a":            "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_negative.a":       "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_overflow.a":       "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_nan_twice.a":      "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_negative_twice.a": "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_overflow_twice.a": "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_kinds.a":          "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_order_main.a":     "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_order_callback.a": "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_order_job.a":      "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/delay_computed.a":       "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/list_order.a":           "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/fresh_start.a":          "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/value_read.a":           "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/optional.a":             "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/label.a":                "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/views.a":                "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/program_widened.a":      "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",
	"go/tests/oracle/testdata/timers_source/type_query.a":           "wasm32-wasi refuses setTimeout: wasi preview1 has no monotonic timer provider; use a native Node host target",

	programHost14Path: "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	// A Stats' mode, which preview 1's filestat has no permission bits for (#6xfkdwj).
	"go/tests/oracle/testdata/stats_fields/fields.a":        "wasm32-wasi refuses fs.Stats.mode: wasi preview1's filestat has no permission bits; use a native Node host target",
	"go/tests/oracle/testdata/stats_fields/mode.a":          "wasm32-wasi refuses fs.Stats.mode: wasi preview1's filestat has no permission bits; use a native Node host target",
	"go/tests/oracle/testdata/closure_convention_host24.ts": "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
	"go/tests/oracle/testdata/node_fs_rm_options.a":         "wasm32-wasi refuses fs.mkdtempSync: WASI has no temporary directory creation; use a native Node host target",
}

var wasiProcessRefusedFixtures = map[string]string{
	"host":         "wasm32-wasi refuses process.platform: WASI has no Node host platform; use a native Node host target",
	"os_namespace": "wasm32-wasi refuses process.platform: WASI has no Node host platform; use a native Node host target",
	"terminal":     "process.stdout._handle requires terminal flag control",
	"blocking":     "process.stdout._handle requires terminal flag control",
}

func assertWasiRefusal(test *testing.T, fixture, reason string, refused map[string]string) bool {
	test.Helper()
	want, listed := refused[fixture]
	if reason == "" {
		if listed {
			test.Fatalf("%s: listed wasm32 refusal %q, but it ran", fixture, want)
		}
		return false
	}
	if !listed {
		test.Fatalf("%s: unlisted wasm32 refusal: %s", fixture, reason)
	}
	if reason != want {
		test.Fatalf("%s: wasm32 refusal changed: got %q, want %q", fixture, reason, want)
	}
	test.Logf("REFUSED %s: %s", fixture, reason)
	return true
}
