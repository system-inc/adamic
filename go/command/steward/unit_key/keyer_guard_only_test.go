package unit_key

import (
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// guardOnlyMovedBy is wholeKeyMovedBy with inventoried as the compilers whose guard-only lines leave their
// consumers' keys, in place of InventoriedCompilers, which names the tree's own compilers and none of the fixture's.
func guardOnlyMovedBy(
	test *testing.T,
	policy Policy,
	inventoried []string,
	change map[string]string,
) []string {
	test.Helper()
	openKeyer := func(repository gate_fixture.Repository) *Keyer {
		keyer := wholeKeyOpen(test, repository, policy)
		keyer.inventoried = map[string]bool{}
		for _, compiler := range inventoried {
			keyer.inventoried[compiler] = true
		}
		return keyer
	}
	repository := wholeKeyRepository(test)
	before := wholeKeyResults(test, openKeyer(repository), wholeKeyShared())
	repository.Commit(change)
	after := wholeKeyResults(test, openKeyer(repository), wholeKeyShared())
	return wholeKeyMoved(before, after)
}

// A compiler's read its guard tests alone declare, a reads line both executors.txt files mark guard-only, moves the
// compiler's own unit and none of its consumers'. A read with no mark (a product test's, or non-test code's, which the
// generator never marks), a mark the candidate holds alone or the base alone, a mark of another mode, and a compiler
// the inventory hasn't read each keep the read in solo's key. Mutant: the join of every reads line put back, and solo
// moves for the marked read. Mutant: the candidate's mark read alone, and the candidate's mark drops solo's read.
// Mutant: the inventoried list ignored, and a compiler the inventory hasn't read leaves its consumers' keys.
func TestAUnitKeyLeavesOutAReadItsCompilersGuardTestsAloneDeclare(test *testing.T) {
	test.Parallel()
	const read = "reads mid shared/data.txt\n"
	const marked = read + "guard-only mid shared/data.txt\n"
	edit := map[string]string{"shared/data.txt": "shared data, edited\n"}
	for _, row := range []struct {
		name        string
		policy      Policy
		inventoried []string
		change      map[string]string
		want        []string
	}{
		{
			"a read the compiler's guard tests alone declare",
			Policy{
				BaseCompilerMap:    []byte(midIsSolosCompiler),
				BaseExecutors:      []byte(marked),
				CandidateExecutors: []byte(marked),
			},
			[]string{"mid"},
			edit,
			[]string{"mid"},
		},
		{
			"a read with no mark, as a product test or non-test code declares one",
			Policy{
				BaseCompilerMap:    []byte(midIsSolosCompiler),
				BaseExecutors:      []byte(read),
				CandidateExecutors: []byte(read),
			},
			[]string{"mid"},
			edit,
			[]string{"mid", "solo"},
		},
		{
			"a mark the candidate holds alone",
			Policy{
				BaseCompilerMap:    []byte(midIsSolosCompiler),
				BaseExecutors:      []byte(read),
				CandidateExecutors: []byte(marked),
			},
			[]string{"mid"},
			edit,
			[]string{"mid", "solo"},
		},
		{
			"a mark the base holds alone",
			Policy{
				BaseCompilerMap:    []byte(midIsSolosCompiler),
				BaseExecutors:      []byte(marked),
				CandidateExecutors: []byte(read),
			},
			[]string{"mid"},
			edit,
			[]string{"mid", "solo"},
		},
		{
			"a compiler the inventory hasn't read",
			Policy{
				BaseCompilerMap:    []byte(midIsSolosCompiler),
				BaseExecutors:      []byte(marked),
				CandidateExecutors: []byte(marked),
			},
			[]string{"lib"},
			edit,
			[]string{"mid", "solo"},
		},
		{
			"a paths line marked as a content line",
			Policy{
				BaseCompilerMap:    []byte(midIsSolosCompiler),
				BaseExecutors:      []byte("reads mid shared/*.txt paths\nguard-only mid shared/*.txt\n"),
				CandidateExecutors: []byte("reads mid shared/*.txt paths\nguard-only mid shared/*.txt\n"),
			},
			[]string{"mid"},
			map[string]string{"shared/more.txt": "more\n"},
			[]string{"mid", "solo"},
		},
		{
			"a paths line marked as one",
			Policy{
				BaseCompilerMap:    []byte(midIsSolosCompiler),
				BaseExecutors:      []byte("reads mid shared/*.txt paths\nguard-only mid shared/*.txt paths\n"),
				CandidateExecutors: []byte("reads mid shared/*.txt paths\nguard-only mid shared/*.txt paths\n"),
			},
			[]string{"mid"},
			map[string]string{"shared/more.txt": "more\n"},
			[]string{"mid"},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			moved := guardOnlyMovedBy(test, row.policy, row.inventoried, row.change)
			readsExpectList(test, "the packages whose key moved", moved, row.want)
		})
	}
}

// A package of ConsumersKeepingEveryLine keeps a line its compiler's guard tests alone declare, in its reads and as a
// set of its key, while every other consumer leaves it out. Mutant: the list unread, and the package on it loses the
// line.
func TestAConsumerThatKeepsEveryLineHoldsItsCompilersGuardOnlyReads(test *testing.T) {
	test.Parallel()
	const marked = "reads mid shared/* paths\nguard-only mid shared/* paths\n"
	for _, row := range []struct {
		name  string
		keeps string
		want  bool
	}{
		{"solo is on the list", "solo", true},
		{"another package is on the list", "top", false},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			repository := wholeKeyRepository(test)
			resultsNow := func() map[string]Result {
				keyer := wholeKeyOpen(test, repository, Policy{
					BaseCompilerMap:    []byte(midIsSolosCompiler),
					BaseExecutors:      []byte(marked),
					CandidateExecutors: []byte(marked),
				})
				keyer.inventoried = map[string]bool{"mid": true}
				keyer.keepsEveryLine = map[string]bool{row.keeps: true}
				return wholeKeyResults(test, keyer, wholeKeyShared())
			}
			before := resultsNow()
			if holds, rule := before["solo"].Sets.Holds("shared"); holds != row.want {
				test.Errorf("solo's key holds shared as a set %t (%s), want %t", holds, rule, row.want)
			}
			repository.Commit(map[string]string{"shared/more.txt": "more\n"})
			want := []string{"mid"}
			if row.want {
				want = []string{"mid", "solo"}
			}
			readsExpectList(test, "the packages whose key moved", wholeKeyMoved(before, resultsNow()), want)
		})
	}
}

// A line a consumer leaves out holds no folder as a set of its key either, so an audit names the consumer's listing of
// one, while the compiler's own unit holds it. Mutant: the sets taken from every line, those left out with them.
func TestAFolderALineTheConsumerDropsNamesIsNoSetOfItsKey(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(test, wholeKeyRepository(test), Policy{
		BaseCompilerMap:    []byte(midIsSolosCompiler),
		BaseExecutors:      []byte("reads mid shared/* paths\nguard-only mid shared/* paths\n"),
		CandidateExecutors: []byte("reads mid shared/* paths\nguard-only mid shared/* paths\n"),
	})
	keyer.inventoried = map[string]bool{"mid": true}
	results := wholeKeyResults(test, keyer, wholeKeyShared())
	for unit, want := range map[string]bool{"mid": true, "solo": false} {
		if holds, rule := results[unit].Sets.Holds("shared"); holds != want {
			test.Errorf("%s's key holds shared as a set %t (%s), want %t", unit, holds, rule, want)
		}
	}
}

// A guard-only line is read by the reads grammar, its mode and its errors as a reads line's, and marks the reads line
// of its package, path and kind without being one.
func TestAGuardOnlyLineMarksItsReadsLineWithoutBeingOne(test *testing.T) {
	test.Parallel()
	content := "reads go/a data/*\nguard-only go/a data/*\nguard-only go/a names/* paths\nguard-only go/b x/* bogus\n"
	got, entriesError := readsEntries("executors.txt", []byte(content))
	if entriesError != nil {
		test.Fatal(entriesError)
	}
	entry := got["go/a"]
	if len(entry.patterns) != 1 || len(entry.names) != 0 {
		test.Errorf("go/a's entry is %+v, want its one reads line and no read from a guard-only line", entry)
	}
	for _, mark := range []readsMark{{path: "data/*", kind: readsGlob}, {path: "names/*", kind: readsPaths}} {
		if !entry.guardOnly[mark] {
			test.Errorf("go/a's entry doesn't mark %+v", mark)
		}
	}
	if got["go/b"].grammarError == nil {
		test.Error("go/b's guard-only line with an unknown fourth word holds no error, want the line's error")
	}
}
