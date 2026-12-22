package build_sites

import "testing"

// A product's file list is read only while nothing can still change it. Each row gives a product a file the walker
// can't name, through a list it reads or beside one, so each must leave a site it can't read: one it reads whole would
// let the package be spared on a key that leaves that file out. The first row is the control, whose one site is read.
//
// Mutants: a local list not held to the uses that only read it, and the rows of a local list read theirs; an assignment
// whose sides don't pair passed over, and its row does; a use of a product's Files passed over, and the rows of one do;
// a constant defined twice read by the last file's, and both its rows do; a file that doesn't name build_cache passed
// over, and both its rows do; a range that gives a product its Files, or an element of them, passed over, and its row
// does; the parentheses kept, and its row does; the package's own append and nil taken for the language's, and their
// rows do; a type parameter's constraint unread, and its rows do; a struct shaped as the inputs passed over, and its row
// does; a dot import passed over, and its row does; a function's own type not hiding a package, and its row does.
func TestBuildSiteAProductsFilesSomethingCanChangeAreUnread(test *testing.T) {
	test.Parallel()
	const (
		literal = `in := build_cache.Inputs{Files: []string{"a"}}; `
		product = `; build_cache.Product(t, in, nil)`
	)
	for _, row := range []struct {
		name string
		more string            // the package's other declarations
		body string            // the function's
		rest map[string]string // the package's other files, whole
		read bool
	}{
		{name: "a list nothing changes", body: `files := []string{"a"}; in := build_cache.Inputs{Files: files}` + product,
			read: true},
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
		{name: "a file given by a range", body: literal + `for _, in.Files[0] = range []string{"x"} { t.Log() }` + product},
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
		{name: "a file that doesn't name build_cache", body: `in := build_cache.Inputs{Files: []string{"a"}}; add(&in)` +
			product, rest: map[string]string{
			"add.go": "package fixture\n\nfunc add(in interface{}) {\n\theld := made()\n" +
				"\theld.Files = append(held.Files, given()...)\n}\n",
		}},
		{name: "the package's own append", more: `func append(files []string, more ...string) []string { return other }; ` +
			`var other = []string{"x"}`, body: `in := build_cache.Inputs{Files: append([]string{"a"}, "b")}` + product},
		{name: "the package's own nil", more: `var nil = []string{os.Getenv("X")}`,
			body: `in := build_cache.Inputs{Files: nil}` + product},
		{name: "a type parameter that is the inputs", body: `in := held()` + product,
			more: `func held[T build_cache.Inputs]() T { return T{Files: []string{"x"}} }`},
		{name: "a type parameter an interface holds to the inputs", body: `in := held[build_cache.Inputs]()` + product,
			more: `type twin build_cache.ModuleInputs; type either interface { twin | build_cache.Inputs }; ` +
				`func held[T either]() T { return T{Files: []string{"x"}} }`},
		{name: "a struct with the inputs' own fields", body: `in := build_cache.Inputs(shaped{Files: []string{"x"}})` +
			product, more: `type shaped struct { Name string; Files, Flags, Toolchain []string; ` +
			`Modules *build_cache.ModuleInputs }`},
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

// A package that imports build_cache only through another can still hold a product's inputs, so its Files assignments
// are sites too, and one that reaches it nowhere holds none. Mutant: a package's imports asked of build_cache alone, and
// the first reading holds no site.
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
			test.Errorf("importing %s: reaches %t with the sites %+v, want %t", imported, outer.ReachesInputs, outer.Sites,
				reaches)
		}
	}
}

// A run's arguments held by a local are read only while nothing changes them, where part of them is written out
// elsewhere: a function's list, once a local holds it, can be written like any other. Mutant: such a list read whatever
// is done with it, and the run's arguments are read as version alone.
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
`
	reading := walkBuildSiteFixture(test, source, nil)
	if len(reading.Sites) != 1 || len(reading.Sites[0].Arguments) != 1 || reading.Sites[0].Arguments[0].Known {
		test.Errorf("the sites are %+v, want the one run with its arguments unread", reading.Sites)
	}
}
