package markdown_blocks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
)

// identifierForkAnswers holds the trees cohere's Prettier fork parsed for the identifier witnesses,
// gaps/identifier_case.jsonl, relative to stage1/cohere/markdown_blocks. It sits beside the other recordings in
// oracles/testdata, out of this package's testdata, whose whole directory keys the grain families' Go oracles. With
// ADAMIC_RECORD_FORK set to a directory, TestMdastIdentifierWitnesses asks the fork in ADAMIC_FORK_BUNDLES instead and
// records its answers into the directory's identifier, to be committed here.
const identifierForkAnswers = "oracles/testdata/forkanswers/identifier"

// identifierForkOptions is what mdast_library.mjs asks the fork about each witness, the options part of every answer's
// key.
const identifierForkOptions = "mdast_library.mjs: the markdown bundle's front matter split and parseMarkdown of the " +
	"document, printed as one canonical tree line"

// identifierWitnessCases is the witnesses' documents, a JSON line each, as both oracles read them.
const identifierWitnessCases = "gaps/identifier_case.jsonl"

// identifierWitnesses is the documents of identifierWitnessCases, in order, skipping empty lines as
// mdast_library.mjs does.
func identifierWitnesses(test *testing.T) []auditInput {
	test.Helper()
	contents, readError := os.ReadFile(identifierWitnessCases)
	if readError != nil {
		test.Fatal(readError)
	}
	var witnesses []auditInput
	for _, line := range strings.Split(string(contents), "\n") {
		if line == "" {
			continue
		}
		var witness auditInput
		if decodeError := json.Unmarshal([]byte(line), &witness); decodeError != nil {
			test.Fatalf("%s holds %q, which is no witness: %v", identifierWitnessCases, line, decodeError)
		}
		witnesses = append(witnesses, witness)
	}
	if len(witnesses) == 0 {
		test.Fatalf("%s holds no witnesses", identifierWitnessCases)
	}
	return witnesses
}

// identifierForkCase is the case the fork's tree for witness is recorded as, and its question.
func identifierForkCase(witness auditInput) (string, fork_answers.Question) {
	return "identifier/" + witness.Name, fork_answers.Question{Options: identifierForkOptions, Input: witness.Text}
}

// Not parallel: fixed gaps/identifier_case_{go,fork}.txt witness files and shared markdownMemory budget; existing
// helper controls parallel execution.
func TestMdastIdentifierWitnesses(test *testing.T) {
	parallelMarkdownMemory(test, 1)
	witnesses := identifierWitnesses(test)
	if directory := os.Getenv("ADAMIC_RECORD_FORK"); directory != "" {
		identifierRecordFork(test, witnesses, filepath.Join(directory, "identifier"))
		return
	}
	// The fork's trees are its recorded answers, held to the whole set of witnesses, so a witness added, dropped or
	// changed fails here, naming it.
	recording := fork_answers.Open(test, identifierForkAnswers)
	asked := map[string]fork_answers.Question{}
	answers := make([]fork_answers.Answer, len(witnesses))
	var forkTrees strings.Builder
	for index, witness := range witnesses {
		name, question := identifierForkCase(witness)
		asked[name] = question
		answer, recorded := recording.Answer(name, question)
		switch {
		case !recorded:
			// Answer has failed the test already, naming the case.
		case answer.IsRefusal():
			test.Errorf("the fork's recorded answer for %s is %s, and the fork parses every witness", name, answer)
		default:
			answers[index] = answer
			forkTrees.WriteString(*answer.Output + "\n")
		}
	}
	recording.RequireExactly(asked)
	if test.Failed() {
		test.FailNow()
	}
	dir := test.TempDir()
	// The mdast grain's Go oracle is this witness's program: the same three overlay replacements (testdata/mdast_go.go
	// as a synthesized main, mdast_bridge.go and events_transport.go) built from cohere, so the witness reads that
	// product.
	binaryGo := grainProduct(test, "mdast", "go").goBinary
	transport := filepath.Join(dir, "events.txt")
	goResult := execute(test, nil, binaryGo, identifierWitnessCases, transport)
	clean(test, "actual Go", goResult)
	if bytes.Equal(goResult.stdout, []byte(forkTrees.String())) {
		test.Fatal("the identifier witnesses closed; update GAPS.md")
	}
	if os.Getenv("ADAMIC_MDAST_WRITE_WITNESSES") != "" {
		write(test, "gaps/identifier_case_go.txt", goResult.stdout)
		write(test, "gaps/identifier_case_fork.txt", []byte(forkTrees.String()))
	}
	golden, readError := os.ReadFile("gaps/identifier_case_go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	equal(test, "Go witness", goResult.stdout, golden)
	// gaps/identifier_case_fork.txt is the fork's trees as `GAPS.md` shows them, held line by line to the recording.
	golden, readError = os.ReadFile("gaps/identifier_case_fork.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	lines := strings.Split(strings.TrimSuffix(string(golden), "\n"), "\n")
	if len(lines) != len(witnesses) || !bytes.HasSuffix(golden, []byte("\n")) {
		test.Fatalf("gaps/identifier_case_fork.txt holds %d lines for %d witnesses", len(lines), len(witnesses))
	}
	for index, witness := range witnesses {
		if !answers[index].Matches(lines[index]) {
			name, _ := identifierForkCase(witness)
			test.Errorf(
				"%s: gaps/identifier_case_fork.txt is ours here, and it isn't the fork's recorded tree: %s",
				name,
				answers[index].Against(lines[index]),
			)
		}
	}
	if test.Failed() {
		test.FailNow()
	}
	main, absolutePathError := filepath.Abs("testdata/mdast_probe.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program := lowered(test, main)
	// The mdast grain's sanitized port is this program too, so the witness reads that product.
	binary := grainProduct(test, "mdast", "sanitized").sanitized
	answer := sanitizedRun(test, binary, transport)
	for _, side := range []run{answer, onNode(test, main, transport), onJavaScriptBackend(test, program, transport)} {
		clean(test, "native Go-held identifier witness", side)
		equal(test, "native Go-held identifier witness", side.stdout, goResult.stdout)
	}
	if report := leaks(test, program, binary, transport); report != "" {
		test.Fatal(report)
	}
	test.Log(
		"Three full-tree Go/fork casing disagreements retained; native/source/backend hold Go, sanitizers and leaks pass",
	)
}

// identifierRecordFork asks the fork's bundles in ADAMIC_FORK_BUNDLES to parse every witness, through
// mdast_library.mjs, and records each tree into directory, which must be new.
func identifierRecordFork(test *testing.T, witnesses []auditInput, directory string) {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := fork_answers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	result := execute(test, nil, "node", "testdata/mdast_library.mjs", bundles, identifierWitnessCases)
	clean(test, "the fork's mdast", result)
	lines := strings.Split(string(result.stdout), "\n")
	if len(lines) != len(witnesses)+1 || lines[len(witnesses)] != "" {
		test.Fatalf("mdast_library.mjs printed %d lines for %d witnesses", len(lines)-1, len(witnesses))
	}
	for index, witness := range witnesses {
		name, question := identifierForkCase(witness)
		recordError := recorder.Record("trees", name, question, fork_answers.Printed(lines[index]))
		if recordError != nil {
			test.Fatal(recordError)
		}
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("recorded the fork's trees for %d witnesses into %s", len(witnesses), directory)
}
