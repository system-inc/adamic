package native

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type errorJsonRow struct {
	file, scope, name     string
	complete              bool
	keys, measured, probe string
}

// Every error shape is either complete or stops, with the Node measurement that names its keys.
// Factory variants sharing an incomplete shape remain stopped even if this one probe looks simple.
var errorJsonRows = []errorJsonRow{
	{"exceptions.c", "", "error_shape", true, "", "", "throw new Error('x')"},
	{"exceptions.c", "", "absent_message_shape", true, "", "", "throw new Error()"},
	{"exceptions.c", "", "coded_error_shape", true, "code", "code", "require('node:buffer').Buffer.allocUnsafe(-1)"},
	{
		"exceptions.c",
		"",
		"plain_coded_error_shape",
		true,
		"code",
		"code",
		"require('node:buffer').Buffer.allocUnsafe(2**53-1)",
	},
	{"process.c", "valid_code", "shape", true, "code", "code", "process.exitCode=NaN"},
	{
		"node_fs_directory.c",
		"",
		"coded_error_shape",
		true,
		"code",
		"code",
		"require('node:fs').symlinkSync('x\\0y','/__adamic_error_json_missing__/link')",
	},
	{
		"node_fs_file.c",
		"realpath_system_error",
		"shape",
		true,
		"errno,code,syscall,path",
		"errno,code,syscall,path",
		"require('node:fs').realpathSync.native('/__adamic_error_json_missing__/entry')",
	},
	{
		"node_fs_watch_impl.h",
		"adamic_fs_file_host_watch",
		"watch_error_shape",
		true,
		"errno,syscall,code,path,filename",
		"errno,syscall,code,path,filename",
		"require('node:fs').watch('/__adamic_error_json_missing__/entry',()=>{})",
	},
	{
		"node_fs_directory.c",
		"",
		"error_shape",
		false,
		"",
		"errno,code,syscall,path",
		"require('node:fs').readdirSync('/__adamic_error_json_missing__/entry')",
	},
	{
		"node_fs_file.c",
		"",
		"error_shape",
		false,
		"",
		"errno,code,syscall,path",
		"require('node:fs').openSync('/__adamic_error_json_missing__/entry')",
	},
	{"node_fs_file.c", "", "coded_error_shape", false, "", "code", "require('node:fs').openSync('/tmp','bad-flag')"},
	{
		"node_process.c",
		"host_directory_error",
		"shape",
		false,
		"",
		"errno,code,syscall,path,dest",
		"process.chdir('/__adamic_error_json_missing__/entry')",
	},
}

// A new error shape, a missing registration, a changed key list, or a Node order change must fail here.
func TestErrorJSONShapeClosure(test *testing.T) {
	test.Parallel()
	shapes, unknown := scannedHostShapes(test)
	for _, problem := range unknown {
		test.Error(problem)
	}
	rows := map[string]errorJsonRow{}
	for _, row := range errorJsonRows {
		key := fmt.Sprintf("%s%s %s %s[0]", hostShapeRuntime, row.file, row.scope, row.name)
		if _, duplicate := rows[key]; duplicate {
			test.Fatalf("duplicate row %s", key)
		}
		rows[key] = row
	}
	seen := map[string]bool{}
	for _, shape := range shapes {
		if !shape.errorShape {
			continue
		}
		row, ok := rows[shape.key()]
		if !ok {
			test.Errorf("%s has no error key row", shape.key())
			continue
		}
		seen[shape.key()] = true
		test.Run(shape.key(), func(test *testing.T) {
			test.Parallel()
			data, readError := os.ReadFile(filepath.Join("../native_runtime/c", row.file))
			if readError != nil {
				test.Fatal(readError)
			}
			source := string(data)
			pattern := `static\s+adamic_error_json\s+` +
				regexp.QuoteMeta(row.name) +
				`_json\s*=\s*\{\s*&` +
				regexp.QuoteMeta(row.name) +
				`\s*,\s*([^,]+),\s*([0-9]+),\s*NULL,\s*false\s*\}`
			match := regexp.MustCompile(pattern).FindStringSubmatch(source)
			if !row.complete {
				if match != nil {
					test.Fatal("stopping shape now has an entry; remeasure and classify it")
				}
			} else {
				if match == nil {
					test.Fatal("complete shape has no key entry")
				}
				if !strings.Contains(source, "adamic_register_error_json(&"+row.name+"_json)") {
					test.Fatal("entry is not registered")
				}
				keys := []string{}
				if row.keys != "" {
					keys = strings.Split(row.keys, ",")
				}
				if match[2] != strconv.Itoa(len(keys)) {
					test.Fatalf("entry count %s, want %d", match[2], len(keys))
				}
				if len(keys) == 0 {
					if strings.TrimSpace(match[1]) != "NULL" {
						test.Fatal("empty entry has a key array")
					}
				} else {
					keyPattern := regexp.QuoteMeta(strings.TrimSpace(match[1])) + `\[\]\s*=\s*\{([^}]+)\}`
					array := regexp.MustCompile(keyPattern).FindStringSubmatch(source)
					if array == nil {
						test.Fatal("no key array")
					}
					actual := []string{}
					for _, quoted := range regexp.MustCompile(`"[^"\\]*"`).FindAllString(array[1], -1) {
						key, unquoteError := strconv.Unquote(quoted)
						if unquoteError != nil {
							test.Fatal(unquoteError)
						}
						actual = append(actual, key)
					}
					if strings.Join(actual, ",") != row.keys {
						test.Fatalf("entry keys %q, want %q", actual, keys)
					}
				}
			}
			script := `if(process.version!=='v24.19.0')throw Error('unexpected Node version');try {` +
				row.probe +
				`;console.log('no error')} catch(e) {console.log(Object.keys(e).join(','))}`
			if got := runWithInput(test, "", "node", "--eval", script); got != row.measured+"\n" {
				test.Fatalf("Node keys %q, measured %q", got, row.measured+"\n")
			}
		})
	}
	for key := range rows {
		if !seen[key] {
			test.Errorf("error key row %s has no shape", key)
		}
	}
}
