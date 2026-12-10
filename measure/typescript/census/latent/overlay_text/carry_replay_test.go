package overlay_text

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"sort"
	"testing"
)

// The carry skips these bodies and replays their first-ask module-read effects.
// Fingerprint normalized AST bodies: parse without comments and format with an
// empty FileSet, so comments and source positions are not part of the contract.
// entriesRecordLiteralWalk moved with #ny0c3gb (a const literal under satisfies is eligible): no carried
// answer moved in tsc (two eligible literals, both still no), taken by Correctness on that reading; the
// whole-program uncarried, carried and mutant comparison is owed on #3cvj5sk.
var carryReplayBodies = map[string]string{
	"entriesProgramHasRecords":  "dac6519acff20ab71cee55af11d6726501d181b8a35704e16acf2355a42b2816",
	"entriesProgramRecordsWalk": "415b6fd87fa4c930c70599cb0cf0464d7bf59bea2c23589a79ca0356750d3fe7",
	"entriesRecordLiteral":      "9aae0d7a2e16f167fc5d0b76a8ea8030dc8e0b28d744b8680d702201ba144b7b",
	"entriesRecordLiteralWalk":  "6165ccdf6f59f7e48e9b6f8cdace786417ea3eb052bce1da06686ec10b15a225",
}

// carryReplayBodyGaps holds the carried bodies, wherever sources, compiler/lower's files by name, declare them.
func carryReplayBodyGaps(sources map[string][]byte) []string {
	const proof = "carry replay was proven against the old bodies; re-prove it with the subset byte-identity run in measure/typescript/census/latent/evidence/carry-facts/report.md"
	actual := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		file, parseFileError := parser.ParseFile(token.NewFileSet(), name, sources[name], 0)
		if parseFileError != nil {
			return []string{fmt.Sprintf("%s: %v; %s", name, parseFileError, proof)}
		}
		fingerprints, gap := carryReplayFileBodies(name, file)
		if gap != "" {
			return []string{gap + "; " + proof}
		}
		maps.Copy(actual, fingerprints)
	}
	return carryReplayBodyChanges(actual, proof)
}

// carryReplayFileBodies is the fingerprint of each carried body file declares, by its method's name, or says why it
// can't fingerprint one.
func carryReplayFileBodies(name string, file *ast.File) (map[string]string, string) {
	fingerprints := map[string]string{}
	for _, decl := range file.Decls {
		method, ok := decl.(*ast.FuncDecl)
		if !ok || method.Recv == nil || len(method.Recv.List) != 1 || method.Body == nil {
			continue
		}
		pointer, ok := method.Recv.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		owner, ok := pointer.X.(*ast.Ident)
		if !ok || owner.Name != "lowering" {
			continue
		}
		if _, ok := carryReplayBodies[method.Name.Name]; !ok {
			continue
		}
		var body bytes.Buffer
		if nodeError := format.Node(&body, token.NewFileSet(), method.Body); nodeError != nil {
			return nil, fmt.Sprintf("%s: %s: %v", name, method.Name.Name, nodeError)
		}
		fingerprints[method.Name.Name] = fmt.Sprintf("%x", sha256.Sum256(body.Bytes()))
	}
	return fingerprints, ""
}

// carryReplayBodyChanges is each carried body whose fingerprint isn't the one the replay was proven against.
func carryReplayBodyChanges(actual map[string]string, proof string) []string {
	names := []string{}
	for name := range carryReplayBodies {
		names = append(names, name)
	}
	sort.Strings(names)
	gaps := []string{}
	for _, name := range names {
		if got := actual[name]; got != carryReplayBodies[name] {
			gaps = append(gaps, fmt.Sprintf(
				"lowering.%s body changed: %s (got %s, want %s)",
				name,
				proof,
				got,
				carryReplayBodies[name],
			))
		}
	}
	return gaps
}

func TestLatentCarryFactsReplayBodiesMatchMain(test *testing.T) {
	test.Parallel()
	// Reads: compiler/lower/*.go
	files, readError := readMainLowerFiles()
	if readError != nil {
		test.Fatal(readError)
	}
	sources := map[string][]byte{}
	for name, text := range files {
		sources[name] = []byte(text)
	}
	for _, gap := range carryReplayBodyGaps(sources) {
		test.Error(gap)
	}
}
