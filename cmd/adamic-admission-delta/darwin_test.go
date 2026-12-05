package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const platformCompileScript = "#!/bin/sh\necho 'platform unavailable' >&2\nexit 5\n"
const platformBuildScript = `#!/bin/sh
case "$1" in
admission-lower) exit 0;;
js) echo "console.log('JS observed');";;
build) echo 'native platform unavailable' >&2; exit 5;;
esac
`

func platformWrite(test *testing.T, dir, path, text string) {
	test.Helper()
	name := filepath.Join(dir, path)
	if createDirectoryError := os.MkdirAll(filepath.Dir(name), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := os.WriteFile(name, []byte(text), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
}
func platformCommit(test *testing.T, dir string) string {
	test.Helper()
	if _, gitError := git(dir, "add", "."); gitError != nil {
		test.Fatal(gitError)
	}
	if _, gitError := git(dir, "commit", "-qm", "platform fixture"); gitError != nil {
		test.Fatal(gitError)
	}
	sha, gitError := git(dir, "rev-parse", "HEAD")
	if gitError != nil {
		test.Fatal(gitError)
	}
	return sha
}
func platformRun(
	test *testing.T,
	dir, base, head, baseCompiler, headCompiler, corpusDirectory string,
) (report, observation) {
	test.Helper()
	listing, gitError := git(dir, "ls-tree", "-r", "--name-only", head, "--", corpusDirectory)
	if gitError != nil {
		test.Fatal(gitError)
	}
	listed := corpusEntry(listing)
	for index := range listed.Programs {
		blob, gitError := git(dir, "rev-parse", head+":"+listed.Programs[index].Path)
		if gitError != nil {
			test.Fatal(gitError)
		}
		listed.Programs[index].Blob = blob
	}
	data, encodeError := json.Marshal(manifest{Sha: head, Corpora: []corpus{listed}})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	manifestPath := filepath.Join(test.TempDir(), "manifest.json")
	if writeError := os.WriteFile(manifestPath, data, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	observation := invokeCommand(
		test,
		dir,
		"--base",
		base,
		"--head",
		head,
		"--base-binary",
		baseCompiler,
		"--head-binary",
		headCompiler,
		"--manifest",
		manifestPath,
		"--json",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
	}
	return report, observation
}
func requireDarwin(test *testing.T, report report, observation observation, path string) {
	test.Helper()
	if observation.Exit != 0 ||
		report.Verdict != "pass" ||
		report.Void ||
		report.DarwinCount != 1 ||
		len(report.DarwinPaths) != 1 ||
		report.DarwinPaths[0] != path ||
		report.Admitted != 0 ||
		report.NodeAgreements != 0 ||
		len(report.Programs) != 1 {
		test.Fatalf("darwin row judged: exit %d %+v %s", observation.Exit, report, observation.Stderr)
	}
	program := report.Programs[0]
	if program.Class != "darwin" ||
		program.Agree != nil ||
		program.VoidReason != "darwin: unjudged here; judged by the darwin witnesses" {
		test.Fatalf("row is not wholly unjudged: %+v", program)
	}
	if !strings.Contains(observation.Stderr, "darwin: 1 (unjudged here; judged by the darwin witnesses)\n") {
		test.Fatal("missing counted class", observation.Stderr)
	}
}

// Each subtest fails with its parser case removed. Comments, strings and dirty
// working files cannot supply the first key. Local module cycles stay bounded.
func TestDarwinImportForms(test *testing.T) {
	test.Parallel()
	for _, form := range []struct{ name, source string }{
		{"import", "import {View} from 'apple/appkit/view';"},
		{"import_type", "import type {View} from 'apple/appkit/view';"},
		{"export_from", "export {View} from 'apple/appkit/view';"},
		{"side_effect", "import 'apple/appkit/view';"},
		{"dynamic", "void import('apple/appkit/view');"},
		{"import_type_expression", "type View = import('apple/appkit/view').View;"},
		{"import_equals", "import View = require('apple/appkit/view');"},
		{"syntax_after_import", "import 'apple/appkit/view'; const broken = ;"},
		{"local_module", "import './bridge.js';"},
	} {
		test.Run(form.name, func(test *testing.T) {
			test.Parallel()
			dir, base, refusing, headCompiler := commandFixture(test)
			platformWrite(test, dir, "corpus/input.a", form.source+"\nconsole.log('42');\n")
			if form.name == "local_module" {
				platformWrite(test, dir, "corpus/bridge.ts", "export * from './nested';\n")
				platformWrite(
					test,
					dir,
					"corpus/nested/index.ts",
					"import '../bridge'; import type {View} from 'apple/appkit/view';\n",
				)
			}
			head := platformCommit(test, dir)
			// The command must read head, not this edit in the invoking tree.
			platformWrite(test, dir, "corpus/input.a", "console.log('dirty');\n")
			writeExecutable(test, headCompiler, platformCompileScript)
			report, observation := platformRun(test, dir, base, head, refusing, headCompiler, "corpus")
			requireDarwin(test, report, observation, "corpus/input.a")
			if report.Programs[0].Head.Exit != 5 || report.Programs[0].Node != nil || report.Programs[0].Sampled {
				test.Fatal("compile-stop observations changed", report.Programs[0])
			}
		})
	}
}

func TestPlatformStopWithoutApple(test *testing.T) {
	test.Parallel()
	for _, phase := range []struct{ name, script string }{
		{"compile", platformCompileScript},
		{"native", platformBuildScript},
	} {
		test.Run(phase.name, func(test *testing.T) {
			test.Parallel()
			dir, sha, base, head := commandFixture(test)
			writeExecutable(test, head, phase.script)
			report, observation := platformRun(test, dir, sha, sha, base, head, "corpus")
			if observation.Exit != 1 ||
				report.Verdict != "fail" ||
				report.Void ||
				report.DarwinCount != 0 ||
				report.Programs[0].Class != "platform-stop-without-apple" {
				test.Fatalf("unkeyed platform stop hidden: %+v %s", report, observation.Stderr)
			}
		})
	}
}

func TestDarwinRejectsImportLookalikes(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"// import 'apple/appkit/view';\nconsole.log('42');",
		"const broken = ; // import 'apple/view';",
		"const text = `import('apple/appkit/view')`;",
		"void import('apple/' + 'view');",
		"object.import('apple/view');",
		"import 'pineapple/view';",
	} {
		dir, base, refusing, headCompiler := commandFixture(test)
		platformWrite(test, dir, "corpus/input.a", source)
		platformWrite(test, dir, "corpus/unused.ts", "import 'apple/view';")
		head := platformCommit(test, dir)
		writeExecutable(test, headCompiler, platformCompileScript)
		report, observation := platformRun(test, dir, base, head, refusing, headCompiler, "corpus")
		if observation.Exit != 1 || report.Programs[0].Class != "platform-stop-without-apple" {
			test.Fatalf("non-import gave first key: %q %+v", source, report)
		}
	}
}

func TestMovedIntoDarwin(test *testing.T) {
	test.Parallel()
	dir, _, baseCompiler, headCompiler := commandFixture(test)
	platformWrite(test, dir, "corpus/input.a", "import './bridge'; console.log('42');")
	platformWrite(test, dir, "corpus/bridge.ts", "import 'apple/view';")
	base := platformCommit(test, dir)
	platformWrite(test, dir, "corpus/input.a", "import './bridge'; console.log('42 changed');")
	head := platformCommit(test, dir)
	// A head-only or working-tree read of the base dependency would miss the key.
	platformWrite(test, dir, "corpus/bridge.ts", "export {};")
	writeExecutable(test, baseCompiler, "#!/bin/sh\nexit 0\n")
	writeExecutable(test, headCompiler, platformCompileScript)
	report, observation := platformRun(test, dir, base, head, baseCompiler, headCompiler, "corpus")
	if observation.Exit != 1 ||
		report.Verdict != "fail" ||
		report.Void ||
		report.DarwinCount != 0 ||
		report.Programs[0].Class != "moved-into-darwin" {
		test.Fatalf("existing program moved into exemption: %+v %s", report, observation.Stderr)
	}
}

func TestNewFileEntersDarwin(test *testing.T) {
	test.Parallel()
	dir, base, refusing, headCompiler := commandFixture(test)
	platformWrite(test, dir, "programs/new.a", "import 'apple/view';")
	head := platformCommit(test, dir)
	writeExecutable(test, headCompiler, platformCompileScript)
	report, observation := platformRun(test, dir, base, head, refusing, headCompiler, "programs")
	requireDarwin(test, report, observation, "programs/new.a")
}

// views.a's road: lowering succeeds; native supplies the typed stop. Node and
// JavaScript deliberately differ, and stay recorded without becoming a verdict.
func TestDarwinNativeStopKeepsObservations(test *testing.T) {
	test.Parallel()
	dir, base, refusing, headCompiler := commandFixture(test)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/swiftui/native'; console.log('42');")
	head := platformCommit(test, dir)
	writeExecutable(test, headCompiler, platformBuildScript)
	report, observation := platformRun(test, dir, base, head, refusing, headCompiler, "corpus")
	requireDarwin(test, report, observation, "corpus/input.a")
	program := report.Programs[0]
	if program.Head.Exit != 0 ||
		program.Node == nil ||
		program.Node.Stdout != "42\n" ||
		program.JavaScriptCompile == nil ||
		program.JavaScript == nil ||
		program.JavaScript.Stdout != "changed\n" ||
		program.NativeCompile == nil ||
		program.NativeCompile.Exit != 5 ||
		program.NativeCompile.Stderr != "native platform unavailable\n" ||
		program.Native == nil ||
		!program.Sampled ||
		program.BaseNativeCompile != nil {
		test.Fatalf("lost native-stop observations: %+v", program)
	}
}

func TestLeavingDarwinIsJudged(test *testing.T) {
	test.Parallel()
	dir, _, baseCompiler, headCompiler := commandFixture(test)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42');")
	base := platformCommit(test, dir)
	platformWrite(test, dir, "corpus/input.a", "console.log('42');")
	head := platformCommit(test, dir)
	writeExecutable(test, baseCompiler, platformCompileScript)
	// commandFixture's head prints 41 natively, so leaving darwin must fail.
	report, observation := platformRun(test, dir, base, head, baseCompiler, headCompiler, "corpus")
	if observation.Exit != 1 ||
		report.DarwinCount != 0 ||
		report.Programs[0].Class != "newly-accepted" ||
		report.Programs[0].Agree == nil ||
		*report.Programs[0].Agree {
		test.Fatalf("leaving darwin escaped judgment: %+v %s", report, observation.Stderr)
	}
}

func corpusEntry(listing string) corpus {
	corpus := corpus{Name: "fixtures", Programs: []program{}}
	for _, path := range strings.Split(listing, "\n") {
		if strings.HasSuffix(path, ".a") {
			corpus.Programs = append(corpus.Programs, program{Path: path})
		}
	}
	return corpus
}

func TestMovedIntoDarwinNative(test *testing.T) {
	test.Parallel()
	dir, _, baseCompiler, headCompiler := commandFixture(test)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42');")
	base := platformCommit(test, dir)
	writeExecutable(test, baseCompiler, "#!/bin/sh\nexit 0\n")
	writeExecutable(test, headCompiler, platformBuildScript)
	report, observation := platformRun(test, dir, base, base, baseCompiler, headCompiler, "corpus")
	if observation.Exit != 1 ||
		report.Programs[0].Class != "moved-into-darwin" ||
		report.Programs[0].NativeCompile == nil ||
		report.Programs[0].NativeCompile.Exit != 5 ||
		report.Programs[0].BaseNativeCompile == nil ||
		report.Programs[0].BaseNativeCompile.Exit != 0 {
		test.Fatalf("native stop escaped selection: %+v %s", report, observation.Stderr)
	}
}

func TestDarwinWholeRowIgnoresBaseError(test *testing.T) {
	test.Parallel()
	dir, base, baseCompiler, headCompiler := commandFixture(test)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42');")
	head := platformCommit(test, dir)
	writeExecutable(test, baseCompiler, "#!/bin/sh\necho 'unrecognized compiler failure' >&2\nexit 1\n")
	writeExecutable(test, headCompiler, platformBuildScript)
	report, observation := platformRun(test, dir, base, head, baseCompiler, headCompiler, "corpus")
	requireDarwin(test, report, observation, "corpus/input.a")
	if report.Programs[0].Base.Stderr != "unrecognized compiler failure\n" {
		test.Fatal("base observation erased")
	}
}

func TestDarwinDoesNotHideSiblingFailure(test *testing.T) {
	test.Parallel()
	dir, base, baseCompiler, headCompiler := commandFixture(test)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42');")
	platformWrite(test, dir, "corpus/bad.a", "console.log('42');")
	head := platformCommit(test, dir)
	writeExecutable(
		test,
		headCompiler,
		"#!/bin/sh\ncase \"$2\" in *bad.a) echo 'unrecognized compiler failure' >&2; exit 1;; esac\nexit 5\n",
	)
	report, observation := platformRun(test, dir, base, head, baseCompiler, headCompiler, "corpus")
	if observation.Exit != 1 || report.Verdict != "fail" || report.DarwinCount != 1 || report.Void {
		test.Fatalf("darwin hid a sibling: %+v %s", report, observation.Stderr)
	}
}

func TestAppleImportWithoutPlatformStopIsJudged(test *testing.T) {
	test.Parallel()
	dir, base, baseCompiler, headCompiler := commandFixture(test)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42');")
	head := platformCommit(test, dir)
	report, observation := platformRun(test, dir, base, head, baseCompiler, headCompiler, "corpus")
	if observation.Exit != 1 ||
		report.DarwinCount != 0 ||
		report.Programs[0].Class != "newly-accepted" ||
		report.Programs[0].Agree == nil ||
		*report.Programs[0].Agree {
		test.Fatalf("import alone hid a mismatch: %+v %s", report, observation.Stderr)
	}
}

func TestDarwinDoesNotJudgeOldStopAtItsPath(test *testing.T) {
	test.Parallel()
	dir, _, baseCompiler, headCompiler := commandFixture(test)
	source, _, list := runtimeNotYetFixture(test)
	platformWrite(test, dir, "corpus/input.a", string(source))
	writeRuntimeNotYetList(test, filepath.Join(dir, "cloud/admission-corpus/runtime-notyet-stops.json"), list)
	base := platformCommit(test, dir)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42');")
	head := platformCommit(test, dir)
	writeExecutable(test, headCompiler, platformCompileScript)
	report, observation := platformRun(test, dir, base, head, baseCompiler, headCompiler, "corpus")
	requireDarwin(test, report, observation, "corpus/input.a")
	if len(report.StaleRuntimeStops) != 0 {
		test.Fatal("judged an old stop at an unjudged row", report.StaleRuntimeStops)
	}
}

func TestDarwinRelativeResolution(test *testing.T) {
	test.Parallel()
	for _, tc := range []struct {
		name, specifier string
		files           map[string]string
		apple           bool
	}{
		{"extensionless_a", "./bridge", map[string]string{"corpus/bridge.a": "import 'apple/view';"}, false},
		{"explicit_a", "./bridge.a", map[string]string{"corpus/bridge.a": "import 'apple/view';"}, true},
		{
			"real_ts_twin",
			"./bridge.a",
			map[string]string{"corpus/bridge.a": "import 'apple/view';", "corpus/bridge.a.ts": "export {};"},
			false,
		},
		{"directory_index_a", "./bridge", map[string]string{"corpus/bridge/index.a": "import 'apple/view';"}, false},
		{"jsx_substitution", "./bridge.jsx", map[string]string{"corpus/bridge.tsx": "import 'apple/view';"}, true},
	} {
		test.Run(tc.name, func(test *testing.T) {
			test.Parallel()
			dir, base, baseCompiler, headCompiler := commandFixture(test)
			platformWrite(test, dir, "corpus/input.a", "import '"+tc.specifier+"'; console.log('42');")
			for path, source := range tc.files {
				platformWrite(test, dir, path, source)
			}
			head := platformCommit(test, dir)
			writeExecutable(
				test,
				headCompiler,
				"#!/bin/sh\ncase \"$2\" in corpus/input.a) exit 5;; *) echo 'error TS2307: fixture module' >&2; exit 1;; esac\n",
			)
			report, observation := platformRun(test, dir, base, head, baseCompiler, headCompiler, "corpus")
			found := false
			for _, program := range report.Programs {
				if program.Path == "corpus/input.a" {
					found = true
					want := "platform-stop-without-apple"
					if tc.apple {
						want = "darwin"
					}
					if program.Class != want || program.AppleImport != tc.apple {
						test.Fatalf("relative source key: %+v, want %s", program, want)
					}
				}
			}
			if !found || (tc.apple && observation.Exit != 0) || (!tc.apple && observation.Exit != 1) {
				test.Fatalf("relative run: %+v %s", report, observation.Stderr)
			}
		})
	}
}

// An edited witness that already platform-stopped at base has not moved into
// darwin. The test fails with the fix removed.
func TestAlreadyDarwinAtBaseCompile(test *testing.T) {
	test.Parallel()
	dir, _, baseCompiler, headCompiler := commandFixture(test)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42');")
	base := platformCommit(test, dir)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42 changed');")
	head := platformCommit(test, dir)
	writeExecutable(test, baseCompiler, platformCompileScript)
	writeExecutable(test, headCompiler, platformCompileScript)
	report, observation := platformRun(test, dir, base, head, baseCompiler, headCompiler, "corpus")
	requireDarwin(test, report, observation, "corpus/input.a")
	program := report.Programs[0]
	if program.Base.Exit != 5 || program.Head.Exit != 5 || program.BaseNativeCompile != nil || program.Node != nil {
		test.Fatalf("compile-stop observations: %+v", program)
	}
}

// A native-only stop needs the base's native build too. Both unavailable builds
// leave the row unjudged, with the extra build recorded exactly once.
func TestAlreadyDarwinAtBaseNative(test *testing.T) {
	test.Parallel()
	dir, _, baseCompiler, headCompiler := commandFixture(test)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42');")
	base := platformCommit(test, dir)
	platformWrite(test, dir, "corpus/input.a", "import 'apple/view'; console.log('42 changed');")
	head := platformCommit(test, dir)
	writeExecutable(
		test,
		baseCompiler,
		"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\nbuild) echo build >> \"$0.builds\"; echo 'base platform unavailable' >&2; exit 5;;\nesac\n",
	)
	writeExecutable(test, headCompiler, platformBuildScript)
	report, observation := platformRun(test, dir, base, head, baseCompiler, headCompiler, "corpus")
	requireDarwin(test, report, observation, "corpus/input.a")
	program := report.Programs[0]
	if program.Base.Exit != 0 ||
		program.Head.Exit != 0 ||
		program.BaseNativeCompile == nil ||
		program.BaseNativeCompile.Exit != 5 ||
		program.BaseNativeCompile.Error != "" ||
		program.BaseNativeCompile.Stderr != "base platform unavailable\n" ||
		program.NativeCompile == nil ||
		program.NativeCompile.Exit != 5 ||
		program.JavaScript == nil ||
		program.JavaScript.Stdout != "changed\n" {
		test.Fatalf("native-stop observations: %+v", program)
	}
	calls, readError := os.ReadFile(baseCompiler + ".builds")
	if readError != nil || string(calls) != "build\n" {
		test.Fatalf("base builds: %q, %v", calls, readError)
	}
}
