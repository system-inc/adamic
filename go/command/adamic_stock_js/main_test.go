package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Each test builds an adapted tree's history in a repository of its own (gate_fixture): a snapshot before and after
// each adapter, recorded as adamic/language/apply.py records them, under refs/stage3. Its transpiler is a stand-in that
// drops every `: <type>` annotation, which is what tsc's transpiler does to the annotations these sources hold, and the
// comparer by meaning runs through gate_fixture.EachRunner, replaying what Node said, recorded in testdata/tool_runs,
// so the tests run no Node unless `ADAMIC_STEWARD_REAL_TOOLS=1` asks; the real transpiler's emit is read on the real
// tree in a Loom job.

// annotation is a type annotation the stand-in transpiler drops.
var annotation = regexp.MustCompile(`: [A-Za-z]+`)

// standInComparer names every line two emits differ at, by its number on both sides, standing in for the comparer
// by meaning, which TestStockJsComparesEmittedJavaScriptByItsTree holds with the real parser.
func standInComparer(pairs []filePair) ([]fileComparison, error) {
	compared := make([]fileComparison, len(pairs))
	for index, pair := range pairs {
		compared[index].Path = pair.Path
		before, after := strings.Split(pair.Before, "\n"), strings.Split(pair.After, "\n")
		for line := range max(len(before), len(after)) {
			if line >= len(before) || line >= len(after) || before[line] != after[line] {
				compared[index].Differences = append(compared[index].Differences, fmt.Sprintf("line %d", line+1))
			}
		}
	}
	return compared, nil
}

// standInTranspiler emits each source with its annotations dropped.
func standInTranspiler(sources []fileSource) ([]fileSource, error) {
	emitted := make([]fileSource, len(sources))
	for index, source := range sources {
		emitted[index] = fileSource{Path: source.Path, Text: annotation.ReplaceAllString(source.Text, "")}
	}
	return emitted, nil
}

// snapshot records the tree made writes files and removes removed, as the snapshot named reference, the way
// adamic/language/apply.py records one: every file staged and written as a tree.
func snapshot(
	test *testing.T,
	made gate_fixture.Repository,
	reference string,
	files map[string]string,
	removed ...string,
) {
	test.Helper()
	for name, content := range files {
		full := filepath.Join(made.Root, filepath.FromSlash(name))
		if makeError := os.MkdirAll(filepath.Dir(full), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(full, []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for _, name := range removed {
		if removeError := os.Remove(filepath.Join(made.Root, filepath.FromSlash(name))); removeError != nil {
			test.Fatal(removeError)
		}
	}
	made.Git("add", "--all")
	made.Git("update-ref", reference, made.Git("write-tree"))
}

// adaptedTree is a tree five adapters changed in turn: 10-typed changes a source's annotation, a declaration file and
// a file outside src; 20-valued changes a value; 25-retyped annotates the value 20-valued wrote; 30-scripted changes a
// JavaScript source; 40-added adds a source.
func adaptedTree(test *testing.T) gate_fixture.Repository {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	snapshot(test, made, beforeReference("10-typed"), map[string]string{
		"src/a.ts":      "let x: number = 1;\n",
		"src/b.ts":      "let y = 1;\n",
		"src/c.js":      "var z = 1;\n",
		"src/lib.d.ts":  "declare let w: number;\n",
		"tests/case.ts": "let v = 1;\n",
	})
	snapshot(test, made, afterReference("10-typed"), map[string]string{
		"src/a.ts":      "let x: string = 1;\n",
		"src/lib.d.ts":  "declare let w: string;\n",
		"tests/case.ts": "let v = 2;\n",
	})
	made.Git("update-ref", beforeReference("20-valued"), afterReference("10-typed"))
	snapshot(test, made, afterReference("20-valued"), map[string]string{"src/b.ts": "let y = 2;\n"})
	made.Git("update-ref", beforeReference("25-retyped"), afterReference("20-valued"))
	snapshot(test, made, afterReference("25-retyped"), map[string]string{"src/b.ts": "let y: number = 2;\n"})
	made.Git("update-ref", beforeReference("30-scripted"), afterReference("25-retyped"))
	snapshot(test, made, afterReference("30-scripted"), map[string]string{"src/c.js": "var z = 2;\n"})
	made.Git("update-ref", beforeReference("40-added"), afterReference("30-scripted"))
	snapshot(test, made, afterReference("40-added"), map[string]string{"src/d.ts": "let u: number = 4;\n"})
	return made
}

// An adapter whose sources emit the same JavaScript before and after it is identical, its declaration files and
// files outside src unread; one that changes a value, a JavaScript source, or adds a source is different, naming the
// file and where; and each source is transpiled once, 20-valued's after standing as 25-retyped's before. Mutants: the
// sources compared rather than their emit, and 10-typed is different; a declaration file transpiled, and 10-typed
// compares 2 files; files outside src compared, and tests/case.ts is read; each side transpiled on its own, and 7
// sources are. --json prints each verdict with its lists empty, never null, for the Adaptation step to read.
func TestStockJsJudgesEachAdapterByItsEmittedJavaScript(test *testing.T) {
	test.Parallel()
	made := adaptedTree(test)
	git := renames.CommandGit(made.Root, toolchain.GitEnvironment())
	verdicts, transpiled, judgeError := judgeAdapters(git,
		[]string{"10-typed", "20-valued", "25-retyped", "30-scripted", "40-added"}, standInTranspiler, standInComparer)
	if judgeError != nil {
		test.Fatal(judgeError)
	}
	var lines []string
	for _, verdict := range verdicts {
		lines = append(lines, verdict.line())
	}
	want := []string{
		"IDENTICAL 10-typed compared 1 unread 2",
		"DIFFERENT 20-valued compared 1 unread 0\n  src/b.ts: line 1",
		"IDENTICAL 25-retyped compared 1 unread 0",
		"DIFFERENT 30-scripted compared 1 unread 0\n  src/c.js: a JavaScript source it changes, which emits as it is",
		"DIFFERENT 40-added compared 1 unread 0\n  src/d.ts: added, emitting JavaScript stock has none of",
	}
	if !slices.Equal(lines, want) {
		test.Errorf("the verdicts are\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if transpiled != 6 {
		test.Errorf("%d sources transpiled, want 6: a.ts twice, b.ts three times and d.ts once", transpiled)
	}
	encoded, encodeError := json.Marshal([]verdictRecord{verdicts[0].record(), verdicts[1].record()})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	wantJson := `[{"name":"10-typed","compared":1,"unread":["src/lib.d.ts","tests/case.ts"],"different":[]},` +
		`{"name":"20-valued","compared":1,"unread":[],"different":["src/b.ts: line 1"]}]`
	if string(encoded) != wantJson {
		test.Errorf("--json prints the verdicts as\n%s\nwant\n%s", encoded, wantJson)
	}
}

// An adapter the tree holds no snapshots of can't be judged, and the run says so rather than call it identical.
// Mutant: a missing snapshot read as no change, and 50-missing is identical.
func TestStockJsRefusesAnAdapterTheTreeHoldsNoSnapshotsOf(test *testing.T) {
	test.Parallel()
	made := adaptedTree(test)
	git := renames.CommandGit(made.Root, toolchain.GitEnvironment())
	_, _, judgeError := judgeAdapters(git, []string{"10-typed", "50-missing"}, standInTranspiler, standInComparer)
	if judgeError == nil || !strings.Contains(judgeError.Error(), "holds no snapshots of 50-missing") {
		test.Errorf("judging 50-missing answered %v, want a refusal naming its snapshots", judgeError)
	}
}

// With no adapter named every adapter directory is judged, with --type-only only those whose ledger says type-only
// and in no entry JavaScript-changing, and a name that is no adapter's is refused; the command with no tree judges
// nothing, exit 2. Mutants: --type-only ignored, and 20-valued is chosen; a ledger read by its first entry alone, and
// 26-logged, whose later entry changes JavaScript, is chosen; a named adapter left unchecked, and 99-none is judged.
func TestStockJsSelectsTheAdaptersToJudge(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for name, ledger := range map[string]string{
		"10-typed":  "- **Type-only narrowing.**\n",
		"20-valued": "- **JavaScript-changing values.**\n",
		"25-mixed":  "- **Type-only purpose; JavaScript-changing and value-identical edit.**\n",
		"26-logged": "- **Type-only narrowing (#a).**\n\n- **JavaScript-changing, value-identical (#b).**\n",
		"30-none":   "none: no note.\n",
	} {
		directory := filepath.Join(root, "adamic/language", "adapt", name)
		if makeError := os.MkdirAll(directory, 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(filepath.Join(directory, "LEDGER.md"), []byte(ledger), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for _, example := range []struct {
		name     string
		named    []string
		typeOnly bool
		want     []string
	}{
		{name: "every adapter", want: []string{"10-typed", "20-valued", "25-mixed", "26-logged", "30-none"}},
		{name: "the type-only ones", typeOnly: true, want: []string{"10-typed"}},
		{name: "one named", named: []string{"20-valued"}, want: []string{"20-valued"}},
	} {
		chosen, selectError := selectAdapters(root, example.named, example.typeOnly)
		if selectError != nil || !slices.Equal(chosen, example.want) {
			test.Errorf("%s: chose %v (%v), want %v", example.name, chosen, selectError, example.want)
		}
	}
	if _, selectError := selectAdapters(root, []string{"99-none"}, false); selectError == nil {
		test.Error("99-none, which names no adapter, was chosen")
	}
	var output bytes.Buffer
	var said bytes.Buffer
	if exitCode := run(nil, root, &output, &said); exitCode != refusedExitCode ||
		!strings.Contains(said.String(), "--tree names no adapted tree") {
		test.Errorf("with no tree the command exited %d saying %q, want %d and why", exitCode, said.String(),
			refusedExitCode)
	}
}

// meaningCases are emits the real comparer is handed: an arrow's parameter in parentheses, a comment and spacing,
// which mean the same; a push made a spread, which doesn't; and two changes apart in one file, each its own place.
var meaningCases = []filePair{
	{Path: "src/arrow.ts", Before: "const found = find(node, n => !!n.parent);\n",
		After: "const found = find(node, (n) => !!n.parent);\n"},
	{Path: "src/spacing.ts", Before: "function f(a, b) {\n    return a + b;\n}\n",
		After: "function f( a, b ) {\n    // the sum\n    return a+b;\n}\n"},
	{Path: "src/spread.ts", Before: "const kept = [];\nkept.push(next);\n",
		After: "const kept = [];\nkept = [...kept, next];\n"},
	{Path: "src/two.ts", Before: "let a = 1;\nlet b = 2;\nlet c = 3;\nlet d = 4;\nlet e = 5;\n",
		After: "let a = 1;\nlet b = 20;\nlet c = 3;\nlet d = 4;\nlet e = 50;\n"},
}

// The comparer reads two emits by tsc's parser and tells them apart by meaning alone: the printer's parentheses
// around an arrow's one parameter, spacing and comments are the same, while a push made a spread differs, and a file
// that differs in two places names both, each with its own lines. Its recorded run replays what Node said; its real
// one runs Node with the typescript of the box's own tsc, 6.0.3 as the gate's tools list holds it and as
// adamic/language/api pins it, since every gate box holds that tsc and a unit lays no adamic/language/api install.
// Mutants, read by the real run: the nodes compared by their text, and the arrow differs; the differences cut to the
// first, and two.ts names one place.
func TestStockJsComparesEmittedJavaScriptByItsTree(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		scratch := test.TempDir()
		var variables []string
		// A replay runs no Node and reads no package, so only the real run looks for tsc's typescript.
		if strings.HasSuffix(test.Name(), "/RealTools") {
			tsc, tscError := toolchain.Path("tsc")
			if tscError != nil {
				test.Fatalf("no tsc on the path, whose typescript the comparer runs on: %v", tscError)
			}
			resolved, resolveError := filepath.EvalSymlinks(tsc)
			if resolveError != nil {
				test.Fatal(resolveError)
			}
			// tsc is <packages>/typescript/bin/tsc.
			typescriptPackage := filepath.Dir(filepath.Dir(resolved))
			if filepath.Base(typescriptPackage) != "typescript" {
				test.Fatalf("tsc resolves to %s, outside a typescript package", resolved)
			}
			variables = []string{"NODE_PATH=" + filepath.Dir(typescriptPackage)}
		}
		script := nodeScript{root: scratch, scratch: scratch, tools: *tools, variables: variables}
		compared, compareError := nodeComparer(script)(meaningCases)
		if compareError != nil {
			test.Fatal(compareError)
		}
		got := map[string][]string{}
		for _, comparison := range compared {
			got[comparison.Path] = comparison.Differences
		}
		for _, same := range []string{"src/arrow.ts", "src/spacing.ts"} {
			if len(got[same]) != 0 {
				test.Errorf("%s differs in %d places, want none: %q", same, len(got[same]), got[same])
			}
		}
		if spread := got["src/spread.ts"]; len(spread) != 1 || !strings.Contains(spread[0], "kept.push(next);") ||
			!strings.Contains(spread[0], "kept = [...kept, next];") {
			test.Errorf("src/spread.ts differs at %q, want one place naming the push and the spread", spread)
		}
		two := got["src/two.ts"]
		if len(two) != 2 || !strings.Contains(two[0], "lines 2-2") || !strings.Contains(two[0], "let b = 20;") ||
			!strings.Contains(two[1], "lines 5-5") || !strings.Contains(two[1], "let e = 50;") {
			test.Errorf("src/two.ts differs at %q, want two places, line 2's and line 5's", two)
		}
	})
}
