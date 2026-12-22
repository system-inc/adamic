package build_floor

import (
	"reflect"
	"strings"
	"testing"
)

// orderFiles are a fixture whose package a is tested from outside it, by a_test, with the help of b, which imports a:
// no import cycle to go, which builds b against a without its tests. b.Build builds the package it's handed, and a's
// test hands it c, which its key doesn't hold.
func orderFiles() (map[string]string, string) {
	source := "package a_test\n\nimport (\n\t\"testing\"\n\n\t\"" + floorModule + "/b\"\n)\n\n" +
		"func TestFloor(test *testing.T) {\n\tb.Build(test, \"./c\") // LBuild\n}\n"
	return floorFiles(source, map[string]string{
		"b/b.go": "package b\n\nimport (\n\t\"testing\"\n\n\t\"" + floorModule + "/a\"\n" +
			"\t\"github.com/system-inc/adamic/go/compiler/build_cache\"\n)\n\n" +
			"func Build(test *testing.T, target string) {\n\t_ = a.Name\n" +
			"\tbuild_cache.GoTest(test, \"\", \"out\", target, nil)\n}\n",
		"b/b_test.go": "package b\n",
		"c/c.go":      "package c\n",
	}), source
}

// A unit is judged the same whatever the floor judged before it: a's verdict is the same from a floor of its own as
// from one that judged b first, and names the build its test makes through b, read through b's own walk. Mutant: an
// imported directory walked with its test files, and a, judged alone, meets a cycle through b that go doesn't have.
func TestAUnitIsJudgedTheSameWhateverTheFloorJudgedBefore(test *testing.T) {
	test.Parallel()
	files, source := orderFiles()
	checkout := floorCheckout(test, files)
	unit := floorUnit([]string{"b/b.go"})
	helper := Unit{
		Package:   floorModule + "/b",
		Directory: "b",
		Module:    floorModule,
		Closure:   []string{"b/b.go", "b/b_test.go", "a/a.go"},
	}
	alone := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
	assertFloorWide(test, alone, source, floorWideWant{
		marker:   "LBuild",
		call:     floorModule + "/b.Build",
		whyParts: []string{"it builds c"},
	})
	floor := New(checkout, floorBaseline(test, `{}`))
	floor.Judge(helper)
	if after := floor.Judge(unit); !reflect.DeepEqual(after, alone) {
		test.Errorf("judged after b, a's verdict is\n%+v\nwant the one it has alone\n%+v", after, alone)
	}
}

// An import of one of the tree's own modules that the unit's closure doesn't hold keys the unit wide and names the
// file and the import: the root's module, and one its go.mod replaces with a directory of the tree. The reading made
// without it would be remembered for a unit that does hold the import. An import of the standard library, and of a
// module of go's cache, which no closure holds as a directory, is passed over. Mutant: every import the closure
// doesn't hold passed over, and the unit isn't wide.
func TestAnImportOfTheTreeTheClosureLeavesOutKeysTheUnitWide(test *testing.T) {
	test.Parallel()
	const module = "module " + floorModule + "\n\ngo 1.27\n\nreplace (\n" +
		"\texample.test/replaced => ./replaced // of the tree\n\texample.test/cached => example.test/fork v1.0.0\n)\n"
	for _, row := range []struct {
		imported string
		wide     bool
	}{
		{imported: floorModule + "/b", wide: true},
		{imported: "example.test/replaced/deep", wide: true},
		{imported: "example.test/cached/deep"},
		{imported: "example.test/other"},
		{imported: "net/http"},
	} {
		test.Run(row.imported, func(test *testing.T) {
			test.Parallel()
			source := floorSource([]string{row.imported})
			files := floorFiles(source, map[string]string{"go.mod": module, "b/b.go": "package b\n"})
			verdict := floorJudge(test, files, floorUnit(nil))
			if !row.wide {
				assertFloorWide(test, verdict, source)
				return
			}
			want := "a/floor_test.go imports " + row.imported +
				", a package of the tree the unit's closure doesn't hold"
			if len(verdict.Wide) != 1 || !strings.Contains(verdict.Wide[0].Why, want) {
				test.Errorf("the wide sites are %v, want the floor's one saying %q", verdict.Wide, want)
			}
		})
	}
}

// A unit whose closure leaves an import out is wide whatever the floor judged before it: a's test imports b, whose b.go
// imports c and whose b2.go imports e, and a's closure holds neither, where d's holds both. Judged after d, whose walk
// the floor remembers b's reading from, a's verdict is the one it has alone, naming the same import. Mutant: a
// directory the floor remembers taken to hold what it imports, and a, judged after d, isn't wide.
func TestAnImportTheClosureLeavesOutKeysWideWhateverTheFloorJudgedBefore(test *testing.T) {
	test.Parallel()
	source := floorSource([]string{floorModule + "/b"})
	checkout := floorCheckout(test, floorFiles(source, map[string]string{
		"b/b.go":  "package b\n\nimport _ \"" + floorModule + "/c\"\n",
		"b/b2.go": "package b\n\nimport _ \"" + floorModule + "/e\"\n",
		"c/c.go":  "package c\n",
		"d/d.go":  "package d\n\nimport _ \"" + floorModule + "/b\"\n",
		"e/e.go":  "package e\n",
	}))
	unit := floorUnit([]string{"b/b.go", "b/b2.go"})
	whole := Unit{
		Package:   floorModule + "/d",
		Directory: "d",
		Module:    floorModule,
		Closure:   []string{"d/d.go", "b/b.go", "b/b2.go", "c/c.go", "e/e.go"},
	}
	alone := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
	want := "b/b.go imports " + floorModule + "/c, a package of the tree the unit's closure doesn't hold"
	if len(alone.Wide) != 1 || !strings.Contains(alone.Wide[0].Why, want) {
		test.Fatalf("alone, the wide sites are %v, want the floor's one saying %q", alone.Wide, want)
	}
	floor := New(checkout, floorBaseline(test, `{}`))
	if held := floor.Judge(whole); len(held.Wide) != 0 {
		test.Fatalf("d, whose closure holds both imports, is wide: %v", held.Wide)
	}
	if after := floor.Judge(unit); !reflect.DeepEqual(after, alone) {
		test.Errorf("judged after d, a's verdict is\n%+v\nwant the one it has alone\n%+v", after, alone)
	}
}
