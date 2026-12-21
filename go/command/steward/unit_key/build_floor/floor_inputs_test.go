package build_floor

import "testing"

// Each path a test gives a product's Inputs.Files must sit in the unit's key, a file or every tracked file under a
// directory: the product is built from them, and the unit reads them through it. A path the key reads, or one of the
// unit's own closure, keys nothing; one it doesn't keys the unit wide, naming the file; a directory with one file the
// key doesn't read is wide for that file. Mutant: the inputs judged covered whatever they name, and the unread paths
// pass. Mutant: the Inputs site not walked, and nothing is wide.
func TestAProductInputTheKeyDoesntReadKeysTheUnitWide(test *testing.T) {
	test.Parallel()
	more := map[string]string{"b/one.txt": "one\n", "b/two.txt": "two\n", "c/three.txt": "three\n"}
	for _, row := range []struct {
		name  string
		files string
		reads []string
		why   string
	}{
		{name: "a file the key reads", files: `"b/one.txt"`, reads: []string{"b/one.txt"}},
		{name: "a file of the unit's own closure", files: `"a/a.go"`},
		{name: "a file the key doesn't read", files: `"c/three.txt"`, why: "the input c/three.txt"},
		{name: "a directory the key reads whole", files: `"b/"`, reads: []string{"b/one.txt", "b/two.txt"}},
		{
			name:  "a directory with a file the key doesn't read",
			files: `"b/"`,
			reads: []string{"b/one.txt"},
			why:   "the input b/two.txt",
		},
		{name: "a path no file sits at", files: `"d/nothing.txt"`},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := floorTestSource(
				`inputs := build_cache.Inputs{Name: "x", Files: []string{` + row.files + `}} // LInputs`,
				`build_cache.Product(test, inputs, nil)`,
			)
			verdict := floorJudge(test, floorFiles(source, more), floorUnit(nil, row.reads...))
			wants := []floorWideWant{}
			if row.why != "" {
				wants = append(wants, floorWideWant{
					marker:   "LInputs",
					call:     "build_cache.Inputs.Files",
					whyParts: []string{"it gives a product " + row.why + ", which its key doesn't read"},
				})
			}
			assertFloorWide(test, verdict, source, wants...)
			assertFloorLists(test, verdict, 0, nil, nil)
		})
	}
}

// A product input the walker can't read as a constant fails closed: it keys the unit wide until the baseline holds the
// site as residue, and then it is shadowed, never covered. Mutant: an unread input judged covered, and the site keys
// nothing without the baseline.
func TestAProductInputTheWalkerCantReadIsResidue(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`inputs := build_cache.Inputs{Name: "x"}`,
		`inputs.Files = append(inputs.Files, "b/"+os.Getenv("NAME")) // LInputs`,
		`build_cache.Product(test, inputs, nil)`,
	)
	checkout := floorCheckout(test, floorFiles(source, map[string]string{"b/one.txt": "one\n"}))
	unit := floorUnit(nil, "b/one.txt")
	empty := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
	assertFloorWide(test, empty, source, floorWideWant{
		marker:   "LInputs",
		call:     "build_cache.Inputs.Files",
		whyParts: []string{"unread: a product input is a function result", "baseline doesn't hold"},
	})
	holding := floorBaseline(test, floorBaselineFile(test, []siteName{floorSiteName(empty.Wide[0])}, nil))
	shadowed := New(checkout, holding).Judge(unit)
	assertFloorWide(test, shadowed, source)
	assertFloorLists(test, shadowed, 1, nil, nil)
}
