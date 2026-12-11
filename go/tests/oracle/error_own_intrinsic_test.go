package oracle

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

func errorOwnIntrinsicPath(test *testing.T, path string) string {
	test.Helper()
	absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return absolute
}

func TestDetachedErrorOwnIntrinsic(test *testing.T) {
	test.Parallel()
	const fixtures = "go/tests/oracle/testdata/error_own_intrinsic"
	for _, probe := range []struct {
		path   string
		stdout string
	}{
		{fixtures + "/162-166-error-hidden-by-view.ts", "true\n"},
		{fixtures + "/caught-code.ts", "true\n"},
		{fixtures + "/host-code.ts", "true\n"},
		{fixtures + "/system-error.ts", "true\ntrue\ntrue\ntrue\nfalse\ntrue\n"},
		{fixtures + "/direct-error-code.ts", "true\ntrue\ntrue\ntrue\n"},
		{fixtures + "/unrelated-own-field.ts", "true\nfalse\ntrue\n"},
		{fixtures + "/computed-literal-field.ts", "true\nfalse\ntrue\n"},
		{fixtures + "/table.ts", "false\ntrue\ntrue\nfalse\ntrue\nfalse\ntrue\n"},
		{fixtures + "/message-after-write.ts", "false\ntrue\n"},
		{fixtures + "/coded.ts", "false\ntrue\n"},
		{fixtures + "/type-error.ts", "true\n"},
		{fixtures + "/message-loop.ts", "false\ntrue\ntrue\n"},
		{fixtures + "/map.ts", "false\ntrue\n"},
		{"go/tests/oracle/testdata/error_own_keys/detached_has_own_runtime.a", "true\n"},
	} {
		test.Run(filepath.Base(probe.path), func(test *testing.T) {
			test.Parallel()
			path := errorOwnIntrinsicPath(test, probe.path)
			truth := onNode(test, path)
			if why := disagreement(run{stdout: []byte(probe.stdout)}, truth); why != "" {
				test.Fatalf("Node: %s", why)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			for backend, actual := range map[string]run{
				"javascript": onJavaScriptBackend(test, program),
				"native":     released(test, program),
			} {
				if why := disagreement(truth, actual); why != "" {
					test.Errorf("%s: %s, stdout %q, stderr %q", backend, why, actual.stdout, actual.stderr)
				}
			}
		})
	}
}

func TestDetachedErrorOwnIntrinsicStops(test *testing.T) {
	test.Parallel()
	const outsideTable = "an Error's own property isn't represented yet"
	for _, probe := range []struct{ file, stdout, message, prefix string }{
		{"unknown-key.ts", "false\n", outsideTable, ""},
		{"host-syscall.ts", "before\ntrue\n", outsideTable, "before\n"},
		{"system-error-info.ts", "before\ntrue\n", outsideTable, "before\n"},
		{"realpath-syscall.ts", "before\ntrue\n", outsideTable, "before\n"},
		{
			"stack-value.ts",
			"string\n",
			"an Error property Node sets and the native Error lacks isn't read yet (reading 'stack')",
			"",
		},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			directory := "go/tests/oracle/testdata/error_own_intrinsic"
			path := errorOwnIntrinsicPath(test, filepath.Join(directory, probe.file))
			truth := onNode(test, path)
			if why := disagreement(run{stdout: []byte(probe.stdout)}, truth); why != "" {
				test.Fatalf("Node: %s", why)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want := run{
				exitCode: 70,
				stdout:   []byte(probe.prefix),
				stderr:   []byte("adamic: panic: " + probe.message + "\n"),
			}
			for backend, actual := range map[string]run{
				"javascript": onJavaScriptBackend(test, program),
				"native":     released(test, program),
			} {
				if why := disagreement(want, actual); why != "" {
					test.Errorf("%s: %s, stdout %q, stderr %q", backend, why, actual.stdout, actual.stderr)
				}
			}
		})
	}
}

func TestErrorOwnIntrinsicCompileStops(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, message string }{
		{
			"fake-error-own-field.ts",
			"hasOwnProperty on Error (its prototype and non-enumerable own descriptors differ from plain objects)",
		},
		{"166-error-hidden-by-view.ts", "an Error may be hidden by the view"},
		{"noncallable-own-field.ts", "an Error may be hidden by the view"},
		{"callable-incompatible-return.ts", "an Error may be hidden by the view"},
		{"callable-boolean-control.ts", "an Error may be hidden by the view"},
		{"override-field-number.ts", "an Error may be hidden by the view"},
		{"override-method-number.ts", "an Error may be hidden by the view"},
		{"error-options-constructor.ts", "new Error with options"},
		{"error-own-cause.ts", "new Error with options"},
		{"override-union.ts", "an Error may be hidden by the view"},
		{"error-own-aggregate.ts", "new an Identifier"},
		{"error-own-subclass.ts", "a computed class base; name the base class directly"},
		{"private-detached.ts", "an own-property test when the key #secret@1 spells a private slot's native name"},
		{
			"private-direct.ts",
			"hasOwnProperty on Error (its prototype and non-enumerable own descriptors differ from plain objects)",
		},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path := errorOwnIntrinsicPath(
				test,
				filepath.Join("go/tests/oracle/testdata/error_own_intrinsic", probe.file),
			)
			privateKey := probe.file == "private-detached.ts" || probe.file == "private-direct.ts"
			if privateKey {
				if why := disagreement(run{stdout: []byte("false\n")}, onNode(test, path)); why != "" {
					test.Fatalf("Node: %s", why)
				}
			}
			_, loweredError := lowered(test, path)
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) || !strings.Contains(loweredError.Error(), probe.message) ||
				(privateKey && notYet.What != probe.message) {
				test.Fatalf("want NotYet with %q, got %v", probe.message, loweredError)
			}
		})
	}
}

// TestSystemErrorOwnNameOnNode pins the factory's descriptor and the order of its own keys.
func TestSystemErrorOwnNameOnNode(test *testing.T) {
	test.Parallel()
	const script = `
const { rmSync } = require("node:fs");
try {
    rmSync(process.argv[1]);
} catch (error) {
    console.log(Object.getOwnPropertyNames(error).join(","));
    console.log(Object.getOwnPropertyDescriptor(error, "name").enumerable);
}
`
	got, combinedOutputError := exec.Command("node", "-e", script, test.TempDir()).CombinedOutput()
	const want = "stack,code,name,message,info,errno,syscall,path\nfalse\n"
	if combinedOutputError != nil || string(got) != want {
		test.Fatalf(
			"Node SystemError keys and name enumerability: got %q (%v), want %q",
			got,
			combinedOutputError,
			want,
		)
	}
}

// TestSystemErrorJsonStop holds the existing native stop. Treating a factory's
// hidden name as written would hit the enumerable-name guard first.
func TestSystemErrorJsonStop(test *testing.T) {
	test.Parallel()
	const source = `
import { rmSync } from "node:fs";
try { rmSync("."); } catch (error) {
    if (error instanceof Error) console.log(JSON.stringify(error));
}
`
	path := filepath.Join(test.TempDir(), "system-json.ts")
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	want := run{stdout: []byte(
		`{"code":"ERR_FS_EISDIR","info":{"code":"EISDIR","message":"is a directory","path":".","syscall":"rm",` +
			`"errno":21},"errno":21,"syscall":"rm","path":"."}` +
			"\n",
	)}
	if why := disagreement(want, onNode(test, path)); why != "" {
		test.Fatalf("Node: %s", why)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	if why := disagreement(want, onJavaScriptBackend(test, program)); why != "" {
		test.Fatalf("JavaScript: %s", why)
	}
	stop := run{
		exitCode: 70,
		stderr:   []byte("adamic: panic: NotYet: JSON.stringify an Error whose own keys aren't recorded\n"),
	}
	if actual := released(test, program); actual.exitCode != stop.exitCode ||
		string(actual.stdout) != "" || string(actual.stderr) != string(stop.stderr) {
		test.Fatalf("native: got exit %d, stdout %q, stderr %q", actual.exitCode, actual.stdout, actual.stderr)
	}
}
