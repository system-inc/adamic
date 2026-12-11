package fresh_test

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/fresh"
)

func TestNodeFileSystemFileOperationsAreKnown(test *testing.T) {
	test.Parallel()
	operations := map[string]ir.Type{
		"read_sync":           ir.Number,
		"read_buffer":         ir.Uint8Array,
		"read_buffer_fd":      ir.Uint8Array,
		"read_file":           ir.String,
		"read_fd":             ir.String,
		"open":                ir.Number,
		"write_buffer":        0,
		"write_buffer_fd":     0,
		"write":               ir.Number,
		"close":               0,
		"write_file":          0,
		"write_fd":            0,
		"exists":              ir.Boolean,
		"stat":                ir.Object,
		"mkdir":               ir.String,
		"unlink":              0,
		"utimes":              0,
		"utimes_dates":        0,
		"utimes_atime_date":   0,
		"utimes_mtime_date":   0,
		"is_file":             ir.Boolean,
		"is_directory":        ir.Boolean,
		"is_symbolic_link":    ir.Boolean,
		"date_new":            ir.Object,
		"host_watch_file":     ir.Number,
		"host_unwatch_file":   ir.Number,
		"host_watch":          ir.Object,
		"host_watch_on":       ir.Object,
		"host_stdout_columns": ir.MaybeNumber,
		"host_stdout_is_tty":  ir.MaybeBoolean,
		"host_stdout_write":   ir.Number,
		"date_time":           ir.Number,
		"date_iso_string":     ir.String,
		"host_realpath":       ir.String,
		"stats_mode":          ir.Number,
		"stats_birthtime_ms":  ir.Number,
		"stats_birthtime":     ir.Object,
	}
	for operation, result := range operations {
		test.Run(operation, func(test *testing.T) {
			test.Parallel()
			// A nested host expression also checks that arguments are walked.
			program := &ir.Program{Main: []ir.Statement{ir.Evaluate{Value: ir.NodeFsFile{
				Operation: operation, Of: result,
				Arguments: []ir.Expression{ir.NodeFsFile{Operation: "date_new", Of: ir.Object}},
			}}}}
			for _, write := range fresh.ProveWrites(program) {
				if write.Kind == fresh.WriteUnknown {
					test.Fatalf("unhandled host expression: %s", write.Why)
				}
			}
		})
	}
}

func TestNodeFileSystemFileOperandsStillJudgeWrites(test *testing.T) {
	test.Parallel()
	closes := ir.ArrayPush{Array: ir.Property{Object: ir.Read{Local: 0, Of: ir.Object}, Name: "nodes", Of: ir.Array},
		Value: ir.Read{Local: 0, Of: ir.Object}, Element: ir.Object, Site: 2}
	program := regexTreeProgram(ir.NodeFsFile{Operation: "write", Of: ir.Number, Arguments: []ir.Expression{closes}})
	program.Main = []ir.Statement{
		ir.Declare{
			Local: 1,
			Value: ir.ObjectLiteral{Fields: []ir.Field{{Name: "nodes", Value: ir.ArrayLiteral{Element: ir.Object}}}},
		},
		ir.Evaluate{Value: ir.Call{Function: 0, Arguments: []ir.Expression{ir.Read{Local: 1, Of: ir.Object}}}},
	}
	program.Locals = append(program.Locals, ir.Local{Type: ir.Object, Function: -1})
	for _, write := range fresh.ProveWrites(program) {
		if write.Site == 2 && !write.Proven && write.Kind == fresh.WriteElement {
			return
		}
	}
	test.Fatal("fs argument evaluation lost the cycle-closing write")
}

func TestNodeFileSystemFileDoesNotEscapeBorrowedObjects(test *testing.T) {
	test.Parallel()
	for _, operation := range []string{"is_file", "date_time", "utimes_dates"} {
		program := regexTreeProgram(ir.NodeFsFile{
			Operation: operation,
			Of:        ir.Number,
			Arguments: []ir.Expression{ir.Read{Local: 0, Of: ir.Object}},
		})
		writes := fresh.ProveWrites(program)
		if len(writes) != 1 || !writes[0].Proven {
			test.Errorf("%s: borrowed argument poisoned a fresh tree write: %+v", operation, writes)
		}
	}
}

func TestNodeFileSystemFileResultsAreFresh(test *testing.T) {
	test.Parallel()
	for _, operation := range []string{"stat", "date_new"} {
		program := &ir.Program{
			Locals: []ir.Local{{Type: ir.Object, Function: 0}, {Type: ir.Object, Function: 0}},
			Functions: []ir.Function{{Name: "hostResult", Closure: true, Parameters: []int{0}, Body: []ir.Statement{
				ir.Declare{Local: 1, Value: ir.NodeFsFile{Operation: operation, Of: ir.Object}},
				ir.SetProperty{
					Object: ir.Read{Local: 1, Of: ir.Object},
					Name:   "saved",
					Value:  ir.Read{Local: 0, Of: ir.Object},
					Site:   1,
				},
				ir.Return{},
			}}},
		}
		writes := fresh.ProveWrites(program)
		if len(writes) != 1 || !writes[0].Proven {
			test.Errorf("%s: result must be confined even when its stored value is outside: %+v", operation, writes)
		}
	}
}

func TestWatchFileRetainedOperandsEscape(test *testing.T) {
	test.Parallel()
	for _, operation := range []string{"host_watch_file", "host_unwatch_file"} {
		program := &ir.Program{
			Locals: []ir.Local{{Type: ir.Object, Function: 0}, {Type: ir.Object, Function: 0}},
			Functions: []ir.Function{{Name: "retain", Closure: true, Parameters: []int{0}, Body: []ir.Statement{
				ir.Declare{Local: 1, Value: ir.ObjectLiteral{}},
				ir.Evaluate{Value: ir.NodeFsFile{
					Operation: operation,
					Of:        ir.Number,
					Arguments: []ir.Expression{ir.Read{Local: 1, Of: ir.Object}},
				}},
				ir.SetProperty{
					Object: ir.Read{Local: 1, Of: ir.Object},
					Name:   "saved",
					Value:  ir.Read{Local: 0, Of: ir.Object},
					Site:   1,
				},
				ir.Return{},
			}}},
		}
		writes := fresh.ProveWrites(program)
		want := operation == "host_unwatch_file"
		if len(writes) != 1 || writes[0].Proven != want {
			test.Fatalf("%s: retained holder versus borrowed holder: %+v", operation, writes)
		}
	}
}

// fs.watch's listener and FSWatcher.on's receiver and listener are held by the runtime past the call.
func TestWatchRetainedOperandsEscape(test *testing.T) {
	test.Parallel()
	for _, operation := range []string{"host_watch", "host_watch_on", "date_time"} {
		program := &ir.Program{
			Locals: []ir.Local{{Type: ir.Object, Function: 0}, {Type: ir.Object, Function: 0}},
			Functions: []ir.Function{{Name: "retain", Closure: true, Parameters: []int{0}, Body: []ir.Statement{
				ir.Declare{Local: 1, Value: ir.ObjectLiteral{}},
				ir.Evaluate{Value: ir.NodeFsFile{
					Operation: operation,
					Of:        ir.Object,
					Arguments: []ir.Expression{ir.Read{Local: 1, Of: ir.Object}},
				}},
				ir.SetProperty{
					Object: ir.Read{Local: 1, Of: ir.Object},
					Name:   "saved",
					Value:  ir.Read{Local: 0, Of: ir.Object},
					Site:   1,
				},
				ir.Return{},
			}}},
		}
		writes := fresh.ProveWrites(program)
		want := operation == "date_time"
		if len(writes) != 1 || writes[0].Proven != want {
			test.Fatalf("%s: retained holder versus borrowed holder: %+v", operation, writes)
		}
	}
}
