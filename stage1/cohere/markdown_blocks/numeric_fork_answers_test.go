package markdown_blocks

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
)

// chunksForkAnswers holds what cohere's Prettier fork's micromark preprocessing answered for the cases of the numeric
// enumeration numericForkRows asks it, relative to stage1/cohere/markdown_blocks. It sits beside the other recordings
// in oracles/testdata, out of this package's testdata, whose whole directory keys the grain families' Go oracles. With
// ADAMIC_RECORD_FORK set to a directory, TestMicromarkInputChunks asks the fork in ADAMIC_FORK_BUNDLES instead and
// records its answers into the directory's chunks, to be committed here.
const chunksForkAnswers = "oracles/testdata/forkanswers/chunks"

// chunksForkOptions is what chunks_library.mjs asks the fork about each case, the options part of every answer's key.
const chunksForkOptions = "chunks_library.mjs: the markdown bundle's micromark preprocess of the case's UTF-16 " +
	"units, its chunks printed as T and a text chunk's units or C and a code, joined by ;"

// tokenizerEventForkAnswers holds what cohere's Prettier fork's micromark tokenizer answered for the same cases, beside
// chunksForkAnswers. With ADAMIC_RECORD_FORK set to a directory, TestTokenizerEventsUnion asks the fork in
// ADAMIC_FORK_BUNDLES instead and records its answers into the directory's events, to be committed here.
const tokenizerEventForkAnswers = "oracles/testdata/forkanswers/events"

// tokenizerEventForkOptions is what events_library.mjs asks the fork about each case, the options part of every
// answer's key.
const tokenizerEventForkOptions = "events_library.mjs: the markdown bundle's micromark tokenizer on the preprocessed " +
	"case, with two skips and a rollback check at each virtual code, its events, points and serialized slices " +
	"printed escaped on one line"

// numericForkUnitRanges are the runs of UTF-16 units that micromark's preprocessing, the events driver and the line
// protocol each treat alike when a unit stands alone: NUL, which becomes U+FFFD; tab, line feed and carriage return,
// which become codes; the backslash the event lines escape; the byte order mark, skipped at the start; the lone
// surrogates, which Node prints as U+FFFD; and between them the runs UTF-8 writes in one, two and three bytes. Each
// run's first and last unit, and the one on either side, are asked of the fork, so a run moved by a unit at either end
// changes a recorded answer. The other single units are held to Go alone.
var numericForkUnitRanges = [][2]int{
	{0x0, 0x0},
	{0x1, 0x8},
	{0x9, 0x9},
	{0xA, 0xA},
	{0xB, 0xC},
	{0xD, 0xD},
	{0xE, 0x5B},
	{0x5C, 0x5C},
	{0x5D, 0x7F},
	{0x80, 0x7FF},
	{0x800, 0xD7FF},
	{0xD800, 0xDBFF},
	{0xDC00, 0xDFFF},
	{0xE000, 0xFEFE},
	{0xFEFF, 0xFEFF},
	{0xFF00, 0xFFFF},
}

// numericForkSequenceLength is the longest of the special-unit sequences asked of the fork. Every pair and triple of
// NUL, tab, line feed, carriage return, byte order mark and A is asked: a carriage return before a line feed and after
// one, a byte order mark first and later, a tab after none, one and two other units. The 9,072 sequences of four and
// five units are held to Go alone, since the fork's events for them alone would be 9.9 MB.
const numericForkSequenceLength = 3

// numericForkCorpusFamilies are the families of the corpus's documents, the frozen audit document and each generator's
// prefix, and the first document of each is asked of the fork. Its answers turn on the document's units and lines,
// never on the Markdown they spell, so one document stands for its family. The frozen document is the small prose
// one: `GAPS.md`'s events alone would be 754 KB. A document's family is the longest of these its name starts with.
var numericForkCorpusFamilies = []string{
	"stage1/cohere/markdown_blocks/gaps/7_postfix_property.mutant.md",
	"generated/list/",
	"generated/heading/",
	"generated/block/",
	"generated/embedding/",
	"generated/embedded_",
	"generated/list-layout/",
	"generated/list-layout/edge/",
	"generated/quote-layout/",
	"generated/table-layout/",
	"generated/table-layout/edge/",
	"generated/code-layout/",
	"generated/code-layout/indent/",
	"generated/html-layout/",
	"generated/native-width/table/",
	"generated/structure/atx/",
	"generated/structure/setext/",
	"generated/root/ignore/",
	"generated/root/edge/",
	"generated/leaves/links/",
	"generated/leaves/edge/",
	"generated/whitespace/",
	"generated/whitespace/edge/",
}

// numericForkFamily is the family of the corpus document name, and "" when it is in none the fork is asked about.
func numericForkFamily(name string) string {
	family := ""
	for _, prefix := range numericForkCorpusFamilies {
		if strings.HasPrefix(name, prefix) && len(prefix) > len(family) {
			family = prefix
		}
	}
	return family
}

// numericForkRows is the rows of names, the numeric enumeration the chunks and tokenizer event families share, whose
// cases the fork is asked, in order: the empty case, the single units at numericForkUnitRanges' edges, the sequences
// through numericForkSequenceLength, every column case and the first document of each numericForkCorpusFamilies
// family. Every other case is held to Go alone. The fork's answers to all of them are far past a recording's file, its
// events for the single units alone 23 MB, and these still fail on each edge where the preprocessing and the tokenizer
// turn: each family's mutants are held to the recording on these cases.
func numericForkRows(test *testing.T, names []string) []int {
	test.Helper()
	units := map[string]bool{}
	for _, edge := range numericForkUnitRanges {
		for _, unit := range []int{edge[0] - 1, edge[0], edge[1], edge[1] + 1} {
			if unit >= 0 && unit <= 0xFFFF {
				units[fmt.Sprintf("unit/%d", unit)] = true
			}
		}
	}
	var rows []int
	asked := map[string]bool{}
	represented := map[string]bool{}
	for row, name := range names {
		keep := false
		switch {
		case name == "empty":
			keep = true
		case strings.HasPrefix(name, "unit/"):
			keep = units[name]
		case strings.HasPrefix(name, "sequence/"):
			length, _, _ := strings.Cut(strings.TrimPrefix(name, "sequence/"), "/")
			count, parseError := strconv.Atoi(length)
			if parseError != nil {
				test.Fatalf("the enumeration names a sequence %q, of no length", name)
			}
			keep = count <= numericForkSequenceLength
		case strings.HasPrefix(name, "columns/"):
			keep = true
		default:
			family := numericForkFamily(name)
			keep = family != "" && !represented[family]
			if keep {
				represented[family] = true
			}
		}
		if !keep {
			continue
		}
		if asked[name] {
			test.Fatalf("the fork is asked about two cases named %q", name)
		}
		asked[name] = true
		rows = append(rows, row)
	}
	for unit := range units {
		if !asked[unit] {
			test.Fatalf("the enumeration holds no %s, an edge the fork is asked", unit)
		}
	}
	for _, family := range numericForkCorpusFamilies {
		if !represented[family] {
			test.Fatalf("the enumeration holds no document of %s, a family the fork is asked about", family)
		}
	}
	return rows
}

// numericForkGroup is the group the fork's answer for the case name is recorded in.
func numericForkGroup(name string) string {
	switch {
	case name == "empty" || strings.HasPrefix(name, "unit/"):
		return "units"
	case strings.HasPrefix(name, "sequence/"):
		return "sequences"
	case strings.HasPrefix(name, "columns/"):
		return "columns"
	}
	return "corpus"
}

// numericForkQuestion is what the fork is asked about units, under options: the case's line of the numeric batch.
func numericForkQuestion(options string, units []uint16) fork_answers.Question {
	return fork_answers.Question{
		Options: options,
		Input:   strings.TrimSuffix(string(numericBatch([][]uint16{units})), "\n"),
	}
}

// numericForkAsked is every case of rows the fork is asked under options, by name, and its question, the set the
// recording is held to.
func numericForkAsked(options string, inputs [][]uint16, names []string, rows []int) map[string]fork_answers.Question {
	asked := map[string]fork_answers.Question{}
	for _, row := range rows {
		asked[names[row]] = numericForkQuestion(options, inputs[row])
	}
	return asked
}

// numericForkCompare holds observed, a side's line for each case of rows, to the fork's recorded answer under options,
// naming up to 20 cases where the two part.
func numericForkCompare(
	test *testing.T,
	recording *fork_answers.Recording,
	options string,
	inputs [][]uint16,
	names []string,
	rows []int,
	side string,
	observed func(row int) string,
) {
	test.Helper()
	parted := 0
	for _, row := range rows {
		answer, recorded := recording.Answer(names[row], numericForkQuestion(options, inputs[row]))
		if !recorded {
			// Answer has failed the test already, naming the case.
			continue
		}
		if answer.Matches(observed(row)) {
			continue
		}
		parted++
		if parted <= 20 {
			test.Errorf("%s (case id %d): %s is ours, and %s", names[row], row, side, answer.Against(observed(row)))
		}
	}
	if parted > 20 {
		test.Errorf("the fork's recorded answers and %s part on %d cases in all", side, parted)
	}
}

// numericForkCaught holds a mutant's line for each case of rows, observed, to the fork's recorded answer under options
// in the recording in directory, and fails the test when it matches every one: the cases the fork is asked must catch
// each mutant the whole enumeration catches.
func numericForkCaught(
	test *testing.T,
	directory string,
	options string,
	inputs [][]uint16,
	names []string,
	rows []int,
	observed []string,
) {
	test.Helper()
	recording := fork_answers.Open(test, directory)
	caught := 0
	first := ""
	for _, row := range rows {
		answer, recorded := recording.Answer(names[row], numericForkQuestion(options, inputs[row]))
		line := ""
		if row < len(observed) {
			line = observed[row]
		}
		if recorded && !answer.Matches(line) {
			if caught == 0 {
				first = names[row]
			}
			caught++
		}
	}
	if caught == 0 {
		test.Fatalf("survived on the %d cases the fork's recording answers", len(rows))
	}
	test.Logf("the fork's recording catches it on %d of its %d cases, first %q", caught, len(rows), first)
}

// numericForkRecord asks the fork's bundles in ADAMIC_FORK_BUNDLES, through script, about each case of rows, and
// records each answer under options into directory, which must be new.
func numericForkRecord(
	test *testing.T,
	script, options string,
	inputs [][]uint16,
	names []string,
	rows []int,
	directory string,
) {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := fork_answers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	asked := make([][]uint16, len(rows))
	for index, row := range rows {
		asked[index] = inputs[row]
	}
	cases := filepath.Join(test.TempDir(), "cases.txt")
	write(test, cases, numericBatch(asked))
	result := execute(test, nil, "node", script, bundles, cases)
	clean(test, script+" on the fork", result)
	lines := strings.Split(string(result.stdout), "\n")
	if len(lines) != len(rows)+1 || lines[len(rows)] != "" {
		test.Fatalf("%s printed %d lines for %d cases", script, len(lines)-1, len(rows))
	}
	for index, row := range rows {
		if recordError := recorder.Record(
			numericForkGroup(names[row]),
			names[row],
			numericForkQuestion(options, inputs[row]),
			fork_answers.Printed(lines[index]),
		); recordError != nil {
			test.Fatal(recordError)
		}
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("recorded the fork's answers through %s for %d cases into %s", script, len(rows), directory)
}
