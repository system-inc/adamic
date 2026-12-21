package build_sites

import "testing"

// The paths a product's Inputs.Files is given are a site of their own, each a target: a build_cache.Inputs literal's
// Files, an assignment of a list, and an append to the field, which reads only what it appends. A path the walker
// can't read as a constant (one built from a parameter, a function result) is said in the site's Unknown, so it fails
// closed. An assignment that adds nothing, the field cloned into itself, is no site. Mutant: the appended paths read
// with the field's own value, and every append to it is unread ("a struct field").
func TestBuildSiteAProductsInputFilesAreItsTargets(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
import "slices"

func products(t *testing.T, mode string) {
	inputs := build_cache.Inputs{Name: "x", Files: []string{"a/one.txt", "a/data/"}} // LLiteral
	inputs.Files = slices.Clone(inputs.Files)
	inputs.Files = append(inputs.Files, "b/two.txt") // LAppend
	inputs.Files = append(inputs.Files, "c/"+mode+".txt") // LUnread
	inputs.Files = []string{"d/three.txt"} // LAssigned
	build_cache.Product(t, inputs, nil)
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	site := func(marker string, targets []Value, unknown string) Site {
		return Site{
			File:     "fixture.go",
			Line:     buildSiteLine(test, source, marker),
			Function: "products",
			Call:     "build_cache.Inputs.Files",
			Kind:     "Inputs",
			Targets:  targets,
			Unknown:  unknown,
		}
	}
	assertBuildSites(test, reading.Sites, []Site{
		site("LLiteral", knownSites("a/one.txt", "a/data/"), ""),
		site("LAppend", knownSites("b/two.txt"), ""),
		site("LUnread", []Value{unreadSite("partly a parameter")}, "a product input is partly a parameter"),
		site("LAssigned", knownSites("d/three.txt"), ""),
	})
}

// A `.Files` assignment in a file that doesn't import build_cache gives no product anything, so it's no site.
func TestBuildSiteAFilesFieldOutsideBuildCachesFilesIsNoSite(test *testing.T) {
	test.Parallel()
	source := `package fixture

type listing struct{ Files []string }

func list() listing {
	var held listing
	held.Files = append(held.Files, "a/one.txt")
	return held
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, nil)
}
