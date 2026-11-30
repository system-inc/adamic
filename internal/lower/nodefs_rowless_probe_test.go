package lower

// A probe, never for main (#wavembw, wall 10 head 2's rowless-call measure, J-b15tndj): nodeFSDirectoryClosureABI
// judges a function-value call ClosureTargets leaves Unknown by its key's FunctionTypeTargets row, and a call keyed
// by a generic parameter's instantiated type has no row. Each program holds node:fs's realpathSync (or .native) as
// a value, passes it into a generic function whose parameter type names its type parameter, and calls it there in
// a shape the guard refuses; each control does the same through a non-generic parameter. Each row prints one ROW
// line: where lowering stops or LOWERS, then what Node, native and the JavaScript backend print.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/toolchain"
)

// nodeFSRowlessEntries are the roads realpathSync enters the program by: the import that names it and the
// expression that reads it as a value.
var nodeFSRowlessEntries = []struct{ name, imports, value string }{
	{"plain", "import { realpathSync } from 'node:fs';", "realpathSync"},
	{"native", "import { realpathSync } from 'node:fs';", "realpathSync.native"},
	{"namespace", "import * as fs from 'node:fs';", "fs.realpathSync"},
	{"element", "import * as fs from 'node:fs';", "fs['realpathSync']"},
	{"destructured", "import * as fs from 'node:fs';\nconst { realpathSync: resolve } = fs;", "resolve"},
}

// nodeFSRowlessShapes are the calls the guard refuses, each written once through a generic parameter and once
// through a plain one. %s is the value.
var nodeFSRowlessShapes = []struct{ name, generic, plain string }{
	{"two arguments",
		"type Two<T> = (path: string, extra?: T) => string;\nfunction callTwo<T>(f: Two<T>, extra: T): string {\n\treturn f('.', extra);\n}\nconsole.log(callTwo<'hex'>(%s, 'hex'));\n",
		"function callTwo(f: (path: string, extra?: 'hex') => string, extra: 'hex'): string {\n\treturn f('.', extra);\n}\nconsole.log(callTwo(%s, 'hex'));\n"},
	{"spread",
		"type Spread<T> = (path: string, ...rest: T[]) => string;\nfunction callSpread<T>(f: Spread<T>, rest: T[]): string {\n\treturn f('.', ...rest);\n}\nconsole.log(callSpread<'hex'>(%s, ['hex']));\n",
		"function callSpread(f: (path: string, ...rest: 'hex'[]) => string, rest: 'hex'[]): string {\n\treturn f('.', ...rest);\n}\nconsole.log(callSpread(%s, ['hex']));\n"},
	{"non-string result",
		"type Shown<T> = (path: string) => T;\nfunction callShown<T>(f: Shown<T>): T {\n\treturn f('.');\n}\nconst shown = callShown<string | number>(%s);\nconsole.log(typeof shown, String(shown));\n",
		"function callShown(f: (path: string) => string | number): string | number {\n\treturn f('.');\n}\nconst shown = callShown(%s);\nconsole.log(typeof shown, String(shown));\n"},
}

func TestNodeFSRowlessProbe(t *testing.T) {
	t.Parallel()
	type row struct{ name, source string }
	rows := []row{}
	for _, entry := range nodeFSRowlessEntries {
		for _, shape := range nodeFSRowlessShapes {
			rows = append(rows, row{entry.name + ", " + shape.name + ", generic", entry.imports + "\n" + fmt.Sprintf(shape.generic, entry.value)})
			rows = append(rows, row{entry.name + ", " + shape.name + ", control", entry.imports + "\n" + fmt.Sprintf(shape.plain, entry.value)})
		}
	}
	// No host at all through the same generic roads: a user closure, which the fix must not refuse.
	for _, shape := range nodeFSRowlessShapes {
		rows = append(rows, row{"no host, " + shape.name + ", generic", "const own = (path: string, ...rest: unknown[]): string => `${path}:${rest.length}`;\n" + fmt.Sprintf(shape.generic, "own")})
	}
	for _, one := range rows {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			fmt.Println(nodeFSRowlessRow(t, one.name, one.source))
		})
	}
}

// nodeFSRowlessRow lowers source as main.ts and, if it lowers, runs Node, native and the JavaScript backend on it.
func nodeFSRowlessRow(t *testing.T, name, source string) string {
	path := writeAgreementSource(t, "main.ts", source)
	node := nodeFSRowlessRun(nodeFSRowlessNode(t, path))
	checked, err := load.Load([]string{path})
	if err != nil {
		return fmt.Sprintf("ROW %q LOAD %q node=%s", name, nodeFSRowlessLine(err.Error()), node.line)
	}
	program, err := Lower(context.Background(), checked)
	if err != nil {
		return fmt.Sprintf("ROW %q STOP %q node=%s", name, nodeFSRowlessLine(err.Error()), node.line)
	}
	hosts := map[string]int{}
	for _, function := range program.Functions {
		if function.Name == "node_realpath" || strings.HasPrefix(function.Source.Role, "host_realpath") {
			hosts[function.Name+"/"+function.Source.Role]++
		}
	}
	generated := filepath.Join(t.TempDir(), "generated.mjs")
	if err := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); err != nil {
		t.Fatal(err)
	}
	js := nodeFSRowlessRun(nodeFSRowlessNode(t, generated))
	binary := filepath.Join(t.TempDir(), "native")
	nativeOutput := nodeFSRowlessObservation{code: -1}
	if err := native.Build(native.C(program), binary, native_runtime.Options{}); err != nil {
		nativeOutput.line = fmt.Sprintf("BUILD %q", nodeFSRowlessLine(err.Error()))
	} else {
		nativeOutput = nodeFSRowlessRun(exec.Command(binary))
	}
	// Stdout and the exit are what's compared: an error's words differ between runtimes, and its path with them.
	verdict := "AGREE"
	if nativeOutput.stdout != node.stdout || nativeOutput.code != node.code || js.stdout != node.stdout || js.code != node.code {
		verdict = "DISAGREE"
	}
	return fmt.Sprintf("ROW %q LOWERS %s hosts=%v node=%s native=%s js=%s", name, verdict, hosts, node.line, nativeOutput.line, js.line)
}

// nodeFSRowlessNode is Node running path through the oracle's runner, as runAgreementNode runs it: the node
// toolchain.Path finds, under toolchain's environment.
func nodeFSRowlessNode(t *testing.T, path string) *exec.Cmd {
	runner, err := filepath.Abs("../../oracle/node.mjs")
	if err != nil {
		t.Fatal(err)
	}
	found, err := toolchain.Path("node")
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(found, "--disable-warning=ExperimentalWarning", runner, path)
	command.Env = toolchain.Env()
	return command
}

// nodeFSRowlessObservation is a run's stdout and exit, and the line a row prints of it.
type nodeFSRowlessObservation struct {
	stdout string
	code   int
	line   string
}

// nodeFSRowlessRun runs command, bounded at 30 seconds by its context.
func nodeFSRowlessRun(command *exec.Cmd) nodeFSRowlessObservation {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	bounded := exec.CommandContext(ctx, command.Path, command.Args[1:]...)
	bounded.Env = command.Env
	var stdout, stderr bytes.Buffer
	bounded.Stdout, bounded.Stderr = &stdout, &stderr
	err := bounded.Run()
	if ctx.Err() != nil {
		return nodeFSRowlessObservation{code: -1, line: "TIMEOUT"}
	}
	code := 0
	if err != nil {
		failure, ok := err.(*exec.ExitError)
		if !ok {
			return nodeFSRowlessObservation{code: -1, line: fmt.Sprintf("RUN %q", err.Error())}
		}
		code = failure.ExitCode()
	}
	return nodeFSRowlessObservation{stdout: stdout.String(), code: code, line: fmt.Sprintf("{exit %d out %q err %q}", code, nodeFSRowlessLine(stdout.String()), nodeFSRowlessLine(stderr.String()))}
}

// nodeFSRowlessLine is text on one line, cut to 300 bytes.
func nodeFSRowlessLine(text string) string {
	text = strings.ReplaceAll(strings.TrimSpace(text), "\n", " | ")
	if len(text) > 300 {
		return text[:300] + "..."
	}
	return text
}
