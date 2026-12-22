package build_floor

import (
	"slices"
	"testing"
)

// A list another package writes out is held to the key path by path, as if the recipe had written it: the unit is
// narrow while its key reads every path, and wide naming the one it doesn't. Editing the list changes neither the
// recipe nor what the baseline holds, so a path the key reads added to it keeps the unit narrow. Mutants: an imported
// package's lists not kept, and every row is wide for a list it can't read; the inputs judged covered whatever they
// name, and the last row is narrow.
func TestAListAnotherPackageReturnsIsHeldToTheKey(test *testing.T) {
	test.Parallel()
	source := floorSource(
		[]string{floorModule + "/listed"},
		`build_cache.Product(test, build_cache.Inputs{Name: "x", Files: listed.Files()}, nil) // LInputs`,
	)
	for _, row := range []struct {
		name  string
		files string
		why   string
	}{
		{name: "every path read", files: `"b/one.txt"`},
		{name: "one more path the key reads", files: `"b/one.txt", "b/two.txt"`},
		{name: "one more path the key doesn't", files: `"b/one.txt", "c/three.txt"`, why: "the input c/three.txt"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			verdict := floorJudge(test, floorFiles(source, map[string]string{
				"listed/listed.go": "package listed\n\nvar files = []string{" + row.files + "}\n\n" +
					"func Files() []string { return append([]string{}, files...) }\n",
				"b/one.txt":   "one\n",
				"b/two.txt":   "two\n",
				"c/three.txt": "three\n",
			}), floorUnit([]string{"listed/listed.go"}, "b/one.txt", "b/two.txt"))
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

// The tree tracks a submodule as one path and nothing inside it, so a product input there is held by the submodule's
// commit in the key, or as a file whose content the key holds. A folder of it is held by the commit alone: the key can
// hold every file the folder has today and none that joins it. Mutant: a path below a tracked one taken for a path no
// file sits at, and both wide rows are narrow.
func TestAProductInputInsideASubmoduleIsHeldByItsCommitOrItsContent(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name     string
		input    string
		reads    []string
		gitlinks []string
		wide     bool
	}{
		{name: "a folder, the submodule's commit held", input: "vendor/sub/lists", gitlinks: []string{"vendor/sub"}},
		{name: "a file whose content the key holds", input: "vendor/sub/lists/one.txt", reads: []string{
			"vendor/sub/lists/one.txt",
		}},
		{name: "a folder whose one file the key holds", input: "vendor/sub/lists", reads: []string{
			"vendor/sub/lists/one.txt",
		}, wide: true},
		{name: "a file the key doesn't hold", input: "vendor/sub/lists/one.txt", wide: true},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := floorTestSource(
				`build_cache.Product(test, build_cache.Inputs{Files: []string{"` + row.input + `"}}, nil) // LInputs`,
			)
			checkout := floorCheckout(test, floorFiles(source, map[string]string{"vendor/sub/lists/one.txt": "one\n"}))
			index := slices.Index(checkout.Tracked, "vendor/sub/lists/one.txt")
			checkout.Tracked[index] = "vendor/sub"
			unit := floorUnit(nil, row.reads...)
			unit.Gitlinks = row.gitlinks
			verdict := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
			wants := []floorWideWant{}
			if row.wide {
				wants = append(wants, floorWideWant{
					marker:   "LInputs",
					call:     "build_cache.Inputs.Files",
					whyParts: []string{"the input " + row.input + ", which its key doesn't read"},
				})
			}
			assertFloorWide(test, verdict, source, wants...)
		})
	}
}
