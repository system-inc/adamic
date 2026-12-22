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

// A build_cache.Inputs literal that names no field is a site it can't read, whatever its list holds: go vet refuses one
// where the tree is vetted, and the walker never reads its paths as none. So is one that leaves its type out, in a
// slice, an array, a map or a list of pointers, and a keyed one written there gives its Files as any other. An array of
// two Inputs variables, a map's key and a literal of no fields at all are no site. Mutants: a literal that names no
// field passed over, and every such site is missing; a literal's own type read alone, and those that leave it out are
// missing; the pointer kept, and the one in the list of pointers is missing; a map's key read as its value, and it is a
// site.
func TestBuildSiteAProductsInputsThatNameNoFieldAreUnread(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
var held = build_cache.Inputs{"x", []string{"a/one.txt"}, nil, nil, nil} // LPackage

func products(t *testing.T, first, second build_cache.Inputs) {
	inputs := build_cache.Inputs{"x", []string{"a/one.txt"}, nil, nil, nil} // LLiteral
	listed := []build_cache.Inputs{
		{"x", []string{"a/one.txt"}, nil, nil, nil}, // LSlice
		{Name: "x", Files: []string{"b/two.txt"}}, // LKeyed
	}
	pointed := []*build_cache.Inputs{
		{"x", nil, nil, nil, nil}, // LPointer
	}
	named := map[point]build_cache.Inputs{
		{1, 2}: {"x", nil, nil, nil, nil}, // LMap
	}
	pairs := [][2]build_cache.Inputs{{first, second}}
	build_cache.Product(t, build_cache.Inputs{}, nil)
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	site := func(marker, function string, targets []Value, unknown string) Site {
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
	const unread = "the product's files aren't a list it reads"
	assertBuildSites(test, reading.Sites, []Site{
		site("LPackage", "", nil, unread),
		site("LLiteral", "products", nil, unread),
		site("LSlice", "products", nil, unread),
		site("LKeyed", "products", knownSites("b/two.txt"), ""),
		site("LPointer", "products", nil, unread),
		site("LMap", "products", nil, unread),
	})
}

// A declared type whose literals can give a product its Files with build_cache.Inputs nowhere in them is a site the
// walker can't read, at its declaration: Inputs under another name, a list, an array, a map or a pointer of them, and a
// struct that embeds them or a pointer to them, in the package or in a function. A struct with a named field of them is
// none, since a literal in that field writes the type, and neither is a list of anything else. Mutants: the declaration
// passed over, and every site is missing; the package's own declarations uncollected, and only the function's is a
// site; the map and the pointer unread, and those that hold Inputs through one are missing; an embedded field unread,
// and both structs that embed them are missing; a named field read as an embedded one, and its struct is a site.
func TestBuildSiteATypeOfAProductsInputsIsUnreadWhereItsDeclared(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
type list []build_cache.Inputs // LList

type (
	renamed = build_cache.Inputs // LAlias
	defined build_cache.Inputs // LDefined
	named map[string][2]*build_cache.Inputs // LNamed
	embedded struct{ build_cache.Inputs } // LEmbedded
	pointing struct{ name string; *build_cache.Inputs } // LPointing
	fields struct{ inputs []build_cache.Inputs }
	names []string
)

func products(t *testing.T) {
	type local []*build_cache.Inputs // LLocal
	build_cache.Product(t, list{{Name: "x", Files: []string{"a/one.txt"}}}[0], nil)
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	site := func(marker, function string) Site {
		return Site{
			File:     "fixture.go",
			Line:     buildSiteLine(test, source, marker),
			Function: function,
			Call:     "build_cache.Inputs.Files",
			Kind:     "Inputs",
			Unknown:  "the product's files aren't a list it reads",
		}
	}
	assertBuildSites(test, reading.Sites, []Site{
		site("LList", ""),
		site("LAlias", ""),
		site("LDefined", ""),
		site("LNamed", ""),
		site("LEmbedded", ""),
		site("LPointing", ""),
		site("LLocal", "products"),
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
