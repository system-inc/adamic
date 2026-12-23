package build_sites

import (
	"reflect"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A product's file list is believed only where it's written in place or made there from one no code can change. Each
// row but the first gives a product a file the walker can't name, or could, through a list it might believe or beside
// one, so each must leave a site it can't read: one it reads whole would let the package be spared on a key that
// leaves that file out. The first row is the control, whose one site is read.
//
// Mutants: a list a local holds believed, and the rows of a local list read theirs; an assignment whose sides don't
// pair passed over, and its row does; a use of a product's Files passed over, and the rows of one do; the files given
// to another type taken for given back, and both its rows do; a constant defined twice read by the last file's, and
// both its rows do; a file that doesn't name build_cache passed over, and its row does; a range that gives a product
// its Files, or an element of them, passed over, and its row does; the parentheses kept, and its row does; the
// package's own append and nil taken for the language's, and their rows do; a type parameter's constraint unread, and
// its rows do; a struct shaped as the inputs passed over, and its row does; a dot import passed over, and its row
// does; a function's own type not hiding a package, and its row does.
func TestBuildSiteAProductsFilesSomethingCanChangeAreUnread(test *testing.T) {
	test.Parallel()
	const literal = `in := build_cache.Inputs{Files: []string{"a"}}; `
	const product = `; build_cache.Product(t, in, nil)`
	const listing = `type listing struct{ Files []string }`
	for _, row := range []struct {
		name string
		more string            // the package's other declarations
		body string            // the function's
		rest map[string]string // the package's other files, whole
		read bool
	}{
		{name: "a list written in place", body: literal + `t.Log()` + product, read: true},
		{name: "a list a local holds",
			body: `files := []string{"a"}; in := build_cache.Inputs{Files: files}` + product},
		{name: "a local handed to a function that writes it", more: `func fill(files []string) { files[0] = "x" }`,
			body: `files := []string{"a"}; fill(files); in := build_cache.Inputs{Files: files}` + product},
		{name: "a local under another name", body: `files := []string{"a"}; other := files; other[0] = "x"; ` +
			`in := build_cache.Inputs{Files: files}` + product},
		{name: "a local slices.Replace writes", body: `files := []string{"a"}; slices.Replace(files, 0, 1, "x"); ` +
			`in := build_cache.Inputs{Files: files}` + product},
		{name: "a local's element's address taken", body: `files := []string{"a"}; at := &files[0]; *at = "x"; ` +
			`in := build_cache.Inputs{Files: files}` + product},
		{name: "a local a longer list shares", body: `files := []string{"a"}; other := append(files[:0], "x"); ` +
			`in := build_cache.Inputs{Files: files}; _ = other` + product},
		{name: "a function's own list, held by a local and written",
			more: `func listed() []string { return []string{"a"} }; func fill(files []string) { files[0] = "x" }`,
			body: `files := listed(); fill(files); in := build_cache.Inputs{Files: files}` + product},
		{name: "the files given beside an error", more: `func two() ([]string, error) { return []string{"x"}, nil }`,
			body: literal + `var err error; in.Files, err = two(); _ = err` + product},
		{name: "the files' address", body: literal + `at := &in.Files; *at = append(*at, "x")` + product},
		{name: "the files handed to a function that writes them", more: `func fill(files []string) { files[0] = "x" }`,
			body: literal + `fill(in.Files)` + product},
		{name: "the files under another name", body: literal + `other := in.Files; other[0] = "x"` + product},
		{name: "a file's address", body: literal + `at := &(in.Files[0]); *at = "x"` + product},
		{name: "the files given by a range", body: literal +
			`for _, in.Files = range [][]string{{"x"}} { t.Log() }` + product},
		{name: "a file given by a range",
			body: literal + `for _, in.Files[0] = range []string{"x"} { t.Log() }` + product},
		{name: "the files in parentheses", more: `var given = []string{"x"}; func init() { given[0] = "y" }`,
			body: literal + `(in.Files) = given` + product},
		{name: "a constant each platform defines", body: `in := build_cache.Inputs{Files: []string{root}}` + product,
			rest: map[string]string{
				"root_darwin.go": "package fixture\n\nconst root = \"a\"\n",
				"root_linux.go":  "package fixture\n\nconst root = \"x\"\n",
			}},
		{name: "a constant on one platform and a variable on another",
			body: `in := build_cache.Inputs{Files: []string{root}}` + product,
			rest: map[string]string{
				"root_darwin.go": "package fixture\n\nconst root = \"a\"\n",
				"root_linux.go":  "package fixture\n\nimport \"os\"\n\nvar root = os.Getenv(\"X\")\n",
			}},
		{name: "a file that doesn't name build_cache",
			body: `in := build_cache.Inputs{Files: []string{"a"}}; add(&in)` +
				product, rest: map[string]string{
				"add.go": "package fixture\n\nfunc add(in interface{}) {\n\theld := made()\n" +
					"\theld.Files = append(held.Files, given()...)\n}\n",
			}},
		{name: "the package's own append",
			more: `func append(files []string, more ...string) []string { return other }; ` +
				`var other = []string{"x"}`,
			body: `in := build_cache.Inputs{Files: append([]string{"a"}, "b")}` + product},
		{name: "the package's own nil", more: `var nil = []string{os.Getenv("X")}`,
			body: `in := build_cache.Inputs{Files: nil}` + product},
		{name: "a type parameter that is the inputs", body: `in := held()` + product,
			more: `func held[T build_cache.Inputs]() T { return T{Files: []string{"x"}} }`},
		{name: "a type parameter an interface holds to the inputs", body: `in := held[build_cache.Inputs]()` + product,
			more: `type twin build_cache.ModuleInputs; type either interface { twin | build_cache.Inputs }; ` +
				`func held[T either]() T { return T{Files: []string{"x"}} }`},
		{name: "a struct with the inputs' own fields", body: `in := build_cache.Inputs(shaped{Files: []string{"x"}})` +
			product, more: `type shaped struct { Name string; Files, Flags, Toolchain []string; ` +
			`Modules *build_cache.ModuleInputs; Unreached map[string]string }`},
		{name: "the files given to another type and written there", more: listing,
			body: literal + `held := listing{}; held.Files = in.Files; held.Files[0] = "x"` + product},
		{name: "the files given to another type and handed on",
			more: listing + `; func fill(files []string) { files[0] = "x" }`,
			body: literal + `held := listing{}; held.Files = in.Files; fill(held.Files)` + product},
		{name: "a local given to another type and written there", more: listing,
			body: `files := []string{"a"}; held := listing{}; held.Files = files; held.Files[0] = "x"; ` +
				`in := build_cache.Inputs{Files: files}` + product},
		{name: "a dot import", body: `build_cache.Product(t, made(), nil)`, rest: map[string]string{
			"made.go": "package fixture\n\nimport . \"" + BuildCacheImport + "\"\n\n" +
				"func made() Inputs { return Inputs{Files: []string{\"x\"}} }\n",
		}},
		{name: "a function's own type under a package's name",
			more: `type sneaky []string; func (sneaky) Clone() []string { return []string{"x"} }`,
			body: `type slices = sneaky; in := build_cache.Inputs{Files: slices.Clone(sneaky{"a"})}` + product},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			files := map[string][]byte{"fixture.go": []byte("package fixture\n\n" + buildSiteFixtureImports +
				"\nimport \"slices\"\n\n" + row.more + "\n\nfunc products(t *testing.T) {\n\t" + row.body + "\n}\n")}
			for name, source := range row.rest {
				files[name] = []byte(source)
			}
			reading, walkError := Walk("example.com/fixture", files, nil)
			if walkError != nil {
				test.Fatal(walkError)
			}
			unread := 0
			for _, site := range reading.Sites {
				if site.Kind == "Inputs" && site.Unknown != "" {
					unread++
				}
			}
			switch {
			case row.read && (unread > 0 || len(reading.Sites) != 1):
				test.Errorf("the sites are %+v, want one the walker reads", reading.Sites)
			case !row.read && unread == 0:
				test.Errorf("every site is read, %+v, and the product gets a file none of them names", reading.Sites)
			}
		})
	}
}

// The walker tells a struct that can become build_cache.Inputs by its fields' names, so the names it holds are the
// type's own. Mutant: the list one field short, and a struct with every field of the inputs is taken for another type.
func TestTheInputsFieldsAreTheirTypesOwn(test *testing.T) {
	test.Parallel()
	fields := []string{}
	for _, field := range reflect.VisibleFields(reflect.TypeFor[build_cache.Inputs]()) {
		fields = append(fields, field.Name)
	}
	if !slices.Equal(inputsFields, fields) {
		test.Errorf("the walker holds the fields %q, and build_cache.Inputs has %q", inputsFields, fields)
	}
}

// A package that imports build_cache only through another can still hold a product's inputs, so its Files assignments
// are sites too, and one that reaches it nowhere holds none. Mutant: a package's imports asked of build_cache alone,
// and the first reading holds no site.
func TestBuildSiteFilesAreAProductsWhereverItsInputsReach(test *testing.T) {
	test.Parallel()
	source := []byte("package outer\n\nimport \"example.com/inner\"\n\nfunc add() {\n\tin := inner.Inputs()\n" +
		"\tin.Files = append(in.Files, \"a\")\n}\n")
	for reaches, imported := range map[bool]string{true: BuildCacheImport, false: "os"} {
		inner, innerError := Walk("example.com/inner", map[string][]byte{
			"inner.go": []byte("package inner\n\nimport _ \"" + imported + "\"\n"),
		}, nil)
		if innerError != nil {
			test.Fatal(innerError)
		}
		outer, outerError := Walk("example.com/outer", map[string][]byte{"outer.go": source},
			map[string]*Reading{"example.com/inner": inner})
		if outerError != nil {
			test.Fatal(outerError)
		}
		if (len(outer.Sites) == 1) != reaches || outer.ReachesInputs != reaches {
			test.Errorf("importing %s: reaches %t with the sites %+v, want %t",
				imported, outer.ReachesInputs, outer.Sites,
				reaches)
		}
	}
}

// A run's arguments held by a local are unread once an element is assigned, and wherever part of them is written out
// elsewhere: a function's list can be written like any other when a local holds it. Mutants: a function's list
// believed though a local holds it, and run's arguments are read as version; an element assigned and not asked about,
// and assigned's are.
func TestBuildSiteARunsArgumentsFromAFunctionAreUnreadOnceChanged(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func listed() []string { return []string{"version"} }

func fill(arguments []string) { arguments[0] = "build" }

func run() {
	arguments := listed()
	fill(arguments)
	exec.Command("git", arguments...).Run()
}

func assigned() {
	arguments := []string{"version"}
	arguments[0] = "build"
	exec.Command("git", arguments...).Run()
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	if len(reading.Sites) != 2 {
		test.Fatalf("the sites are %+v, want the two runs", reading.Sites)
	}
	for _, site := range reading.Sites {
		if len(site.Arguments) != 1 || site.Arguments[0].Known {
			test.Errorf("%s runs with %+v, want its arguments unread", site.Function, site.Arguments)
		}
	}
}

// A field named Files is another type's, and gives no product anything, only where the function's own source proves it:
// its value is declared once there, as a struct with a Files of its own, or its Files is indexed by a string, as only a
// map is. Every other one stays a product's, so the rows that prove nothing each keep a site. Mutants: a name declared
// twice read by its last type; a struct shaped as the inputs taken for another's; an imported type taken for another's
// whatever it declares; and in each, that row loses its site.
func TestBuildSiteAnothersFilesAreNoProducts(test *testing.T) {
	test.Parallel()
	listed, walkError := Walk("example.com/listed", map[string][]byte{
		"listed.go": []byte("package listed\n\nimport \"" +
			BuildCacheImport + "\"\n\ntype Listing struct{ Files []string }\n\ntype Inputs = build_cache.Inputs\n"),
	}, nil)
	if walkError != nil {
		test.Fatal(walkError)
	}
	const own = "type listing struct { Files []string }; "
	for _, row := range []struct {
		name     string
		source   string
		products bool
	}{
		{name: "a parameter of the package's own type", source: own + `func use(held *listing) { fill(held.Files) }`},
		{name: "a receiver of it", source: own + `func (held listing) use() { fill(held.Files) }`},
		{name: "a literal of it", source: own + `func use() { held := listing{}; fill(held.Files) }`},
		{name: "a variable of a type written in place", source: `func use() { var held struct { Files []string }; ` +
			`fill(held.Files) }`},
		{name: "an assertion of it", source: own + `func use(any interface{}) { held, ok := any.(*listing); ` +
			`fill(held.Files); _ = ok }`},
		{name: "an imported type with its own", source: `func use(held listed.Listing) { fill(held.Files) }`},
		{name: "a map's element", source: `func use() { made().Files["a"] = "b" }`},
		{name: "a value whose type nothing says",
			source: `func use() { held := made(); fill(held.Files) }`, products: true},
		{name: "a name declared twice", source: own + `func use() { { held := made(); fill(held.Files) }; ` +
			`{ held := listing{}; fill(nil) } }`, products: true},
		{name: "a type shaped as the inputs",
			source: `type shaped struct { Name string; Files, Flags, Toolchain []string; ` +
				`Modules *build_cache.ModuleInputs; Unreached map[string]string }; ` +
				`func use(held shaped) { fill(held.Files) }`, products: true},
		{name: "an imported name for the inputs", source: `func use(held listed.Inputs) { fill(held.Files) }`,
			products: true},
		{name: "the inputs", source: `func use(held build_cache.Inputs) { fill(held.Files) }`, products: true},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := "package fixture\n\n" + buildSiteFixtureImports + "\nimport \"example.com/listed\"\n\n" +
				row.source +
				"\n"
			reading := walkBuildSiteFixture(test, source, map[string]*Reading{"example.com/listed": listed})
			sites := 0
			for _, site := range reading.Sites {
				if site.Function != "" {
					sites++
				}
			}
			if (sites > 0) != row.products {
				test.Errorf("the sites are %+v, want a product's: %t", reading.Sites, row.products)
			}
		})
	}
}
