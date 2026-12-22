package recipe_reads

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// logOf is a test log of go/lib's TestProduct_A. It builds outer, which reads its own file, one it doesn't declare, by
// a line of its recipe through the loader, and one identity reads; and builds inner inside it, which declares nothing
// and reads one file, after which outer reads another it doesn't declare. Before it asks, the test reads handed.a, and
// another test reads other.a, and build_cache finds the tree's root by its go.mod. A file hashed for a key is no read
// of a build's.
const logOf = `# test log
in 	TestProduct_A	go/compiler/build_cache.root /tree/go/compiler/build_cache/root.go:2;
open ../../go.mod
in 	TestProduct_A	go/lib.product /tree/go/lib/lib.go:3;
open testdata/handed.a
in 	TestOther	
open testdata/other.a
in 	TestProduct_A/case	
getenv ADAMIC_BUILD_ASKED {"window":"1","name":"outer","files":["go/lib/own"],"askers":["go/lib.product"]}
in key		
open testdata/keyed.a
in 1		
getenv ADAMIC_BUILD_OPENS {"window":"1","name":"outer","files":["go/lib/own"],"askers":["go/lib.product"]}
in 1		go/lib.product.func1 /tree/go/lib/lib.go:9;
open own/a.txt
stat /tree/go/libs.txt
open /elsewhere/go/lib/own.txt
in 1		go/compiler/load.Load /tree/go/compiler/load/load.go:5;go/lib.product.func1 /tree/go/lib/lib.go:12;
open testdata/one.a
in 1		go/tests/oracle.identity.func1 /tree/go/tests/oracle/cache_test.go:3;go/lib.product /tree/go/lib/lib.go:13;
open testdata/cache.a
getenv ADAMIC_BUILD_ASKED {"window":"2","name":"inner","files":null,"askers":["go/lib.inner","go/lib.product"]}
in 2		
getenv ADAMIC_BUILD_OPENS {"window":"2","name":"inner","files":null,"askers":["go/lib.inner","go/lib.product"]}
in 2		go/lib.inner /tree/go/lib/inner.go:2;
open testdata/two.a
in 1		go/lib.product.func1 /tree/go/lib/lib.go:20;
chdir testdata
open three.a
`

var logTracked = map[string]bool{
	"go.mod":           true,
	"go/lib/own/a.txt": true, "go/libs.txt": true, "go/lib/testdata/handed.a": true, "go/lib/testdata/other.a": true,
	"go/lib/testdata/keyed.a": true, "go/lib/testdata/one.a": true, "go/lib/testdata/two.a": true,
	"go/lib/testdata/three.a": true, "go/lib/testdata/cache.a": true,
}

// Each read is held to the build that made it and to no other, each undeclared one with the recipe's line that made it.
// Mutants: a folder's name taken for a declared one that it only begins with (go/libs.txt goes unnamed); identity's
// reads held to the build they ran in; what a test read before it asked for a build left unsaid.
func TestEachReadIsHeldToTheBuildThatMadeIt(test *testing.T) {
	test.Parallel()
	declaredShort := strings.ReplaceAll(logOf, `"files":["go/lib/own"]`, `"files":["go/lib/own","go/lib/testdata/on"]`)
	builds, buildsError := BuildsOf(strings.NewReader(declaredShort), "/tree", "go/lib", logTracked, "/kept")
	if buildsError != nil {
		test.Fatal(buildsError)
	}
	if len(builds) != 2 || builds[0].Name != "outer" || builds[1].Name != "inner" {
		test.Fatalf("the builds are %+v, want outer and inner", builds)
	}
	outer, inner := builds[0], builds[1]
	wantOuter := map[string]string{
		"go/libs.txt":             "go/lib/lib.go:9",
		"go/lib/testdata/one.a":   "go/lib/lib.go:12",
		"go/lib/testdata/three.a": "go/lib/lib.go:20",
	}
	if !maps.Equal(outer.undeclared, wantOuter) {
		test.Errorf("outer's undeclared reads are %v, want %v", outer.undeclared, wantOuter)
	}
	if want := map[string]string{"go/lib/testdata/two.a": "go/lib/inner.go:2"}; !maps.Equal(inner.undeclared, want) {
		test.Errorf("inner's undeclared reads are %v, want %v", inner.undeclared, want)
	}
	if apart := slices.Collect(maps.Keys(outer.apart)); !slices.Equal(apart, []string{"go/lib/testdata/cache.a"}) {
		test.Errorf("outer's reads apart are %v, want identity's alone", apart)
	}
	if want := map[string]string{"go/lib/testdata/handed.a": "go/lib/lib.go:3"}; !maps.Equal(outer.before, want) {
		test.Errorf("the reads before outer are %v, want its own test's: %v", outer.before, want)
	}
	if !outer.heard["go/lib/own/a.txt"] || outer.heard["go/lib/testdata/keyed.a"] {
		test.Errorf("outer was heard to read %v, want its own file and not the one hashed for its key", outer.heard)
	}
}

// A log that can't be held whole is an error and never a shorter list: one cut mid-line, one with a read in a build it
// never opened, and one whose labels aren't the kit's. Mutant: a read in a build that never opened passed over.
func TestALogThatCantBeHeldWholeIsAnError(test *testing.T) {
	test.Parallel()
	for name, log := range map[string]string{
		"cut":      strings.TrimSuffix(logOf, "\n"),
		"unopened": "in 7\t\t\nopen own/a.txt\n",
		"labels":   "in 1\nopen own/a.txt\n",
	} {
		builds, buildsError := BuildsOf(strings.NewReader(log), "/tree", "go/lib", logTracked, "/kept")
		if buildsError == nil {
			test.Errorf("%s: %d builds and no error", name, len(builds))
		}
	}
}

// A stack names a function in the ways go does. Mutant: an inlined function's closure taken for its caller's alone.
func TestAFrameIsInTheFunctionItIsWrittenIn(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		frame, name string
		in          bool
	}{
		{"go/lib.product", "go/lib.product", true},
		{"go/lib.product.func2.1", "go/lib.product", true},
		{"go/lib.(*keying).inputs", "go/lib.keying.inputs", true},
		{"go/lib.keying.inputs.func1", "go/lib.keying.inputs", true},
		{"go/lib.product[...]", "go/lib.product", true},
		{"go/lib_test.product", "go/lib.product", true},
		{"go/lib.TestProduct_A.product.func1", "go/lib.product", true},
		{"go/lib.TestProduct_A.product.func1", "go/lib.TestProduct_A", true},
		{"go/lib.products", "go/lib.product", false},
		{"go/other.product", "go/lib.product", false},
	} {
		if in := inFunction(row.frame, row.name); in != row.in {
			test.Errorf("%s in %s is %t, want %t", row.frame, row.name, in, row.in)
		}
	}
}

// A build is heard to read each other product it asks for or opens, by its folder in the run's cache, at the line that
// did, and not its own, nor one its test asked for, nor what the cache keeps beside a product. One looked up through a
// function no product is made from isn't its read, until the build asks for it itself. Mutants: a product's folder
// passed over as any place outside the tree is; what those functions look up taken for the build's.
func TestABuildIsHeardToReadAnotherProduct(test *testing.T) {
	test.Parallel()
	one, two, own := strings.Repeat("1", 64), strings.Repeat("2", 64), strings.Repeat("a", 64)
	keyed, linked := strings.Repeat("3", 64), strings.Repeat("4", 64)
	log := strings.NewReplacer("ONE", one, "TWO", two, "OWN", own, "KEYED", keyed, "LINKED", linked).Replace(`# test log
in \tTestProduct_A\tgo/lib.product /tree/go/lib/lib.go:3;
stat /kept/local/TWO
getenv ADAMIC_BUILD_ASKED {"window":"1","key":"OWN","name":"reader"}
in 1\t\t
getenv ADAMIC_BUILD_OPENS {"window":"1","key":"OWN","name":"reader"}
in 1\t\tgo/compiler/build_cache.get /tree/go/compiler/build_cache/a.go:9;go/lib.product /tree/go/lib/lib.go:7;
stat /kept/local/ONE.lock
stat /kept/local/ONE
in 1\t\tgo/lib.product.func1 /tree/go/lib/lib.go:8;
open /kept/local/ONE/said
open /kept/local/OWN/said
open /kept/native-units/x
in 1\t\tgo/compiler/native_runtime.RuntimeLibrary /tree/n.go:5;go/tests/oracle.identity.func1 /tree/o.go:6;
stat /kept/local/KEYED
stat /kept/local/LINKED
in 1\t\tgo/compiler/build_cache.productResolved /tree/b.go:7;go/lib.product.func1 /tree/go/lib/lib.go:9;
stat /kept/local/TWO
in 1\t\tgo/compiler/native_runtime.RuntimeLibraryFromInputs /tree/n.go:8;go/lib.product.func1 /tree/go/lib/lib.go:10;
stat /kept/local/LINKED/runtime.a
`)
	log = strings.ReplaceAll(log, "\\t", "\t")
	builds, buildsError := BuildsOf(strings.NewReader(log), "/tree", "go/lib", logTracked, "/kept")
	if buildsError != nil {
		test.Fatal(buildsError)
	}
	want := map[string]string{one: "go/lib/lib.go:7", linked: "n.go:8"}
	if len(builds) != 1 || !maps.Equal(builds[0].products, want) {
		test.Errorf("the builds are %+v, want one that read %v", builds, want)
	}
}

// A build holds another product by its key in a flag, or by declaring all that one does, a file by a folder above it
// and its name by a flag that says it, and what it lacks is named otherwise. Another key's flag holds nothing, and
// neither does a module chosen in another graph. Mutants: any product's flag taken for this one's; the name left
// uncompared; the tools left uncompared.
func TestABuildHoldsAnotherProductByItsKeyOrByAllItDeclares(test *testing.T) {
	test.Parallel()
	other := &Build{Name: "other", Key: "k1", Files: []string{"go/lib/a.go"}, Flags: []string{"-O2"},
		Toolchain: []string{"clang 20"}, Modules: []string{"module graph work", "module graph work example.test/m"}}
	all := Build{Name: "reader", Files: []string{"go/lib"}, Flags: []string{"-g", "-O2", "other"},
		Toolchain: []string{"clang 20", "node 24"}, Modules: slices.Clone(other.Modules)}
	without := func(change func(built *Build)) *Build {
		changed := all
		change(&changed)
		return &changed
	}
	for _, row := range []struct {
		name  string
		built *Build
		lacks string
	}{
		{"its key", &Build{Flags: []string{"product other k1"}}, ""},
		{"all it declares", &all, ""},
		{"another key", without(func(built *Build) {
			built.Files, built.Flags = nil, []string{"-O2", "other", "product other k0"}
		}), "1 file"},
		{"all but its name", without(func(built *Build) { built.Flags = []string{"-O2", "other v1"} }), "1 name"},
		{"no flag of it", without(func(built *Build) { built.Flags = []string{"other"} }), "1 flag"},
		{"no tool of it", without(func(built *Build) { built.Toolchain = nil }), "1 tool"},
		{"no module of it", without(func(built *Build) { built.Modules = nil }), "2 modules"},
		{"its module in another graph", without(func(built *Build) {
			built.Modules = []string{"module graph work", "module graph go/lib", "module graph go/lib example.test/m"}
		}), "1 module"},
	} {
		if lacks := row.built.lacks(other); (lacks == "") != (row.lacks == "") || !strings.HasPrefix(lacks, row.lacks) {
			test.Errorf("%s: it lacks %q, want %q", row.name, lacks, row.lacks)
		}
	}
}
