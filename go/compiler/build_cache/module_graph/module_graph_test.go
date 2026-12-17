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

// closureModules are the modules moduleGraphTree's builds reach, as go list -deps -json names them: the two main
// modules, and four non-main ones, each selected at the highest version the graph requires, or replaced by a directory.
var closureModules = []Module{
	{Path: "example.com/main", Main: true},
	{Path: "example.com/cohere/modules/ssa", Main: true},
	{Path: "example.com/cohere", Version: "v0.0.0", Replace: &Module{Path: "./libraries/cohere"}},
	{Path: "example.com/far", Version: "v1.0.0", Replace: &Module{Path: "example.com/fork", Version: "v1.2.0"}},
	{Path: "golang.org/x/sys", Version: "v0.50.0"},
	{Path: "golang.org/x/tools", Version: "v0.53.0"},
}

// replacing is closureModules with the module at modulePath replaced by replacement.
func replacing(modulePath string, replacement *Module) []Module {
	closure := slices.Clone(closureModules)
	for index, each := range closure {
		if each.Path == modulePath {
			closure[index].Replace = replacement
		}
	}
	return closure
}

// closureSelecting is closureModules with each module selected names at the version it names instead.
func closureSelecting(selected map[string]string) []Module {
	closure := slices.Clone(closureModules)
	for index, each := range closure {
		if version, ok := selected[each.Path]; ok {
			closure[index].Version = version
		}
	}
	return closure
}

// selectionOf is the selection go reports for a build whose closure is closure: each module at its version, replaced as
// the closure replaces it.
func selectionOf(closure []Module) Selection {
	selection := Selection{}
	for _, each := range closure {
		selection[each.Path] = each
	}
	return selection
}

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

// editedTree is moduleGraphTree with edits made.
func editedTree(test *testing.T, edits ...moduleGraphEdit) map[string]string {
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
	return files
}

// moduleGraphValues is each non-main closure module's value, and the graph's under "graph", for moduleGraphTree with
// edits made, valued by Value with the build's closure, closureModules when nil.
func moduleGraphValues(test *testing.T, closure []Module, edits ...moduleGraphEdit) map[string]string {
	test.Helper()
	built := closure
	if built == nil {
		built = closureModules
	}
	entries, valueError := Value(treeReader(editedTree(test, edits...)), true, "", built, selectionOf(built))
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
		files, sums, members    []string
		systemValue, toolsValue string
	}{
		{
			work:    true,
			name:    "work",
			members: []string{"example.com/main", "example.com/cohere/modules/ssa"},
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
			name:    "module .",
			members: []string{"example.com/main"},
			files:   []string{"go.mod", "libraries/cohere/go.mod"},
			sums:    []string{"go.sum", "libraries/cohere/go.sum"},
			toolsValue: "go.mod: require golang.org/x/tools v0.53.0\n" +
				"libraries/cohere/go.mod: require golang.org/x/tools v0.53.0\n" +
				"go.sum: golang.org/x/tools v0.53.0 h1:tools=\n" +
				"go.sum: golang.org/x/tools v0.53.0/go.mod h1:toolsmod=\n" +
				"libraries/cohere/go.sum: golang.org/x/tools v0.53.0/go.mod h1:toolsmod=",
		},
		{
			module:  "libraries/cohere/modules/ssa",
			name:    "module libraries/cohere/modules/ssa",
			members: []string{"example.com/cohere/modules/ssa"},
			files:   []string{"libraries/cohere/modules/ssa/go.mod"},
			sums:    []string{"libraries/cohere/modules/ssa/go.sum"},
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
			// GraphValue and ModuleValue give the values Value's entries hold.
			graphValue, graphValueError := GraphValue(treeReader(moduleGraphTree), testCase.work, testCase.module)
			if graphValueError != nil || graphValue != graph.graphValue() {
				test.Errorf("GraphValue is %q (%v), want %q", graphValue, graphValueError, graph.graphValue())
			}
			// A module's entry is its lines, then what go selects of it.
			selection := selectionOf(closureModules)
			systemEntry := strings.TrimPrefix(testCase.systemValue+"\nselected v0.50.0", "\n")
			toolsEntry := strings.TrimPrefix(testCase.toolsValue+"\nselected v0.53.0", "\n")
			systemValue, moduleValueError := ModuleValue(
				treeReader(moduleGraphTree),
				testCase.work,
				testCase.module,
				"golang.org/x/sys",
				selection,
			)
			if moduleValueError != nil || systemValue != systemEntry {
				test.Errorf("ModuleValue is %q (%v), want %q", systemValue, moduleValueError, systemEntry)
			}
			files, filesError := Files(treeReader(moduleGraphTree), testCase.work, testCase.module)
			if want := slices.Sorted(slices.Values(slices.Concat(testCase.files, testCase.sums))); filesError != nil ||
				!slices.Equal(files, want) {
				test.Errorf("Files is %q (%v), want %q", files, filesError, want)
			}
			if !slices.Equal(graph.members, testCase.members) {
				test.Errorf("the graph's members are %q, want %q", graph.members, testCase.members)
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
			// Value names each non-main module's entry by its graph, the modules sorted and each once, however the
			// closure lists them; a graph that doesn't require a module would refuse it, so each graph's closure is
			// what it requires.
			closure := []Module{{Path: "example.com/main", Main: true}}
			want := Entries{Graph: Entry{Name: "go module graph " + testCase.name, Value: graph.graphValue()}}
			if testCase.systemValue != "" {
				closure = append(closure, Module{Path: "golang.org/x/sys", Version: "v0.50.0"})
				want.Modules = append(
					want.Modules,
					Entry{Name: "go module " + testCase.name + " golang.org/x/sys", Value: systemEntry},
				)
			}
			if testCase.toolsValue != "" {
				tools := Module{Path: "golang.org/x/tools", Version: "v0.53.0"}
				closure = append([]Module{tools}, append(closure, tools)...)
				want.Modules = append(
					want.Modules,
					Entry{Name: "go module " + testCase.name + " golang.org/x/tools", Value: toolsEntry},
				)
			}
			entries, valueError := Value(
				treeReader(moduleGraphTree),
				testCase.work,
				testCase.module,
				closure,
				selection,
			)
			if valueError != nil {
				test.Fatal(valueError)
			}
			if entries.Graph != want.Graph || !slices.Equal(entries.Modules, want.Modules) {
				test.Errorf("Value is\n%+v\nwant\n%+v", entries, want)
			}
			// Declared gives what Value does for the same modules, with no closure to check.
			var declaredPaths []string
			for _, entry := range entries.Modules {
				declaredPaths = append(declaredPaths, strings.TrimPrefix(entry.Name, "go module "+testCase.name+" "))
			}
			declared, declaredError := Declared(
				treeReader(moduleGraphTree),
				testCase.work,
				testCase.module,
				append(declaredPaths, declaredPaths...),
				selection,
			)
			if declaredError != nil ||
				declared.Graph != entries.Graph ||
				!slices.Equal(declared.Modules, entries.Modules) {
				test.Errorf("Declared is\n%+v (%v)\nwant\n%+v", declared, declaredError, entries)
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
	before := moduleGraphValues(test, nil)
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
			if differ := movedEntries(before, moduleGraphValues(test, nil, testCase.edits...)); len(differ) > 0 {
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
	before := moduleGraphValues(test, nil)
	for _, testCase := range []struct {
		name  string
		edit  moduleGraphEdit
		moved string
		// closure is the build's closure after the edit, when the edit changes what go selects or replaces.
		closure []Module
	}{
		{
			"the root's require bumped",
			moduleGraphEdit{"go.mod", "golang.org/x/tools v0.53.0", "golang.org/x/tools v0.54.0"},
			"golang.org/x/tools",
			closureSelecting(map[string]string{"golang.org/x/tools": "v0.54.0"}),
		},
		{
			"the replacement's require bumped",
			moduleGraphEdit{"libraries/cohere/go.mod", "golang.org/x/tools v0.53.0", "golang.org/x/tools v0.55.0"},
			"golang.org/x/tools",
			closureSelecting(map[string]string{"golang.org/x/tools": "v0.55.0"}),
		},
		{
			"the nested member's require, its only one, bumped",
			moduleGraphEdit{"libraries/cohere/modules/ssa/go.mod", "x/sys v0.50.0", "x/sys v0.51.0"},
			"golang.org/x/sys",
			closureSelecting(map[string]string{"golang.org/x/sys": "v0.51.0"}),
		},
		{
			"an h1 line in the root's go.sum",
			moduleGraphEdit{"go.sum", "golang.org/x/tools v0.53.0 h1:tools=", "golang.org/x/tools v0.53.0 h1:other="},
			"golang.org/x/tools",
			nil,
		},
		{
			"a /go.mod h1 line in the replacement's go.sum",
			moduleGraphEdit{
				"libraries/cohere/go.sum",
				"golang.org/x/tools v0.53.0/go.mod h1:toolsmod=",
				"golang.org/x/tools v0.53.0/go.mod h1:other=",
			},
			"golang.org/x/tools",
			nil,
		},
		{
			"an h1 line in the nested member's go.sum",
			moduleGraphEdit{
				"libraries/cohere/modules/ssa/go.sum",
				"golang.org/x/sys v0.50.0 h1:sys=",
				"golang.org/x/sys v0.50.0 h1:other=",
			},
			"golang.org/x/sys",
			nil,
		},
		{
			"an h1 line in go.work.sum",
			moduleGraphEdit{"go.work.sum", "x/sys v0.50.0 h1:sysworksum=", "x/sys v0.50.0 h1:other="},
			"golang.org/x/sys",
			nil,
		},
		{
			"a replacement's new version",
			moduleGraphEdit{"go.mod", "example.com/fork v1.2.0", "example.com/fork v1.3.0"},
			"example.com/far",
			replacing("example.com/far", &Module{Path: "example.com/fork", Version: "v1.3.0"}),
		},
		{
			"a replacement's new path's sum",
			moduleGraphEdit{"go.sum", "example.com/fork v1.2.0 h1:fork=", "example.com/fork v1.2.0 h1:other="},
			"example.com/far",
			nil,
		},
		{
			"a directory replacement given an old version",
			moduleGraphEdit{
				"go.mod",
				"replace example.com/cohere => ./libraries/cohere",
				"replace example.com/cohere v0.0.0 => ./libraries/cohere",
			},
			"example.com/cohere",
			nil,
		},
		{
			"an exclude added",
			moduleGraphEdit{"go.mod", "", "\nexclude golang.org/x/tools v0.52.0\n"},
			"golang.org/x/tools",
			nil,
		},
		{
			"an exclude added in the nested member",
			moduleGraphEdit{"libraries/cohere/modules/ssa/go.mod", "", "\nexclude golang.org/x/sys v0.49.0\n"},
			"golang.org/x/sys",
			nil,
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			differ := movedEntries(before, moduleGraphValues(test, testCase.closure, testCase.edit))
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
	before := moduleGraphValues(test, nil)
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
			differ := movedEntries(before, moduleGraphValues(test, nil, testCase.edit))
			if want := []string{"graph"}; !slices.Equal(differ, want) {
				test.Fatalf("the edit moved %q, want the graph's entry alone", differ)
			}
		})
	}
}

// Value refuses, with no entries, a graph it can't value whole from the tree: a member or replacement outside it, no
// go.work for a workspace, a go.mod that doesn't lex, a member with no go.mod, a module selected at a version other
// than the highest the graph's go.mod files require (above it, below it, or required by none of them: plan 3.1), a
// selected or required version that isn't one, a replacement no directive go applies states (a module's or a
// directory's, one stated only by a replacement's go.mod, one stated for another version, one go.work's overrides), a
// replace the tree states that the build didn't use, and a workspace whose main modules aren't go.work's members (plan
// 3.7). Mutants: the out-of-tree check dropped, red on the first three, whose outside files the reader holds; the
// selection guard skipped; the version parse check dropped; the replacement check dropped; the unused replace check
// dropped; a versioned replacement's precedence dropped; the main-module check skipped.
func TestValueRefusesAGraphItCantValueWhole(test *testing.T) {
	test.Parallel()
	outsider := "module example.com/outsider\n\ngo 1.27\n"
	for _, testCase := range []struct {
		name    string
		edits   []moduleGraphEdit
		removed []string
		closure []Module
		want    string
	}{
		{
			name: "a use naming an absolute path",
			edits: []moduleGraphEdit{
				{"go.work", "\t./libraries/cohere/modules/ssa\n", "\t./libraries/cohere/modules/ssa\n\t/outside\n"},
				{"/outside/go.mod", "", outsider},
			},
			want: "the module graph reads /outside, outside the tree",
		},
		{
			name: "a use naming a directory above the tree",
			edits: []moduleGraphEdit{
				{"go.work", "\t./libraries/cohere/modules/ssa\n", "\t./libraries/cohere/modules/ssa\n\t../outside\n"},
				{"../outside/go.mod", "", outsider},
			},
			want: "the module graph reads ../outside, outside the tree",
		},
		{
			name: "a replace naming a directory above the tree",
			edits: []moduleGraphEdit{
				{"go.mod", "", "\nreplace example.com/outsider => ../outside\n"},
				{"../outside/go.mod", "", outsider},
			},
			want: "the module graph reads ../outside, outside the tree",
		},
		{name: "no go.work", removed: []string{"go.work"}, want: "the tree has no go.work"},
		{
			name:  "a go.mod that doesn't lex",
			edits: []moduleGraphEdit{{"libraries/cohere/go.mod", "", "\nrequire \"example.com/unended v1.0.0\n"}},
			want:  "libraries/cohere/go.mod: line 7: a string that doesn't end on its line",
		},
		{
			name:    "a member with no go.mod",
			removed: []string{"libraries/cohere/modules/ssa/go.mod"},
			want:    "the module graph's member libraries/cohere/modules/ssa has no go.mod the tree holds",
		},
		{
			name:    "a module selected above every require",
			closure: closureSelecting(map[string]string{"golang.org/x/tools": "v0.60.0"}),
			want:    "golang.org/x/tools is selected at v0.60.0, and the highest version the module graph's go.mod files require is v0.53.0",
		},
		{
			name:    "a module selected below the highest require",
			closure: closureSelecting(map[string]string{"golang.org/x/sys": "v0.49.0"}),
			want:    "golang.org/x/sys is selected at v0.49.0, and the highest version the module graph's go.mod files require is v0.50.0",
		},
		{
			name:    "a module no go.mod of the graph requires",
			closure: append(slices.Clone(closureModules), Module{Path: "example.com/stray", Version: "v1.0.0"}),
			want:    "example.com/stray is selected at v1.0.0, and no go.mod of the module graph requires it",
		},
		{
			name: "a module replacement no file states",
			closure: replacing(
				"example.com/far",
				&Module{Path: "example.com/fork", Version: "v1.3.0"},
			),
			want: "example.com/far v1.0.0 is replaced by example.com/fork v1.3.0, and the replace directives the tree's go.work and members apply to it state [\"example.com/fork v1.2.0\"]",
		},
		{
			name:    "a directory replacement no file states",
			closure: replacing("example.com/cohere", &Module{Path: "./elsewhere"}),
			want:    "example.com/cohere v0.0.0 is replaced by ./elsewhere , and the replace directives",
		},
		{
			name:    "a replacement no file states for a module the tree doesn't replace",
			closure: replacing("golang.org/x/sys", &Module{Path: "example.com/sysfork", Version: "v0.50.0"}),
			want:    "golang.org/x/sys v0.50.0 is replaced by example.com/sysfork v0.50.0, and the replace directives the tree's go.work and members apply to it state []",
		},
		{
			name: "a replacement stated only by a go.mod go doesn't apply, a replacement's",
			edits: []moduleGraphEdit{
				{"libraries/cohere/go.mod", "", "\nreplace golang.org/x/sys => example.com/sysfork v0.50.0\n"},
			},
			closure: replacing("golang.org/x/sys", &Module{Path: "example.com/sysfork", Version: "v0.50.0"}),
			want:    "golang.org/x/sys v0.50.0 is replaced by example.com/sysfork v0.50.0",
		},
		{
			name: "a replacement stated for another version than the selected one",
			edits: []moduleGraphEdit{{
				"go.mod",
				"replace example.com/far => example.com/fork v1.2.0",
				"replace example.com/far v0.9.0 => example.com/fork v1.2.0",
			}},
			want: "example.com/far v1.0.0 is replaced by example.com/fork v1.2.0",
		},
		{
			name:  "a member's replacement that go.work's overrides",
			edits: []moduleGraphEdit{{"go.work", "", "\nreplace example.com/far => example.com/fork v1.4.0\n"}},
			want:  "example.com/far v1.0.0 is replaced by example.com/fork v1.2.0, and the replace directives the tree's go.work and members apply to it state [\"example.com/fork v1.4.0\"]",
		},
		{
			name: "a replace the tree states that the build didn't use",
			edits: []moduleGraphEdit{
				{"go.mod", "", "\nreplace golang.org/x/sys => example.com/sysfork v0.50.0\n"},
			},
			want: "golang.org/x/sys v0.50.0 isn't replaced in the build, and the tree replaces it (go.mod line 22: replace golang.org/x/sys => example.com/sysfork v0.50.0)",
		},
		{
			name: "a wildcard replacement where a versioned one names the selected version",
			edits: []moduleGraphEdit{
				{"go.mod", "", "\nreplace example.com/far v1.0.0 => example.com/fork v1.5.0\n"},
			},
			want: "example.com/far v1.0.0 is replaced by example.com/fork v1.2.0, and the replace directives the tree's go.work and members apply to it state [\"example.com/fork v1.5.0\"]",
		},
		{
			name:    "a selected version that isn't one",
			closure: closureSelecting(map[string]string{"golang.org/x/tools": "latest"}),
			want:    "golang.org/x/tools is selected at \"latest\" and required at [\"v0.53.0\" \"v0.53.0\"], and \"latest\" isn't a module version",
		},
		{
			name:  "a required version that isn't one",
			edits: []moduleGraphEdit{{"libraries/cohere/go.mod", "", "\nrequire golang.org/x/sys banana\n"}},
			want:  "golang.org/x/sys is selected at \"v0.50.0\" and required at [\"banana\" \"v0.50.0\"], and \"banana\" isn't a module version",
		},
		{
			name:    "a main module no member declares",
			closure: append(slices.Clone(closureModules), Module{Path: "example.com/elsewhere", Main: true}),
			want:    "example.com/elsewhere is a main module of the build, and no member of the tree's go.work declares it",
		},
		{
			name: "a member's module taken as a dependency",
			closure: append(
				slices.DeleteFunc(
					slices.Clone(closureModules),
					func(each Module) bool { return each.Path == "example.com/cohere/modules/ssa" },
				),
				Module{
					Path:    "example.com/cohere/modules/ssa",
					Version: "v0.0.0",
					Replace: &Module{Path: "./libraries/cohere/modules/ssa"},
				},
			),
			want: "example.com/cohere/modules/ssa is declared by a member of the tree's go.work, and the build takes it as a dependency",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			files := editedTree(test, testCase.edits...)
			for _, name := range testCase.removed {
				delete(files, name)
			}
			closure := testCase.closure
			if closure == nil {
				closure = closureModules
			}
			entries, valueError := Value(treeReader(files), true, "", closure, selectionOf(closure))
			if valueError == nil || !strings.Contains(valueError.Error(), testCase.want) {
				test.Fatalf("Value says %v, want an error holding %q", valueError, testCase.want)
			}
			if entries.Graph != (Entry{}) || entries.Modules != nil {
				test.Fatalf("Value refused with entries: %+v", entries)
			}
		})
	}
}

// The selection guard passes a module selected at the highest version the graph's go.mod files require, however many
// lower ones others require (x/sys at v0.33.0 by a replacement and v0.50.0 by the nested member, as adamic's shims and
// cohere require it), a module a directory replaces, whatever version go names it at, a replacement the root go.mod
// states, a module unreplaced whose other version the tree replaces, and a versioned replacement beside a wildcard one.
func TestValuePassesWhatTheGraphsGoModsSelect(test *testing.T) {
	test.Parallel()
	files := editedTree(test, moduleGraphEdit{"libraries/cohere/go.mod", "", "\nrequire golang.org/x/sys v0.33.0\n"})
	closure := slices.Clone(closureModules)
	for index := range closure {
		if closure[index].Path == "example.com/cohere" {
			closure[index].Version = "v9.9.9"
		}
	}
	entries, valueError := Value(treeReader(files), true, "", closure, selectionOf(closure))
	if valueError != nil {
		test.Fatal(valueError)
	}
	// A replace the tree states for a version the build doesn't select doesn't apply, so the module unreplaced passes.
	otherVersion := editedTree(
		test,
		moduleGraphEdit{"go.mod", "", "\nreplace golang.org/x/sys v0.49.0 => example.com/sysfork v0.49.0\n"},
	)
	_, otherVersionError := Value(treeReader(otherVersion), true, "", closureModules, selectionOf(closureModules))
	if otherVersionError != nil {
		test.Fatalf("a replace of a version the build doesn't select: %v", otherVersionError)
	}
	// A versioned replacement beside a wildcard one for the same path is the one go applies at its version.
	versioned := editedTree(
		test,
		moduleGraphEdit{"go.mod", "", "\nreplace example.com/far v1.0.0 => example.com/fork v1.5.0\n"},
	)
	versionedClosure := replacing("example.com/far", &Module{Path: "example.com/fork", Version: "v1.5.0"})
	_, versionedError := Value(treeReader(versioned), true, "", versionedClosure, selectionOf(versionedClosure))
	if versionedError != nil {
		test.Fatalf("a versioned replacement beside a wildcard one: %v", versionedError)
	}
	// A replacement a member's go.mod states passes: the one go.work outside the tree could add, once the tree says it.
	stated := editedTree(
		test,
		moduleGraphEdit{"go.mod", "", "\nreplace golang.org/x/sys => example.com/sysfork v0.50.0\n"},
	)
	statedClosure := replacing("golang.org/x/sys", &Module{Path: "example.com/sysfork", Version: "v0.50.0"})
	if _, statedError := Value(
		treeReader(stated),
		true,
		"",
		statedClosure,
		selectionOf(statedClosure),
	); statedError != nil {
		test.Fatalf("a replacement the root go.mod states: %v", statedError)
	}
	if len(entries.Modules) != 4 {
		test.Fatalf(
			"Value gives %d module entries, want the closure's 4 non-main ones: %+v",
			len(entries.Modules),
			entries,
		)
	}
}

// A module's entry holds what go selects of it, so a selection that moves while every line of the tree stays (a module
// outside the tree raising it) moves that module's entry alone, in Value's, Declared's and ModuleValue's values alike:
// a version raised, a replacement go applies, and a module go no longer selects. Mutant: the selection left out of the
// value.
func TestASelectionThatMovesMovesItsModulesEntry(test *testing.T) {
	test.Parallel()
	read := treeReader(moduleGraphTree)
	declared := func(selection Selection) map[string]string {
		test.Helper()
		modulePaths := []string{"golang.org/x/sys", "golang.org/x/tools"}
		entries, declaredError := Declared(read, true, "", modulePaths, selection)
		if declaredError != nil {
			test.Fatal(declaredError)
		}
		values := map[string]string{"graph": entries.Graph.Value}
		for _, entry := range entries.Modules {
			moduleValue, moduleValueError := ModuleValue(
				read,
				true,
				"",
				strings.TrimPrefix(entry.Name, "go module work "),
				selection,
			)
			if moduleValueError != nil || moduleValue != entry.Value {
				test.Fatalf("ModuleValue is %q (%v), Declared's entry %q", moduleValue, moduleValueError, entry.Value)
			}
			values[strings.TrimPrefix(entry.Name, "go module work ")] = entry.Value
		}
		return values
	}
	before := declared(selectionOf(closureModules))
	for _, testCase := range []struct {
		name      string
		selection Selection
	}{
		{"raised", selectionOf(closureSelecting(map[string]string{"golang.org/x/sys": "v0.51.0"}))},
		{
			"replaced",
			selectionOf(replacing("golang.org/x/sys", &Module{Path: "example.com/sysfork", Version: "v0.50.0"})),
		},
		{
			"no longer selected",
			selectionOf(slices.DeleteFunc(
				slices.Clone(closureModules),
				func(each Module) bool { return each.Path == "golang.org/x/sys" },
			)),
		},
	} {
		if differ := movedEntries(before, declared(testCase.selection)); !slices.Equal(
			differ,
			[]string{"golang.org/x/sys"},
		) {
			test.Errorf("x/sys's selection %s moved %q, want x/sys's entry alone", testCase.name, differ)
		}
	}
}

// Versions order as golang.org/x/mod/semver orders them: by number, a prerelease and a pseudo-version below their
// release, build metadata ignored, shorthands filled with zeros, and anything that isn't a version below every one.
func TestVersionsOrderAsSemanticVersions(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		left, right string
		want        int
	}{
		{"v0.50.0", "v0.50.0", 0},
		{"v0.33.0", "v0.50.0", -1},
		{"v0.9.0", "v0.10.0", -1},
		{"v1.10.0", "v1.9.9", 1},
		{"v2.0.0", "v10.0.0", -1},
		{"v1.0.0-rc.1", "v1.0.0", -1},
		{"v1.0.0-alpha", "v1.0.0-alpha.1", -1},
		{"v1.0.0-alpha.2", "v1.0.0-alpha.10", -1},
		{"v1.0.0-1", "v1.0.0-alpha", -1},
		{"v0.0.0-20260822123354-58e940e0d230", "v0.0.0-20230207041349-798e818bf904", 1},
		{"v0.0.0-20260822123354-58e940e0d230", "v0.0.1", -1},
		{"v2.1.3+incompatible", "v2.1.3", 0},
		{"v1", "v1.0.0", 0},
		{"v1.2", "v1.2.0", 0},
		{"v1.02.0", "v0.0.1", -1},
		{"1.0.0", "v0.0.1", -1},
		{"garbage", "also garbage", 0},
	} {
		if got := compareVersions(testCase.left, testCase.right); got != testCase.want {
			test.Errorf("compareVersions(%q, %q) = %d, want %d", testCase.left, testCase.right, got, testCase.want)
		}
		if got := compareVersions(testCase.right, testCase.left); got != -testCase.want {
			test.Errorf("compareVersions(%q, %q) = %d, want %d", testCase.right, testCase.left, got, -testCase.want)
		}
	}
}
