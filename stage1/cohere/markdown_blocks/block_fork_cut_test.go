package markdown_blocks

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
)

// The mdast, AST and path families each hold Go to cohere's Prettier fork on the documents of blockCorpus("whitespace")
// and on generated inputs of their own. The fork's bundles are gone from cohere, so each family reads the answers it
// recorded once, and every family records the same cut of the corpus: the fork's answers to all of it run to 3 MB for
// mdast's trees, 2.5 MB for the AST's projections and 38 MB for the path observations, far past the 1 MB a recording
// stays under. Go stays held to the port on every document; only the fork's side is cut.

// blockForkFamily reads the generator family from a generated document's name: generated/, then the lower-case
// directories the generator names before the document's own text, as generated/list-layout/ or
// generated/root/ignore/next/.
var blockForkFamily = regexp.MustCompile(`^generated/(?:[a-z][a-z-]*/)*`)

// blockForkDocumentLimit is the size a representative's text stays under, in bytes. The fork's answers run to about 60
// times a document on the path question, so the frozen `GAPS.md`, 63 KB, answers 3.7 MB alone.
const blockForkDocumentLimit = 1024

// blockForkCut is the names of the documents of corpus, blockCorpus("whitespace") and its files, the fork's
// recordings answer: one representative of each generator family, its longest document under blockForkDocumentLimit,
// the first of equals, which holds the most of what the family varies. The corpus's files are a family of their own.
// Each family records its own generated inputs beside these, whole where they're small.
func blockForkCut(test *testing.T, corpus []auditInput, files int) map[string]bool {
	test.Helper()
	representatives := map[string]auditInput{}
	for index, input := range corpus {
		family := "the corpus's files"
		if index >= files {
			family = blockForkFamily.FindString(input.Name)
			if family == "" {
				test.Fatalf("the corpus's generated document %q names no generator family", input.Name)
			}
		}
		if len(input.Text) >= blockForkDocumentLimit {
			continue
		}
		if held, seen := representatives[family]; !seen || len(input.Text) > len(held.Text) {
			representatives[family] = input
		}
	}
	cut := map[string]bool{}
	for _, input := range representatives {
		cut[input.Name] = true
	}
	return cut
}

// auditNames is the name of each of inputs, in order.
func auditNames(inputs []auditInput) []string {
	names := make([]string, len(inputs))
	for index, input := range inputs {
		names[index] = input.Name
	}
	return names
}

// blockForkSegments is a transport Go's oracle wrote, cut into its cases, one for each of count inputs, each its rows
// through its F row.
func blockForkSegments(test *testing.T, stream []byte, count int) []string {
	test.Helper()
	var segments []string
	unread := stream
	for len(unread) > 0 {
		length := 0
		for {
			end := bytes.IndexByte(unread[length:], '\n')
			if end < 0 {
				test.Fatalf("Go's transport holds rows after its F row %d", len(segments))
			}
			row := unread[length : length+end+1]
			length += end + 1
			if string(row) == "F\n" {
				break
			}
		}
		segments = append(segments, string(unread[:length]))
		unread = unread[length:]
	}
	if len(segments) != count {
		test.Fatalf("Go's transport holds %d cases for %d inputs", len(segments), count)
	}
	return segments
}

// blockForkLines is the text of each line output holds, a line for each of count inputs, as Go's oracles and the
// fork's scripts print them: escaped by layoutForkEncode.
func blockForkLines(test *testing.T, name string, output []byte, count int) []string {
	test.Helper()
	lines := strings.Split(string(output), "\n")
	if len(lines) != count+1 || lines[count] != "" {
		test.Fatalf("%s printed %d lines for %d inputs", name, len(lines)-1, count)
	}
	texts := make([]string, count)
	for index, line := range lines[:count] {
		text, decoded := layoutForkDecode(line)
		if !decoded || layoutForkEncode.Replace(text) != line {
			test.Fatalf("%s printed %q for input %d, which encodes no text", name, line, index)
		}
		texts[index] = text
	}
	return texts
}

// blockForkAnswer is the answer a fork's script printed as text: a refusal when it is an E row, as ast_library.mjs
// prints the message preprocess threw, and otherwise the text. mdast_library.mjs and path_library.mjs print no E row.
func blockForkAnswer(text string) fork_answers.Answer {
	if message, refused := strings.CutPrefix(text, "E\t"); refused {
		return fork_answers.Refusal(message)
	}
	return fork_answers.Printed(text)
}

// blockForkAgrees says the fork's answer is text, a line of Go's oracle or the port read back: the same text, or a
// refusal whose message text's E row names.
func blockForkAgrees(answer fork_answers.Answer, text string) bool {
	if answer.IsRefusal() {
		return text == "E\t"+*answer.Error
	}
	return answer.Matches(text)
}

// blockForkCase is one question a family asks the fork about one of its inputs, and the text Go's oracle printed for
// it, read back.
type blockForkCase struct {
	name     string
	question fork_answers.Question
	text     string
}

// blockForkHold holds Go's text for each of cases to the fork's recorded answer, naming up to 20 cases where the two
// part, and says how many it compared.
func blockForkHold(test *testing.T, recording *fork_answers.Recording, cases []blockForkCase) int {
	test.Helper()
	compared, parted := 0, 0
	for _, held := range cases {
		answer, recorded := recording.Answer(held.name, held.question)
		if !recorded {
			// Answer has failed the test already, naming the case.
			continue
		}
		compared++
		if blockForkAgrees(answer, held.text) {
			continue
		}
		parted++
		if parted <= 20 {
			test.Errorf("%s: ours is Go's, and %s", held.name, answer.Against(held.text))
		}
	}
	if parted > 20 {
		test.Errorf("the fork's recorded answers and Go's part on %d cases in all", parted)
	}
	if test.Failed() {
		test.FailNow()
	}
	return compared
}

// blockForkMutantCaught holds a mutated port's output, a line for each of the inputs names names, to the fork's
// recorded answers for the inputs asked names a case and question for, and logs the first case where the two part. A
// mutant only inputs off the cut catch would pass the fork's side unseen, so one the recording catches nowhere fails
// the test, naming the smallest of the inputs where the mutant parts from want, Go's output: widen the cut until it
// does.
func blockForkMutantCaught(
	test *testing.T,
	recording *fork_answers.Recording,
	mutant string,
	output, want []byte,
	names []string,
	asked func(index int) (string, fork_answers.Question, bool),
) {
	test.Helper()
	count := len(names)
	lines := strings.Split(string(output), "\n")
	if len(lines) != count+1 || lines[count] != "" {
		test.Logf(
			"%s: the port printed %d lines for %d inputs, which no recorded answer agrees with",
			mutant,
			len(lines)-1,
			count,
		)
		return
	}
	compared := 0
	for index, line := range lines[:count] {
		name, question, isAsked := asked(index)
		if !isAsked {
			continue
		}
		answer, recorded := recording.Answer(name, question)
		if !recorded {
			// Answer has failed the test already, naming the case.
			test.FailNow()
		}
		compared++
		if text, decoded := layoutForkDecode(line); !decoded || !blockForkAgrees(answer, text) {
			test.Logf("%s: the fork's recorded answer for %s catches it", mutant, name)
			return
		}
	}
	// The inputs off the cut that catch the mutant, the smallest first, so the cut can take the least of them.
	wanted := strings.Split(string(want), "\n")
	var catching []int
	for index := range names {
		if index < len(wanted) && wanted[index] != lines[index] {
			catching = append(catching, index)
		}
	}
	slices.SortStableFunc(catching, func(left, right int) int {
		return len(wanted[left]) - len(wanted[right])
	})
	var smallest []string
	for _, index := range catching[:min(len(catching), 10)] {
		smallest = append(smallest, fmt.Sprintf("%q (%d bytes of Go's)", names[index], len(wanted[index])))
	}
	test.Fatalf(
		"%s: the port's mutant agrees with the fork's recorded answer on all %d of its cases, so only inputs off the "+
			"recording's cut catch it: widen the cut. %d inputs catch it, the smallest %s",
		mutant,
		compared,
		len(catching),
		strings.Join(smallest, ", "),
	)
}

// blockForkRecorder starts a recording into directory, which must be new, of the answers the fork's bundles in
// ADAMIC_FORK_BUNDLES give, and is the bundles' directory.
func blockForkRecorder(test *testing.T, directory string) (*fork_answers.Recorder, string) {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := fork_answers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	return recorder, bundles
}
