package oracle

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// installed-layout's error is Node's answer to require("source-map-support") where tsc 6.0.3 is
// installed, which ships no dependencies: its name, code and the first line of its message. The
// data file's rows say native's output in them, TestRuledBackendDivergencesSayTheMeasuredErrors holds
// the rows to them, and TestInstalledLayoutIsNodes measures them on Node.
const (
	inspectorUnavailableName    = "Error"
	inspectorUnavailableCode    = "ERR_INSPECTOR_NOT_AVAILABLE"
	inspectorUnavailableMessage = "Inspector is not available"
	inspectorUnavailableString  = "Error [ERR_INSPECTOR_NOT_AVAILABLE]: Inspector is not available"

	installedLayoutName    = "Error"
	installedLayoutCode    = "MODULE_NOT_FOUND"
	installedLayoutMessage = "Cannot find module 'source-map-support'"
)

// noJavaScriptPlugins is the message native's computed require throws for a path, in Diagnostics'
// words (#redxes2).
func noJavaScriptPlugins(path string) string {
	return "Cannot load JavaScript module '" +
		path +
		"': a native Adamic program can't run JavaScript; run it on Node to load modules at run time"
}

// requireInEsModule is what Node gives the source of a fixture that calls require: it runs every
// program as an ES module (go/tests/oracle/node/node.mjs), where require isn't defined. A catch sees the first
// line, and Node adds the rest to the message as an uncaught one leaves the module.
const requireInEsModule = "ReferenceError: require is not defined"

// backendDivergencesPath is the ruled rows' one home, a data file, since the admission delta
// (go/command/adamic_admission_delta) reads the same rows (#tqm95v6). Only Adamic adds a row.
const backendDivergencesPath = "go/tests/oracle/testdata/backend_divergences.json"

// backendDivergencesJson is that file, compiled into the test binary, so the rows never depend on the
// working directory the binary runs from: stage3's fixture hook builds this package's test binary
// (stage3/build-hook.py) and runs it from the repository root, where a read of repository's "../../.."
// points outside the checkout (Emit's red on #tqm95v6). A missing file fails the build.
//
//go:embed testdata/backend_divergences.json
var backendDivergencesJson []byte

// Only these exact fixtures have ruled differences. Each side remains pinned:
// membership never excuses an arbitrary exit, diagnostic or output change. A row whose node is set
// pins the source on Node too, for fixtures where native and the JavaScript backend agree with each
// other and differ from the source, or where a test holds them apart on purpose (a Weak read native
// frees, #d358hc1), each of the three then pinned whole; a row's {root} is the admission delta's
// checkout, written so for a stop that names its program's file, and no fixture of the oracle's has one; name is the
// ruled row's, which may hold more than one fixture. A row whose format is lower.ModuleFormatCommonJSBundle is built
// only as one bundled image, so its fixture is never among the oracle's, which lower every program as an ES module: the
// installed-layout harness runs it (TestInstalledLayoutPathDivergences), with each leg's lib directory made <lib>.
// The rows are read once, as the package loads: a list that can't be read panics there, failing every
// test in the package rather than comparing against no rows.
var ruledBackendDivergences = func() []ruledBackendDivergence {
	rows, parseRuledBackendDivergencesError := parseRuledBackendDivergences(
		backendDivergencesPath,
		backendDivergencesJson,
	)
	if parseRuledBackendDivergencesError != nil {
		panic(parseRuledBackendDivergencesError)
	}
	return rows
}()

type ruledBackendDivergence struct {
	fixture    string
	name       string
	ruling     string
	reason     string
	format     lower.ModuleFormat
	node       *run
	native     run
	javascript run
}

// backendDivergenceOutcome is one side of a row as the data file says it, its literal bytes.
type backendDivergenceOutcome struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}

func (outcome backendDivergenceOutcome) run() run {
	return run{stdout: []byte(outcome.Stdout), stderr: []byte(outcome.Stderr), exitCode: outcome.ExitCode}
}

// readRuledBackendDivergences reads the rows of the file at path (parseRuledBackendDivergences).
func readRuledBackendDivergences(path string) ([]ruledBackendDivergence, error) {
	data, readError := os.ReadFile(path)
	if readError != nil {
		return nil, readError
	}
	return parseRuledBackendDivergences(path, data)
}

// parseRuledBackendDivergences reads the rows in the file's order. A row with no fixture, no ruling or no
// reason is refused, as is a format no build declares and a field the rows don't have.
func parseRuledBackendDivergences(path string, data []byte) ([]ruledBackendDivergence, error) {
	var list struct {
		Comment     string `json:"_comment"`
		Divergences []struct {
			Fixture    string                    `json:"fixture"`
			Name       string                    `json:"name"`
			Ruling     string                    `json:"ruling"`
			Reason     string                    `json:"reason"`
			Format     lower.ModuleFormat        `json:"format"`
			Node       *backendDivergenceOutcome `json:"node"`
			Native     backendDivergenceOutcome  `json:"native"`
			JavaScript backendDivergenceOutcome  `json:"javascript"`
		} `json:"divergences"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&list); decodeError != nil {
		return nil, fmt.Errorf("%s: %w", path, decodeError)
	}
	if !strings.Contains(list.Comment, "Adding a row is a ruling") ||
		!strings.Contains(list.Comment, "@system_adamic") {
		return nil, fmt.Errorf("%s needs its ruling header", path)
	}
	var rows []ruledBackendDivergence
	for index, row := range list.Divergences {
		if row.Fixture == "" || strings.TrimSpace(row.Ruling) == "" || row.Reason == "" {
			return nil, fmt.Errorf("%s: row %d needs its fixture, its ruling and its reason", path, index+1)
		}
		if row.Format != lower.ModuleFormatEcmaScript && row.Format != lower.ModuleFormatCommonJsBundle {
			return nil, fmt.Errorf("%s: row %d declares format %q, which no build declares", path, index+1, row.Format)
		}
		divergence := ruledBackendDivergence{
			fixture:    row.Fixture,
			name:       row.Name,
			ruling:     row.Ruling,
			reason:     row.Reason,
			format:     row.Format,
			native:     row.Native.run(),
			javascript: row.JavaScript.run(),
		}
		if row.Node != nil {
			node := row.Node.run()
			divergence.node = &node
		}
		rows = append(rows, divergence)
	}
	return rows, nil
}

// The two divergences' reasons, each shared by its fixtures' rows, which the data file must say.
const (
	installedLayoutReason     = "require(\"source-map-support\") throws Node's MODULE_NOT_FOUND where tsc 6.0.3 is installed, which ships no dependencies; native gives its name, code and the first line of its message. The Require stack tail and requireStack are the requiring module's own path, which has no reproducible native answer yet, and tsc's catch ignores the error, so tsc observes nothing. The source on Node, an ES module, has no require."
	noJavaScriptPluginsReason = "A computed require evaluates its path and throws an Error naming it. Stock Node loads the plugin; native can't run JavaScript. The source on Node, an ES module, has no require."
)

// backendDisagreement applies a named ruling or the ordinary byte-exact comparison.
// Every unlisted inserted check must agree on both sides.
func backendDisagreement(fixture string, javascript, native run) string {
	for _, entry := range ruledBackendDivergences {
		if entry.fixture != fixture {
			continue
		}
		if difference := disagreement(entry.native, native); difference != "" {
			return fmt.Sprintf("ruled native outcome: %s (%s)", difference, entry.ruling)
		}
		if difference := disagreement(entry.javascript, javascript); difference != "" {
			return fmt.Sprintf("ruled JavaScript outcome: %s (%s)", difference, entry.ruling)
		}
		return ""
	}
	return disagreement(javascript, native)
}

// sourceDisagreement holds a backend's run (native, or the JavaScript backend's when javascript is
// set) to the source on Node: byte for byte, or for a ruled fixture that pins Node's side, each to
// its own pinned outcome, so neither can change unseen.
func sourceDisagreement(fixture string, source, actual run, javascript bool) string {
	for _, entry := range ruledBackendDivergences {
		if entry.fixture != fixture || entry.node == nil {
			continue
		}
		if difference := disagreement(*entry.node, source); difference != "" {
			return fmt.Sprintf("ruled Node outcome: %s (%s)", difference, entry.ruling)
		}
		pinned, side := entry.native, "native"
		if javascript {
			pinned, side = entry.javascript, "JavaScript"
		}
		if difference := disagreement(pinned, actual); difference != "" {
			return fmt.Sprintf("ruled %s outcome: %s (%s)", side, difference, entry.ruling)
		}
		return ""
	}
	return disagreement(source, actual)
}

// ruledNativeOutcome is a ruled fixture's native outcome, the witness for its wasm32 build, which is native too.
func ruledNativeOutcome(fixture string) (run, bool) {
	for _, entry := range ruledBackendDivergences {
		if entry.fixture == fixture {
			return entry.native, true
		}
	}
	return run{}, false
}

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/d96d304_try_stack.a",
		"go/tests/oracle/testdata/backend_stop_catches.a",
		"go/tests/oracle/testdata/node_inspector_unavailable.a",
		"go/tests/oracle/testdata/node_inspector_unavailable_uncaught.a",
		"go/tests/oracle/testdata/node_commonjs_require_missing.a",
		"go/tests/oracle/testdata/node_commonjs_require_missing_uncaught.a",
		"go/tests/oracle/testdata/node_commonjs_require_computed.a",
		"go/tests/oracle/testdata/node_commonjs_require_computed_uncaught.a",
		"go/tests/oracle/testdata/node_commonjs_require_missing_cast.a",
		"go/tests/oracle/testdata/node_commonjs_require_computed_return.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, path == "go/tests/oracle/testdata/d96d304_try_stack.a"})
	}
}

// The data file holds expanded literals, so this holds them to the constants Node was measured against
// (TestInstalledLayoutIsNodes, the inspector measurement): each family's rows give its reason where the
// family shares one, both backends' outcomes say one of its measured errors, and Node's says require
// isn't defined in its ES module. A remeasured error can't leave a row saying the old one.
func TestRuledBackendDivergencesSayTheMeasuredErrors(test *testing.T) {
	test.Parallel()
	families := map[string]struct {
		reason string
		says   []string
	}{
		"installed-layout": {installedLayoutReason, []string{
			installedLayoutName + " " + installedLayoutCode + " " + installedLayoutMessage + "\n",
			"adamic: panic: " + installedLayoutName + ": " + installedLayoutMessage + "\n",
		}},
		"no-javascript-plugins": {
			noJavaScriptPluginsReason,
			[]string{noJavaScriptPlugins("./plugin-1.js"), noJavaScriptPlugins("./plugin.js")},
		},
		"node-without-inspector": {"", []string{inspectorUnavailableString + "\n"}},
	}
	rows := map[string]int{}
	for _, row := range ruledBackendDivergences {
		if row.fixture == "go/tests/oracle/testdata/node_inspector_doomed.a" {
			native := run{stdout: []byte(inspectorUnavailableCode + "\n")}
			node := run{stdout: []byte("none\n")}
			if row.name != "node-without-inspector" ||
				row.node == nil ||
				disagreement(node, *row.node) != "" ||
				disagreement(native, row.native) != "" ||
				disagreement(native, row.javascript) != "" {
				test.Errorf("doomed inspector row differs from its measured code-only outcomes")
			}
			continue
		}
		family, named := families[row.name]
		if !named {
			continue
		}
		rows[row.name]++
		if family.reason != "" && row.reason != family.reason {
			test.Errorf("%s: the reason isn't %s's", row.fixture, row.name)
		}
		for side, outcome := range map[string]run{"native": row.native, "JavaScript": row.javascript} {
			said := false
			for _, measured := range family.says {
				said = said || strings.Contains(string(outcome.stdout)+string(outcome.stderr), measured)
			}
			if !said {
				test.Errorf(
					"%s: the %s outcome says none of %s's measured errors %q",
					row.fixture,
					side,
					row.name,
					family.says,
				)
			}
		}
		if row.node == nil || !strings.Contains(
			string(row.node.stdout)+string(row.node.stderr),
			strings.TrimPrefix(requireInEsModule, "ReferenceError: "),
		) {
			test.Errorf("%s: Node's outcome doesn't say %q", row.fixture, requireInEsModule)
		}
	}
	for name := range families {
		if rows[name] == 0 {
			test.Errorf("no row is %s", name)
		}
	}
}

// The loader refuses a row whose ruling is empty or only spaces, and reads one that names its ruling.
// Mutant: readRuledBackendDivergences without its ruling check reads both.
func TestRuledBackendDivergencesRefuseAnEmptyRuling(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "divergences.json")
	read := func(ruling string) error {
		test.Helper()
		row := fmt.Sprintf(
			`{"fixture": "go/tests/oracle/testdata/d96d304_try_stack.a", "ruling": %q, "reason": "a reason", "native": {"stdout": "", "stderr": "", "exit_code": 70}, "javascript": {"stdout": "", "stderr": "", "exit_code": 70}}`,
			ruling,
		)
		if writeError := os.WriteFile(
			path,
			[]byte(`{"_comment": "Adding a row is a ruling routed to @system_adamic", "divergences": [`+row+`]}`),
			0o600,
		); writeError != nil {
			test.Fatal(writeError)
		}
		_, readRuledBackendDivergencesError := readRuledBackendDivergences(path)
		return readRuledBackendDivergencesError
	}
	if readError := read("@system_adamic, task #z1vjxxd, chain step 24"); readError != nil {
		test.Fatal("a ruled row refused:", readError)
	}
	for _, ruling := range []string{"", "   "} {
		if read(ruling) == nil {
			test.Errorf("a row whose ruling is %q read", ruling)
		}
	}
}

// The rows load wherever the test binary runs: this test reruns its own binary from an empty working
// directory, as stage3's fixture hook runs it from the repository root, and a cheap test must pass there
// (Emit's red on #tqm95v6). Mutant: read the rows from filepath.Join(repository, backendDivergencesPath)
// again, and the rerun panics as the package loads. The embedded bytes are the file's, so the delta,
// which reads the file by path, reads the same rows.
func TestRuledBackendDivergencesLoadFromAnyWorkingDirectory(test *testing.T) {
	test.Parallel()
	file, readError := os.ReadFile(filepath.Join(repository, backendDivergencesPath))
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(file, backendDivergencesJson) {
		test.Fatalf("the embedded rows aren't %s's bytes", backendDivergencesPath)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestRuledBackendDivergencesRefuseAnEmptyRuling$", "-test.count=1")
	command.Dir = test.TempDir()
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("the test binary from another working directory: %v\n%s", combinedOutputError, output)
	}
}

// The loader reads a row declared one bundled image and refuses a format no build declares, which would otherwise
// leave its fixture among neither the oracle's nor the installed-layout harness's. Mutant: readRuledBackendDivergences
// without its format check reads "CommonJS".
func TestRuledBackendDivergencesRefuseAnUnknownFormat(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "divergences.json")
	read := func(format string) ([]ruledBackendDivergence, error) {
		test.Helper()
		row := fmt.Sprintf(
			`{"fixture": "go/tests/oracle/testdata/installed_layout/filename.ts", "ruling": "@system_adamic, task #redxes2", "reason": "a reason", "format": %q, "native": {"stdout": "", "stderr": "", "exit_code": 0}, "javascript": {"stdout": "", "stderr": "", "exit_code": 0}}`,
			format,
		)
		if writeError := os.WriteFile(
			path,
			[]byte(`{"_comment": "Adding a row is a ruling routed to @system_adamic", "divergences": [`+row+`]}`),
			0o600,
		); writeError != nil {
			test.Fatal(writeError)
		}
		return readRuledBackendDivergences(path)
	}
	rows, readError := read(string(lower.ModuleFormatCommonJsBundle))
	if readError != nil || len(rows) != 1 || rows[0].format != lower.ModuleFormatCommonJsBundle {
		test.Fatalf("a bundled row read as %+v, %v", rows, readError)
	}
	if _, readError := read("CommonJS"); readError == nil {
		test.Error("a row declaring format CommonJS read")
	}
}
