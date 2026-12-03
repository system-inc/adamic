package overlaytext

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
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

func carryReplayBodyGaps(source []byte) []string {
	const proof = "carry replay was proven against the old bodies; re-prove it with the subset byte-identity run in stage3/census/latent/evidence/carry-facts/report.md"
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "entries_records.go", source, 0)
	if parseFileError != nil {
		return []string{fmt.Sprintf("entries_records.go: %v; %s", parseFileError, proof)}
	}
	actual := map[string]string{}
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
			return []string{fmt.Sprintf("entries_records.go: %s: %v; %s", method.Name.Name, nodeError, proof)}
		}
		actual[method.Name.Name] = fmt.Sprintf("%x", sha256.Sum256(body.Bytes()))
	}
	names := []string{}
	for name := range carryReplayBodies {
		names = append(names, name)
	}
	sort.Strings(names)
	gaps := []string{}
	for _, name := range names {
		if got := actual[name]; got != carryReplayBodies[name] {
			gaps = append(gaps, fmt.Sprintf(
				"entries_records.go: %s body changed: %s (got %s, want %s)",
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
	source, readError := os.ReadFile(filepath.Join("../../../../internal/lower", "entries_records.go"))
	if readError != nil {
		test.Fatal(readError)
	}
	for _, gap := range carryReplayBodyGaps(source) {
		test.Error(gap)
	}
}
