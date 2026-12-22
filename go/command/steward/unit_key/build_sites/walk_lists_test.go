package build_sites

import (
	"strings"
	"testing"
)

// inputsSite is the site of a product's Files on the line of source marker sits on, in function.
func inputsSite(test *testing.T, source, marker, function string, targets []Value, unknown string) Site {
	test.Helper()
	return Site{
		File:     "fixture.go",
		Line:     buildSiteLine(test, source, marker),
		Function: function,
		Call:     "build_cache.Inputs.Files",
		Kind:     "Inputs",
		Targets:  targets,
		Unknown:  unknown,
	}
}

// A list a package writes out once is read wherever a product's Files name it: a function that only returns it, the
// package's own or an imported one's, a package variable nothing changes, one made from another, and any of them
// cloned, joined or appended to. Mutants: the package's own function's list never read, and LOwn and LJoined are
// unread; an imported package's not kept in its reading, and LImported, LAppended and LJoined are; slices.Concat
// unread, and LJoined is; a package variable never read, and every site but LOwn is.
func TestBuildSiteAListWrittenOutOnceIsReadWhereItsNamed(test *testing.T) {
	test.Parallel()
	listed, walkError := Walk("example.com/listed", map[string][]byte{"listed.go": []byte(`package listed

import "slices"

const folder = "l/"

var files = []string{folder + "one.txt", "l/two.txt"}

func Files() []string { return slices.Clone(files) }
`)}, nil)
	if walkError != nil {
		test.Fatal(walkError)
	}
	source := "package fixture\n\n" + buildSiteFixtureImports + `
import (
	"slices"

	"example.com/listed"
)

var code = []string{"a/one.txt", "a/two.txt"}

var more = slices.Concat(code, []string{"b/three.txt"})

func own() []string {
	return []string{"c/four.txt"}
}

func products(t *testing.T) {
	inputs := build_cache.Inputs{Files: listed.Files()} // LImported
	inputs.Files = own() // LOwn
	inputs.Files = slices.Clone(code) // LVariable
	inputs.Files = append(listed.Files(), "d/five.txt") // LAppended
	inputs.Files = slices.Concat(listed.Files(), more, own()) // LJoined
	inputs.Files = append(inputs.Files, code...) // LSpread
	for _, path := range code {
		t.Log(path, len(code), slices.Contains(code, path))
	}
	build_cache.Product(t, inputs, nil)
}
`
	reading := walkBuildSiteFixture(test, source, map[string]*Reading{"example.com/listed": listed})
	site := func(marker string, texts ...string) Site {
		return inputsSite(test, source, marker, "products", knownSites(texts...), "")
	}
	assertBuildSites(test, reading.Sites, []Site{
		site("LImported", "l/one.txt", "l/two.txt"),
		site("LOwn", "c/four.txt"),
		site("LVariable", "a/one.txt", "a/two.txt"),
		site("LAppended", "l/one.txt", "l/two.txt", "d/five.txt"),
		site("LJoined", "l/one.txt", "l/two.txt", "a/one.txt", "a/two.txt", "b/three.txt", "c/four.txt"),
		site("LSpread", "a/one.txt", "a/two.txt"),
	})
}

// A package variable is read only while nothing in its package can change it: any use but a reading one leaves every
// site that names it unread. Mutants: the uses of a variable not asked about, and every row reads its list but the
// exported one, the one whose address is taken, and the two given a list twice, by an assignment and by append; an
// exported variable read as any other, and its row does; the list append adds to counted as read, and its row does.
func TestBuildSiteAPackageListSomethingCanChangeIsUnread(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name     string
		variable string
		more     string
	}{
		{name: "an element assigned", more: `func change() { code[0] = "b/two.txt" }`},
		{name: "given a list twice", more: `func change() { code = []string{"b/two.txt"} }`},
		{name: "appended to", more: `func change() { code = append(code, "b/two.txt") }`},
		{name: "its address taken", more: `func change() *[]string { return &code }`},
		{name: "an element's address taken", more: `func change() *string { return &code[0] }`},
		{name: "sliced", more: `func change() []string { return append(code[:0], "b/two.txt") }`},
		{name: "under another name", more: `func change() { other := code; other[0] = "b/two.txt" }`},
		{name: "under another package name", more: `var Other = code`},
		{name: "returned", more: `func change() []string { return code }`},
		{
			name: "the list append adds to",
			more: `func change() []string { return append(code, own...) }; var own []string`,
		},
		{name: "handed to a function", more: `func change() { sort.Strings(code) }`},
		{name: "copied over", more: `func change() { copy(code, []string{"b/two.txt"}) }`},
		{name: "handed to a function named for a builtin", more: `func change() { len := os.Clearenv; len(code) }`},
		{name: "sharing its name with a local", more: `func change() { code := []string{}; code[0] = "" }`},
		{name: "exported", variable: "Code"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			variable := row.variable
			if variable == "" {
				variable = "code"
			}
			source := "package fixture\n\n" + buildSiteFixtureImports + `
import "slices"

var ` + variable + ` = []string{"a/one.txt"}

` + row.more + `

func products(t *testing.T) {
	build_cache.Product(t, build_cache.Inputs{Files: slices.Clone(` + variable + `)}, nil) // LInputs
}
`
			reading := walkBuildSiteFixture(test, source, nil)
			assertBuildSites(test, reading.Sites, []Site{
				inputsSite(test, source, "LInputs", "products", nil, "the product's files aren't a list it reads"),
			})
		})
	}
}

// A function's list is read only when returning one of constants is all the function does. Mutants: a function with
// more than its return read by its last statement, and the rows with a statement before it and a choice read a list;
// one with a parameter read, and its row does; one defined twice read by the first, and its row does; a list with an
// element that isn't constant kept, and its row says which element and not that the function's list is unread.
func TestBuildSiteAFunctionThatDoesMoreThanReturnAListIsUnread(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name     string
		function string
		call     string
	}{
		{
			name:     "a statement before it",
			function: `func files() []string { os.Clearenv(); return []string{"a"} }`,
		},
		{
			name:     "a choice",
			function: `func files() []string { if len(os.Args) > 1 { return nil }; return []string{"a"} }`,
		},
		{
			name:     "a parameter",
			function: `func files(names ...string) []string { return []string{"a"} }`,
		},
		{name: "an element read at run time", function: `func files() []string { return []string{os.Getenv("A")} }`},
		{name: "itself", function: `func files() []string { return append(files(), "a") }`},
		{name: "a second result", function: `func files() ([]string, error) { return []string{"a"}, nil }`},
		{
			name:     "a method",
			function: `type held struct{}; func (held) files() []string { return []string{"a"} }`,
			call:     "held{}.files()",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			call := row.call
			if call == "" {
				call = "files()"
			}
			source := "package fixture\n\n" + buildSiteFixtureImports + `
` + row.function + `

func products(t *testing.T) {
	build_cache.Product(t, build_cache.Inputs{Files: ` + call + `}, nil) // LInputs
}
`
			reading := walkBuildSiteFixture(test, source, nil)
			assertBuildSites(test, reading.Sites, []Site{
				inputsSite(test, source, "LInputs", "products", nil, "the product's files aren't a list it reads"),
			})
		})
	}
	// Two files under two build constraints can each define a function, and which one a build compiles is the build's.
	test.Run("defined twice", func(test *testing.T) {
		test.Parallel()
		source := "package fixture\n\n" + buildSiteFixtureImports + `
func products(t *testing.T) {
	build_cache.Product(t, build_cache.Inputs{Files: files()}, nil) // LInputs
}
`
		reading, walkError := Walk("example.com/fixture", map[string][]byte{
			"fixture.go": []byte(source),
			"linux.go":   []byte("package fixture\n\nfunc files() []string { return []string{\"a\"} }\n"),
			"other.go":   []byte("package fixture\n\nfunc files() []string { return []string{\"b\"} }\n"),
		}, nil)
		if walkError != nil {
			test.Fatal(walkError)
		}
		assertBuildSites(test, reading.Sites, []Site{
			inputsSite(test, source, "LInputs", "products", nil, "the product's files aren't a list it reads"),
		})
		if len(reading.Lists) != 0 {
			test.Errorf("the reading holds the lists %v, want none", reading.Lists)
		}
	})
}

// A directory can hold a file of another package, left out by a build constraint. A function both define is in no
// reading, since which one an import means isn't the walker's to say, and one only a test's package defines is in none
// either: nothing imports it. Mutant: the other package not asked, and the reading holds shared's list.
func TestAReadingHoldsOnlyTheListsAnImportCanMean(test *testing.T) {
	test.Parallel()
	reading, walkError := Walk("example.com/fixture", map[string][]byte{
		"fixture.go": []byte("package fixture\n\nfunc shared() []string { return []string{\"a\"} }\n" +
			"func only() []string { return []string{\"b\"} }\n"),
		"generate.go": []byte("package main\n\nfunc shared() []string { return []string{\"c\"} }\n"),
		"outer_test.go": []byte(
			"package fixture_test\n\nfunc tests() []string { return []string{\"d\"} }\n",
		),
	}, nil)
	if walkError != nil {
		test.Fatal(walkError)
	}
	if len(reading.Lists) != 1 || strings.Join(reading.Lists["only"], " ") != "b" {
		test.Errorf("the reading holds the lists %v, want only's alone", reading.Lists)
	}
}

// A list with an element assigned after it's made isn't the list it was made as: a local's is unread, and an element of
// a product's own Files is a site no list names, whether it's assigned, copied over, or in a slice of them. Mutants: a
// local's element assigned and not asked about, and LLocal and LCopied read a/one.txt; an element of Files passed over,
// and its three sites are missing.
func TestBuildSiteAListWithAnElementAssignedIsUnread(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func products(t *testing.T) {
	files := []string{"a/one.txt"}
	files[0] = "b/two.txt"
	copied := []string{"a/one.txt"}
	copy(copied, []string{"b/two.txt"})
	inputs := build_cache.Inputs{Files: files} // LLocal
	inputs.Files = copied // LCopied
	inputs.Files[0] = "b/two.txt" // LElement
	inputs.Files[1:][0] = "b/two.txt" // LSliced
	copy(inputs.Files, []string{"b/two.txt"}) // LOver
	build_cache.Product(t, inputs, nil)
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	sites := []Site{}
	for _, marker := range []string{"LLocal", "LCopied", "LElement", "LSliced", "LOver"} {
		sites = append(
			sites,
			inputsSite(test, source, marker, "products", nil, "the product's files aren't a list it reads"),
		)
	}
	assertBuildSites(test, reading.Sites, sites)
}

// The Files of a go build's inputs add none where a recipe adds to them: the build that lists them is its own site. The
// Files of anything else are unread there: another function's result, a local given its inputs twice, a parameter's.
// Mutants: the Files of a go build's inputs unread, and LBuilt is; any local's Files taken for a go build's, and
// LHelper reads b/two.txt alone.
func TestBuildSiteAGoBuildsFilesAddNoneWhereTheyreNamed(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func products(t *testing.T, given build_cache.Inputs) {
	built, _ := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil) // LBuild
	built.Files = append(append([]string{}, built.Files...), "a/one.txt") // LBuilt
	helped, _ := helper()
	helped.Files = append(append([]string{}, helped.Files...), "b/two.txt") // LHelper
	twice, _ := build_cache.GoInputs("adamic", "./go/command/adamic", nil, nil) // LFirst
	twice, _ = helper()
	twice.Files = append(append([]string{}, twice.Files...), "c/three.txt") // LTwice
	given.Files = append(append([]string{}, given.Files...), "d/four.txt") // LGiven
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	build := func(marker, call string) Site {
		return Site{
			File:     "fixture.go",
			Line:     buildSiteLine(test, source, marker),
			Function: "products",
			Call:     call,
			Kind:     "Build",
			Module:   knownSite(""),
			Targets:  knownSites("./go/command/adamic"),
		}
	}
	const unread = "the product's files aren't a list it reads"
	assertBuildSites(test, reading.Sites, []Site{
		build("LBuild", "build_cache.GoBuildInInputs"),
		inputsSite(test, source, "LBuilt", "products", knownSites("a/one.txt"), ""),
		inputsSite(test, source, "LHelper", "products", knownSites("b/two.txt"), unread),
		build("LFirst", "build_cache.GoInputs"),
		inputsSite(test, source, "LTwice", "products", knownSites("c/three.txt"), unread),
		inputsSite(test, source, "LGiven", "products", knownSites("d/four.txt"), unread),
	})
}
