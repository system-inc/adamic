package estree

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func syntaxGrammar() []string {
	return []string{
		"type T=ReturnType<<U>(x:U)=>number>; const b=foo<<U>(x:U)=>number>(()=>1);",
		"export declare const f: import('m').Modifier<<T>(x:T)=>T>;",
		"type A={get foo(){return 0} set foo(v:any){}}; interface I {x:number=5;}",
		"type T={ [P in A]?: B; model:'hour'|'day'; }; type U={ [P in A]\nmodel: B; };",
		"interface I { f(): typeof a\n<T>():void; foo(): I\nis():boolean; }",
		"interface I { get p():asserts this is string; set p(x:asserts this is string); }",
		"/// <reference path='a.ts' />\nx;",
		"x;\n/// <reference path='broken.ts />",
		"/* /// <reference path='broken.ts /> */ x; const s=\"/// <reference path='broken.ts />\";",
	}
}

// Not parallel: miscBuild writes the shared adamic-build and adamic/runtime cache directories
func TestSyntaxGrammar(test *testing.T) {
	list := manifest(test, syntaxGrammar())
	want := execute(test, "", goOracle(test), "--manifest", list)
	main, absolutePathError := filepath.Abs("main.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	binary, script := build(test, main, true)
	for name, got := range map[string][]byte{
		"Node":    onNode(test, main, "--manifest", list),
		"native":  execute(test, "", binary, "--manifest", list),
		"emitted": onNode(test, script, "--manifest", list),
	} {
		if diff := firstDifference(want, got); diff != "" {
			test.Fatal(name + ": " + diff)
		}
	}
	test.Logf("%d syntax cases, %d identical canonical bytes", len(syntaxGrammar()), len(want))
}

// Not parallel: miscBuild writes the shared adamic-build and adamic/runtime cache directories
func TestSyntaxRefusals(test *testing.T) {
	sources := []string{
		"1+1 as number *2;",
		"/// <reference path='missingquote.ts />\nx;",
		"/// <reference types='m' resolution-mode='invalid' />\nx;",
	}
	list := manifest(test, sources)
	statuses := string(execute(test, "", goOracle(test), "--audit", list, test.TempDir()))
	if strings.Count(statuses, `"status":"error"`) != len(sources) {
		test.Fatal(statuses)
	}
	main, absolutePathError := filepath.Abs("main.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	binary, script := build(test, main, true)
	paths, readError := os.ReadFile(list)
	if readError != nil {
		test.Fatal(readError)
	}
	for _, path := range strings.Fields(string(paths)) {
		for _, argv := range [][]string{
			{"node", "--disable-warning=ExperimentalWarning", filepath.Join(root(test), "oracle/node.mjs"), main, path},
			{binary, path},
			{
				"node",
				"--disable-warning=ExperimentalWarning",
				filepath.Join(root(test), "oracle/node.mjs"),
				script,
				path,
			},
		} {
			refusedBeforeDeadline(test, argv, "ESTree parser")
		}
	}
	test.Log("three Go refusals explicitly refused with empty stdout on all builds")
}

// updateTargetRefusal is the refusal Go cohere's Converter.checkSyntaxError gives an update of something that cannot
// be assigned, and the port's syntaxError the same words.
const updateTargetRefusal = "Invalid left-hand side expression in unary operation"

// updateTargetCases are tsc's conformance case for updates, decrementAndIncrementOperators.ts, which Prettier refuses
// and TypeScript's parser accepts, split the way the file splits itself: each statement above its `//OK` line is an
// update of something that cannot be assigned, and the file whole is refused for the first of them; the statements
// below it can be assigned, and print. Then optional chains, which cannot be assigned, and the assertions and member
// accesses, which can.
func updateTargetCases(test *testing.T) ([]string, []string) {
	test.Helper()
	path := filepath.Join(
		root(test),
		"stage3/drivers/tsc/corpus/170_decrementAndIncrementOperators/decrementAndIncrementOperators.ts",
	)
	data, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	errorSection, okSection, found := strings.Cut(text, "\n//OK\n")
	if !found {
		test.Fatalf("%s has no //OK line", path)
	}
	refused := []string{text}
	for _, line := range strings.Split(errorSection, "\n") {
		if strings.HasSuffix(line, ";") && !strings.HasPrefix(line, "var ") {
			refused = append(refused, line)
		}
	}
	// The file's 13 errors, by its own comment and stage1's typescript_printer census (TSC_CORPUS.md).
	if len(refused) != 14 {
		test.Fatalf("%s: %d refused statements, want 13", path, len(refused)-1)
	}
	refused = append(refused, "a?.b++;", "a?.b.c--;", "++a?.[0];", "(a?.b)!++;")
	accepted := []string{
		"var x = 0;\n" + okSection,
		"x!++;",
		"(<any>x)++;",
		"(x as any)++;",
		"(x satisfies any)--;",
		"a.b++; a[0]--; --a.b.c; ++(a)[0];",
	}
	return refused, accepted
}

// Not parallel: miscBuild writes the shared adamic-build and adamic/runtime cache directories
func TestUpdateTargets(test *testing.T) {
	refused, accepted := updateTargetCases(test)
	refusedList := manifest(test, refused)
	statuses := strings.Split(
		strings.TrimSuffix(string(execute(test, "", goOracle(test), "--audit", refusedList, test.TempDir())), "\n"),
		"\n",
	)
	if len(statuses) != len(refused) {
		test.Fatalf("Go audited %d of %d refused texts", len(statuses), len(refused))
	}
	for index, line := range statuses {
		var record struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		if decodeError := json.Unmarshal([]byte(line), &record); decodeError != nil {
			test.Fatal(decodeError)
		}
		if record.Status != "error" || !strings.Contains(record.Error, updateTargetRefusal) {
			test.Fatalf("Go on %q: %s", refused[index], line)
		}
	}
	main, absolutePathError := filepath.Abs("main.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	binary, script := build(test, main, true)
	paths, readError := os.ReadFile(refusedList)
	if readError != nil {
		test.Fatal(readError)
	}
	for _, path := range strings.Fields(string(paths)) {
		for _, argv := range [][]string{
			{"node", "--disable-warning=ExperimentalWarning", filepath.Join(root(test), "oracle/node.mjs"), main, path},
			{binary, path},
			{
				"node",
				"--disable-warning=ExperimentalWarning",
				filepath.Join(root(test), "oracle/node.mjs"),
				script,
				path,
			},
		} {
			refusedBeforeDeadline(test, argv, updateTargetRefusal)
		}
	}
	acceptedList := manifest(test, accepted)
	want := execute(test, "", goOracle(test), "--manifest", acceptedList)
	for name, got := range map[string][]byte{
		"Node":    onNode(test, main, "--manifest", acceptedList),
		"native":  execute(test, "", binary, "--manifest", acceptedList),
		"emitted": onNode(test, script, "--manifest", acceptedList),
	} {
		if difference := firstDifference(want, got); difference != "" {
			test.Fatal(name + ": " + difference)
		}
	}
	test.Logf(
		"%d updates Go refuses refused by every build, %d that can be assigned print as Go prints them",
		len(refused),
		len(accepted),
	)
}
func TestSyntaxLibraries(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_ESTREE_LIBRARY") == "" {
		test.Skip(
			"set ADAMIC_ESTREE_LIBRARY to an npm install of @typescript-eslint/typescript-estree@8.65.0, typescript@6.0.3 and prettier@3.9.6; the gate skips this oracle until #xq2ecw6 (setup --gate-inputs) installs it",
		)
	}
	samples := syntaxGrammar()
	checkOriginalLibraries(test, []string{samples[0], samples[1], samples[4], samples[6]}, 0)
}
func TestTypeMemberLibraryGap(test *testing.T) {
	test.Parallel()
	library := os.Getenv("ADAMIC_ESTREE_LIBRARY")
	if library == "" {
		test.Skip(
			"set ADAMIC_ESTREE_LIBRARY to an npm install of @typescript-eslint/typescript-estree@8.65.0, typescript@6.0.3 and prettier@3.9.6; the gate skips this oracle until #xq2ecw6 (setup --gate-inputs) installs it",
		)
	}
	source := "interface I {x:number=5;}"
	list := manifest(test, []string{source})
	execute(test, "", goOracle(test), "--manifest", list)
	code := `import {pathToFileURL} from 'node:url';const lib=await import(pathToFileURL(process.argv[1]+'/node_modules/@typescript-eslint/typescript-estree/dist/index.js').href);try{lib.parse(process.argv[2],{warnOnUnsupportedTypeScriptVersion:false});console.log('accepted')}catch(e){console.log('refused')}`
	if got := string(
		execute(test, "", "node", "--input-type=module", "-e", code, library, source),
	); got != "refused\n" {
		test.Fatal(got)
	}
	test.Log("Go accepts an interface property initializer, pinned typescript-estree refuses it; the port follows Go")
}
