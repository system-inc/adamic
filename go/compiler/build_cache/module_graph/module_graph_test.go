package module_graph

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// moduleGraphTree is a workspace shaped as adamic's: the root module and a member nested in a replacement
// (libraries/cohere/modules/ssa, as cohere's static_single_assignment is), the root go.mod replacing example.com/cohere
// with a directory and example.com/far with another module at a version. Its builds' closure is closureModules:
// golang.org/x/sys is required by the nested member alone, and golang.org/x/tools by the root and by the replacement.
// example.com/outside and golang.org/x/tools/gopls are outside it.
var moduleGraphTree = map[string]string{
	"go.work": "go 1.27\n\ntoolchain go1.27.1\n\nuse (\n\t.\n\t./libraries/cohere/modules/ssa\n)\n",
	"go.mod": "module example.com/main\n\ngo 1.27\n\ntoolchain go1.27.1\n\ngodebug default=go1.21\n\n" +
		"// a comment, which moves nothing\nreplace example.com/cohere => ./libraries/cohere\n\n" +
		"replace example.com/far => example.com/fork v1.2.0\n\nrequire (\n\texample.com/cohere v0.0.0\n" +
		"\tgolang.org/x/tools v0.53.0 // indirect\n\tgolang.org/x/tools/gopls v0.20.0\n\texample.com/far v1.0.0\n" +
		"\texample.com/outside v1.0.0\n)\n",
	"go.sum": "example.com/far v1.0.0/go.mod h1:far=\nexample.com/fork v1.2.0 h1:fork=\n" +
		"example.com/fork v1.2.0/go.mod h1:forkmod=\nexample.com/outside v1.0.0 h1:outside=\n" +
		"example.com/outside v1.0.0/go.mod h1:outsidemod=\ngolang.org/x/tools v0.53.0 h1:tools=\n" +
		"golang.org/x/tools v0.53.0/go.mod h1:toolsmod=\ngolang.org/x/tools/gopls v0.20.0 h1:gopls=\n" +
		"golang.org/x/tools/gopls v0.20.0/go.mod h1:goplsmod=\n",
	"go.work.sum": "example.com/outside v0.9.0/go.mod h1:oldoutside=\ngolang.org/x/sys v0.50.0 h1:sysworksum=\n" +
		"golang.org/x/tools v0.49.0/go.mod h1:oldtools=\n",
	"libraries/cohere/go.mod": "module example.com/cohere\n\ngo 1.27\n\nrequire golang.org/x/tools v0.53.0\n",
	"libraries/cohere/go.sum": "golang.org/x/tools v0.53.0/go.mod h1:toolsmod=\n",
	"libraries/cohere/modules/ssa/go.mod": "module example.com/cohere/modules/ssa\n\ngo 1.27\n\n" +
		"require golang.org/x/sys v0.50.0\n",
	"libraries/cohere/modules/ssa/go.sum": "golang.org/x/sys v0.50.0 h1:sys=\n" +
		"golang.org/x/sys v0.50.0/go.mod h1:sysmod=\n",
}

// closureModules are the non-main modules moduleGraphTree's builds reach.
var closureModules = []string{"example.com/cohere", "example.com/far", "golang.org/x/sys", "golang.org/x/tools"}

// A moduleGraphEdit replaces before, once, with after in one file of moduleGraphTree, or appends after when before is
// empty.
type moduleGraphEdit struct{ file, before, after string }

// treeReader reads files, by path from the tree's root, as a tree holding exactly them: any other path isn't there.
func treeReader(files map[string]string) Reader {
	return func(name string) ([]byte, bool, error) {
		content, there := files[name]
		return []byte(content), there, nil
	}
}

// moduleGraphValues is each closure module's value, and the graph's under "graph", for moduleGraphTree with edits made,
// valued by Value.
func moduleGraphValues(test *testing.T, edits ...moduleGraphEdit) map[string]string {
	test.Helper()
	files := maps.Clone(moduleGraphTree)
	for _, edit := range edits {
		if edit.before == "" {
			files[edit.file] += edit.after
			continue
		}
		if count := strings.Count(files[edit.file], edit.before); count != 1 {
			test.Fatalf("%s holds %q %d times, not once", edit.file, edit.before, count)
		}
		files[edit.file] = strings.Replace(files[edit.file], edit.before, edit.after, 1)
	}
	entries, valueError := Value(treeReader(files), true, "", closureModules)
	if valueError != nil {
		test.Fatal(valueError)
	}
	values := map[string]string{"graph": entries.Graph.Value}
	for _, entry := range entries.Modules {
		values[strings.TrimPrefix(entry.Name, "go module work ")] = entry.Value
	}
	return values
}

// movedEntries is the entries, by module path or "graph", whose values differ between before and after, sorted.
func movedEntries(before, after map[string]string) []string {
	var differ []string
	for name, value := range before {
		if after[name] != value {
			differ = append(differ, name)
		}
	}
	slices.Sort(differ)
	return differ
}

// The graph of a workspace is its go.work, each member's go.mod and each directory a replace line names, nested or not,
// with each of their go.sum and go.work.sum; with `GOWORK=off` it is the module's go.mod and the directories its own
// replace lines name, and no go.work.sum. A module's value is its lines with their files, and its sums at the versions
// those lines name, in files' path order, and Value names each entry by its graph. Mutant: the root go.mod read alone,
// red on the files and on x/sys's value.
func TestTheModuleGraphIsTheMembersAndTheDirectoriesTheirReplacesName(test *testing.T) {
	test.Parallel()
	paths := func(files []moduleFile) []string {
		var named []string
		for _, file := range files {
			named = append(named, file.path)
		}
		return named
	}
	for _, testCase := range []struct {
		work                    bool
		module, name            string
		files, sums             []string
		systemValue, toolsValue string
	}{
		{
			work: true,
			name: "work",
			files: []string{
				"go.mod",
				"go.work",
				"libraries/cohere/go.mod",
				"libraries/cohere/modules/ssa/go.mod",
			},
			sums: []string{
				"go.sum",
				"go.work.sum",
				"libraries/cohere/go.sum",
				"libraries/cohere/modules/ssa/go.sum",
			},
			systemValue: "libraries/cohere/modules/ssa/go.mod: require golang.org/x/sys v0.50.0\n" +
				"go.work.sum: golang.org/x/sys v0.50.0 h1:sysworksum=\n" +
				"libraries/cohere/modules/ssa/go.sum: golang.org/x/sys v0.50.0 h1:sys=\n" +
				"libraries/cohere/modules/ssa/go.sum: golang.org/x/sys v0.50.0/go.mod h1:sysmod=",
			toolsValue: "go.mod: require golang.org/x/tools v0.53.0\n" +
				"libraries/cohere/go.mod: require golang.org/x/tools v0.53.0\n" +
				"go.sum: golang.org/x/tools v0.53.0 h1:tools=\n" +
				"go.sum: golang.org/x/tools v0.53.0/go.mod h1:toolsmod=\n" +
				"libraries/cohere/go.sum: golang.org/x/tools v0.53.0/go.mod h1:toolsmod=",
		},
		{
			name:  "module .",
			files: []string{"go.mod", "libraries/cohere/go.mod"},
			sums:  []string{"go.sum", "libraries/cohere/go.sum"},
			toolsValue: "go.mod: require golang.org/x/tools v0.53.0\n" +
				"libraries/cohere/go.mod: require golang.org/x/tools v0.53.0\n" +
				"go.sum: golang.org/x/tools v0.53.0 h1:tools=\n" +
				"go.sum: golang.org/x/tools v0.53.0/go.mod h1:toolsmod=\n" +
				"libraries/cohere/go.sum: golang.org/x/tools v0.53.0/go.mod h1:toolsmod=",
		},
		{
			module: "libraries/cohere/modules/ssa",
			name:   "module libraries/cohere/modules/ssa",
			files:  []string{"libraries/cohere/modules/ssa/go.mod"},
			sums:   []string{"libraries/cohere/modules/ssa/go.sum"},
			systemValue: "libraries/cohere/modules/ssa/go.mod: require golang.org/x/sys v0.50.0\n" +
				"libraries/cohere/modules/ssa/go.sum: golang.org/x/sys v0.50.0 h1:sys=\n" +
				"libraries/cohere/modules/ssa/go.sum: golang.org/x/sys v0.50.0/go.mod h1:sysmod=",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			graph, readGraphError := readGraph(treeReader(moduleGraphTree), testCase.work, testCase.module)
			if readGraphError != nil {
				test.Fatal(readGraphError)
			}
			if graph.name != testCase.name {
				test.Errorf("the graph is named %q, want %q", graph.name, testCase.name)
			}
			if got := paths(graph.files); !slices.Equal(got, testCase.files) {
				test.Errorf("the graph's files are %q, want %q", got, testCase.files)
			}
			if got := paths(graph.sums); !slices.Equal(got, testCase.sums) {
				test.Errorf("the graph's sums are %q, want %q", got, testCase.sums)
			}
			if got := graph.moduleValue("golang.org/x/sys"); got != testCase.systemValue {
				test.Errorf("golang.org/x/sys values\n%s\nwant\n%s", got, testCase.systemValue)
			}
			if got := graph.moduleValue("golang.org/x/tools"); got != testCase.toolsValue {
				test.Errorf("golang.org/x/tools values\n%s\nwant\n%s", got, testCase.toolsValue)
			}
			// Value names each entry by its graph, the modules sorted and each once, however the closure lists them.
			entries, valueError := Value(
				treeReader(moduleGraphTree),
				testCase.work,
				testCase.module,
				[]string{"golang.org/x/tools", "golang.org/x/sys", "golang.org/x/tools"},
			)
			if valueError != nil {
				test.Fatal(valueError)
			}
			want := Entries{
				Graph: Entry{Name: "go module graph " + testCase.name, Value: graph.graphValue()},
				Modules: []Entry{
					{Name: "go module " + testCase.name + " golang.org/x/sys", Value: testCase.systemValue},
					{Name: "go module " + testCase.name + " golang.org/x/tools", Value: testCase.toolsValue},
				},
			}
			if entries.Graph != want.Graph || !slices.Equal(entries.Modules, want.Modules) {
				test.Errorf("Value is\n%+v\nwant\n%+v", entries, want)
			}
		})
	}
}

// A module outside the build's closure moves no entry: its require bumped with its sums, a module whose path a closure
// module's prefixes (golang.org/x/tools/gopls), a replace or exclude of it, a closure module's sum at a version no file
// names, and comments and spacing. Mutants: every directive of the graph's go.mod files in every module's value (go.mod
// keyed whole); module paths matched by prefix.
func TestAModuleOutsideTheClosureMovesNoEntry(test *testing.T) {
	test.Parallel()
	before := moduleGraphValues(test)
	for _, testCase := range []struct {
		name  string
		edits []moduleGraphEdit
	}{
		{"a require outside the closure bumped, with its sums", []moduleGraphEdit{
			{"go.mod", "example.com/outside v1.0.0", "example.com/outside v1.1.0"},
			{"go.sum", "example.com/outside v1.0.0 h1:outside=", "example.com/outside v1.1.0 h1:outside11="},
			{"go.sum", "example.com/outside v1.0.0/go.mod h1:outsidemod=", "example.com/outside v1.1.0/go.mod h1:o11="},
		}},
		{"a module a closure module's path prefixes bumped, with its sums", []moduleGraphEdit{
			{"go.mod", "golang.org/x/tools/gopls v0.20.0", "golang.org/x/tools/gopls v0.21.0"},
			{"go.sum", "golang.org/x/tools/gopls v0.20.0 h1:gopls=", "golang.org/x/tools/gopls v0.21.0 h1:gopls21="},
		}},
		{"a replace of a module outside the closure", []moduleGraphEdit{
			{"go.mod", "", "\nreplace example.com/outside => example.com/outfork v1.0.0\n"},
			{"go.sum", "", "example.com/outfork v1.0.0 h1:outfork=\n"},
		}},
		{"an exclude of a module outside the closure", []moduleGraphEdit{
			{"libraries/cohere/go.mod", "", "\nexclude example.com/outside v0.9.0\n"},
		}},
		{"a closure module's sum at a version no file names", []moduleGraphEdit{
			{"go.work.sum", "x/tools v0.49.0/go.mod h1:oldtools=", "x/tools v0.49.0/go.mod h1:new="},
		}},
		{"comments and spacing", []moduleGraphEdit{
			{"go.mod", "// a comment, which moves nothing", "// another comment"},
			{"go.mod", "golang.org/x/tools v0.53.0 // indirect", "golang.org/x/tools   v0.53.0"},
			{"go.work", "use (", "use ( // the members"},
		}},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			if differ := movedEntries(before, moduleGraphValues(test, testCase.edits...)); len(differ) > 0 {
				test.Fatalf("the edit moved %q, which it doesn't reach", differ)
			}
		})
	}
}

// A closure module's require, sum, replace or exclude line moves that module's entry and no other, in whichever file
// of the graph it sits: the root go.mod, the replacement's (libraries/cohere), the nested member's, which alone
// requires golang.org/x/sys, and the sum files, go.work.sum among them. Mutants: sum lines dropped; replace lines
// dropped; the root go.mod read alone, red on the nested member's and the replacement's lines.
func TestAClosureModulesLineMovesItsEntryAlone(test *testing.T) {
	test.Parallel()
	before := moduleGraphValues(test)
	for _, testCase := range []struct {
		name  string
		edit  moduleGraphEdit
		moved string
	}{
		{
			"the root's require bumped",
			moduleGraphEdit{"go.mod", "golang.org/x/tools v0.53.0", "golang.org/x/tools v0.54.0"},
			"golang.org/x/tools",
		},
		{
			"the replacement's require bumped",
			moduleGraphEdit{"libraries/cohere/go.mod", "golang.org/x/tools v0.53.0", "golang.org/x/tools v0.55.0"},
			"golang.org/x/tools",
		},
		{
			"the nested member's require, its only one, bumped",
			moduleGraphEdit{"libraries/cohere/modules/ssa/go.mod", "x/sys v0.50.0", "x/sys v0.51.0"},
			"golang.org/x/sys",
		},
		{
			"an h1 line in the root's go.sum",
			moduleGraphEdit{"go.sum", "golang.org/x/tools v0.53.0 h1:tools=", "golang.org/x/tools v0.53.0 h1:other="},
			"golang.org/x/tools",
		},
		{
			"a /go.mod h1 line in the replacement's go.sum",
			moduleGraphEdit{
				"libraries/cohere/go.sum",
				"golang.org/x/tools v0.53.0/go.mod h1:toolsmod=",
				"golang.org/x/tools v0.53.0/go.mod h1:other=",
			},
			"golang.org/x/tools",
		},
		{
			"an h1 line in the nested member's go.sum",
			moduleGraphEdit{
				"libraries/cohere/modules/ssa/go.sum",
				"golang.org/x/sys v0.50.0 h1:sys=",
				"golang.org/x/sys v0.50.0 h1:other=",
			},
			"golang.org/x/sys",
		},
		{
			"an h1 line in go.work.sum",
			moduleGraphEdit{"go.work.sum", "x/sys v0.50.0 h1:sysworksum=", "x/sys v0.50.0 h1:other="},
			"golang.org/x/sys",
		},
		{
			"a replacement's new version",
			moduleGraphEdit{"go.mod", "example.com/fork v1.2.0", "example.com/fork v1.3.0"},
			"example.com/far",
		},
		{
			"a replacement's new path's sum",
			moduleGraphEdit{"go.sum", "example.com/fork v1.2.0 h1:fork=", "example.com/fork v1.2.0 h1:other="},
			"example.com/far",
		},
		{
			"a directory replacement given an old version",
			moduleGraphEdit{
				"go.mod",
				"replace example.com/cohere => ./libraries/cohere",
				"replace example.com/cohere v0.0.0 => ./libraries/cohere",
			},
			"example.com/cohere",
		},
		{
			"an exclude added",
			moduleGraphEdit{"go.mod", "", "\nexclude golang.org/x/tools v0.52.0\n"},
			"golang.org/x/tools",
		},
		{
			"an exclude added in the nested member",
			moduleGraphEdit{"libraries/cohere/modules/ssa/go.mod", "", "\nexclude golang.org/x/sys v0.49.0\n"},
			"golang.org/x/sys",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			differ := movedEntries(before, moduleGraphValues(test, testCase.edit))
			if want := []string{testCase.moved}; !slices.Equal(differ, want) {
				test.Fatalf("the edit moved %q, want %q alone", differ, want)
			}
		})
	}
}

// A go, toolchain or godebug line of any file of the graph moves the graph's entry and no module's. Mutants: the graph
// entry dropped; the root go.mod read alone, red on the nested member's and the replacement's go lines.
func TestAGoToolchainOrGodebugLineMovesTheGraphEntry(test *testing.T) {
	test.Parallel()
	before := moduleGraphValues(test)
	for _, testCase := range []struct {
		name string
		edit moduleGraphEdit
	}{
		{"the root's go line", moduleGraphEdit{"go.mod", "go 1.27\n", "go 1.27.1\n"}},
		{"the root's toolchain line", moduleGraphEdit{"go.mod", "toolchain go1.27.1", "toolchain go1.27.2"}},
		{"the root's godebug line", moduleGraphEdit{"go.mod", "godebug default=go1.21", "godebug default=go1.22"}},
		{"a godebug block added", moduleGraphEdit{"go.mod", "", "\ngodebug (\n\tpanicnil=1\n)\n"}},
		{
			"the nested member's go line",
			moduleGraphEdit{"libraries/cohere/modules/ssa/go.mod", "go 1.27", "go 1.28"},
		},
		{"the replacement's go line", moduleGraphEdit{"libraries/cohere/go.mod", "go 1.27", "go 1.28"}},
		{"the replacement's toolchain added", moduleGraphEdit{"libraries/cohere/go.mod", "", "\ntoolchain go1.27.3\n"}},
		{"go.work's toolchain line", moduleGraphEdit{"go.work", "toolchain go1.27.1", "toolchain go1.27.2"}},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			differ := movedEntries(before, moduleGraphValues(test, testCase.edit))
			if want := []string{"graph"}; !slices.Equal(differ, want) {
				test.Fatalf("the edit moved %q, want the graph's entry alone", differ)
			}
		})
	}
}
