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
				`inputs := build_cache.Inputs{Name: "x", Files: []string{`+row.files+`}} // LInputs`,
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
// site in its own class, productInputSites, and then it is held, never shadowed or covered: it keys nothing and holds
// the unit from reuse. The class stands alone both ways: the same row in sites keys wide, and a site of another kind
// in productInputSites keys wide. Mutants: an unread input judged covered, and the site keys nothing without the
// baseline; the class ignored, and the row in sites shadows; the class never read, and the row in productInputSites
// keys wide; the class holding any kind, and the unread git run in productInputSites is held; the class routed
// through Shadowed, and the held site is shadowed, so its unit reuses.
func TestAProductInputTheWalkerCantReadIsResidueInItsOwnClass(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`inputs := build_cache.Inputs{Name: "x"}`,
		`inputs.Files = append(inputs.Files, "b/"+os.Getenv("NAME")) // LInputs`,
		`build_cache.Product(test, inputs, nil)`,
	)
	checkout := floorCheckout(test, floorFiles(source, map[string]string{"b/one.txt": "one\n"}))
	unit := floorUnit(nil, "b/one.txt")
	want := floorWideWant{
		marker:   "LInputs",
		call:     "build_cache.Inputs.Files",
		whyParts: []string{"unread: a product input is a function result", "baseline doesn't hold"},
	}
	empty := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
	assertFloorWide(test, empty, source, want)
	name := floorSiteName(empty.Wide[0])
	inClass := New(checkout, floorBaseline(test, floorClassFile(test, "productInputSites", name))).Judge(unit)
	assertFloorWide(test, inClass, source)
	assertFloorLists(test, inClass, 0, nil, nil)
	if len(inClass.Held) != 1 || floorSiteName(inClass.Held[0]) != name {
		test.Errorf("held %v, want the one product input site %+v", inClass.Held, name)
	}
	inSites := New(checkout, floorBaseline(test, floorClassFile(test, "sites", name))).Judge(unit)
	assertFloorWide(test, inSites, source, want)
	assertFloorLists(test, inSites, 0, nil, nil)
	if len(inSites.Held) != 0 {
		test.Errorf("a row in sites holds %v, want nothing held", inSites.Held)
	}

	general := floorTestSource(`exec.Command("git", "-C", os.Getenv("REPOSITORY"), "status").Run() // LTool`)
	generalCheckout := floorCheckout(test, floorFiles(general, nil))
	generalWant := floorWideWant{
		marker:   "LTool",
		call:     "exec.Command",
		whyParts: []string{"git's argument unread", "baseline doesn't hold"},
	}
	generalEmpty := New(generalCheckout, floorBaseline(test, `{}`)).Judge(floorUnit(nil))
	assertFloorWide(test, generalEmpty, general, generalWant)
	generalName := floorSiteName(generalEmpty.Wide[0])
	generalInClass := New(
		generalCheckout,
		floorBaseline(test, floorClassFile(test, "productInputSites", generalName)),
	).Judge(floorUnit(nil))
	assertFloorWide(test, generalInClass, general, generalWant)
	assertFloorLists(test, generalInClass, 0, nil, nil)
	if len(generalInClass.Held) != 0 {
		test.Errorf("a general site in productInputSites is held, %v, want it wide", generalInClass.Held)
	}
}

// A product input the floor reads whole keys wide when its key doesn't hold it, even with its site in
// productInputSites: the class holds only what the floor can't read, never a read it can see the key miss. Mutant:
// the class asked before a read whole site keys wide, and the site is held.
func TestAProductInputTheFloorReadsIsWideWhateverTheClassHolds(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`inputs := build_cache.Inputs{Name: "x", Files: []string{"c/three.txt"}} // LInputs`,
		`build_cache.Product(test, inputs, nil)`,
	)
	checkout := floorCheckout(test, floorFiles(source, map[string]string{"c/three.txt": "three\n"}))
	unit := floorUnit(nil)
	want := floorWideWant{
		marker:   "LInputs",
		call:     "build_cache.Inputs.Files",
		whyParts: []string{"the input c/three.txt"},
	}
	empty := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
	assertFloorWide(test, empty, source, want)
	name := floorSiteName(empty.Wide[0])
	inClass := New(checkout, floorBaseline(test, floorClassFile(test, "productInputSites", name))).Judge(unit)
	assertFloorWide(test, inClass, source, want)
	if len(inClass.Held) != 0 || len(inClass.Shadowed) != 0 {
		test.Errorf("a read whole input in productInputSites is held %v and shadowed %v, want it wide",
			inClass.Held, inClass.Shadowed)
	}
}

// A product's inputs that name no field key the unit wide, even where the key reads the path they give: the floor can't
// read them, and never takes them for a product with no files. So does a declared list of Inputs, whose literals leave
// the type out. Mutants: the walker passing over a literal that names no field, and its rows aren't wide; the walker
// passing over the declaration, and its row isn't.
func TestAProductsInputsThatNameNoFieldKeyTheUnitWide(test *testing.T) {
	test.Parallel()
	for _, statement := range []string{
		`build_cache.Product(test, build_cache.Inputs{"x", []string{"b/one.txt"}, nil, nil, nil}, nil)`,
		`build_cache.Product(test, []build_cache.Inputs{{"x", []string{"b/one.txt"}, nil, nil, nil}}[0], nil)`,
		`type list []build_cache.Inputs; build_cache.Product(test, list{{Files: []string{"b/one.txt"}}}[0], nil)`,
	} {
		source := floorTestSource(statement + " // LInputs")
		files := floorFiles(source, map[string]string{"b/one.txt": "one\n"})
		verdict := floorJudge(test, files, floorUnit(nil, "b/one.txt"))
		assertFloorWide(test, verdict, source, floorWideWant{
			marker:   "LInputs",
			call:     "build_cache.Inputs.Files",
			whyParts: []string{"unread: the product's files aren't a list it reads", "baseline doesn't hold"},
		})
		assertFloorLists(test, verdict, 0, nil, nil)
	}
}
