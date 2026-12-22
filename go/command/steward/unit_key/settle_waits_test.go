package unit_key

import (
	"maps"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
)

// A unit's key holds, as it holds a compiler, each package whose product tests its settle waits on by the product
// order: its own product tests' waits and its compilers', however far, from the base's order and the candidate's
// together. An edit of other, which no unit imports, moves exactly the units whose settle reaches it. Mutants: the
// derived join taken out, and no row moves; the waits followed from every unit, not only the ones that settle the
// waiting test, and mid, top, runner and viarunner move too.
func TestAUnitKeyHoldsThePackagesItsSettleWaitsOn(test *testing.T) {
	test.Parallel()
	const soloWaitsOnOther = `{"version":1,"waits":{"solo TestProduct_Own":["other TestProduct_Built"]}}`
	edit := map[string]string{"other/other.go": wholeKeySource("other", "edited")}
	for _, row := range []struct {
		name   string
		policy Policy
		want   []string
	}{
		{"no product order", Policy{}, []string{}},
		{
			"its own product test's wait, in the candidate's order",
			Policy{CandidateProductOrder: []byte(soloWaitsOnOther)},
			[]string{"solo"},
		},
		{
			"its own product test's wait, in the base's order alone",
			Policy{BaseProductOrder: []byte(soloWaitsOnOther)},
			[]string{"solo"},
		},
		{
			"a wait of its compiler's product test, and the wait of the test that brings in",
			Policy{
				BaseCompilerMap: []byte(`{"version":1,"packages":{"solo":["compiler"]}}`),
				CandidateProductOrder: []byte(`{"version":1,"waits":{` +
					`"compiler TestProduct_Archive":["lib TestProduct_Corpus"],` +
					`"lib TestProduct_Corpus":["other TestProduct_Built"]}}`),
			},
			[]string{"lib", "solo"},
		},
		{
			"a wait into a directory that is no package",
			Policy{
				CandidateProductOrder: []byte(`{"version":1,"waits":{"solo TestProduct_Own":["gone TestProduct_X"]}}`),
			},
			[]string{},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			moved := wholeKeyMovedBy(test, row.policy, wholeKeyShared(), edit)
			readsExpectList(test, "the packages whose key moved", moved, row.want)
		})
	}
}

// A wait the candidate's product order adds moves the key of each unit whose settle it reaches, and no other, on the
// same tree: a change can't wait on a product without its consumers' keys holding the package. Mutant: the
// candidate's order unread, and nothing moves.
func TestAWaitTheCandidateAddsMovesTheUnitsThatWaitOnIt(test *testing.T) {
	test.Parallel()
	repository := wholeKeyRepository(test)
	const base = `{"version":1,"waits":{}}`
	without := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{
		BaseProductOrder:      []byte(base),
		CandidateProductOrder: []byte(base),
	}), wholeKeyShared())
	with := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{
		BaseProductOrder:      []byte(base),
		CandidateProductOrder: []byte(`{"version":1,"waits":{"mid TestProduct_Own":["other TestProduct_Built"]}}`),
	}), wholeKeyShared())
	readsExpectList(test, "the packages whose key moved", wholeKeyMoved(without, with), []string{"mid"})
}

// A product order that isn't the order's JSON, or names a test or a wait spelled other than `<package>
// TestProduct_<name>`, refuses the keyer from either side, as the settle refuses a wait it can't read.
func TestAnOpenRefusesAProductOrderItCantRead(test *testing.T) {
	test.Parallel()
	repository := wholeKeyRepository(test)
	for _, policy := range []Policy{
		{BaseProductOrder: []byte("{")},
		{CandidateProductOrder: []byte(`{"waits":[]}`)},
		{CandidateProductOrder: []byte(`{"waits":{"solo TestOwn":[]}}`)},
		{BaseProductOrder: []byte(`{"waits":{"solo TestProduct_Own":["../other TestProduct_Built"]}}`)},
	} {
		if keyer, openError := Open(repository.Root, closure.RunCommand, policy); openError == nil {
			test.Errorf("Open(%+v) opened %v, want an error for a product order it can't read", policy, keyer)
		}
	}
}

// The directories a wait can bring in are the tree's own packages, each once, with or without tests: never a package
// of the standard library or another module, nor a test variant. Mutants: the listing's other packages kept, and Open
// refuses on the standard library's; the test variants kept, and "lib [example.test/m/lib.test]" is one.
func TestTheDirectoriesAWaitCanNameAreTheTreesPackages(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(test, wholeKeyRepository(test), Policy{})
	readsExpectList(
		test,
		"the directories a wait can name",
		slices.Sorted(maps.Keys(keyer.directories)),
		[]string{"compiler", "lib", "mid", "other", "runner", "solo", "top", "viarunner"},
	)
}
