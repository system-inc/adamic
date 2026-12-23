package build_cache

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// goModHead is the module and go lines every case's go.mod opens with, so go accepts the file.
const goModHead = "module example.com/main\n\ngo 1.25\n"

// The local replacements module_graph.FileReplacements reads from a go.mod are go's own: for every shape of replace
// directive go accepts, the New paths go mod edit -json reports with no version, in its order. Loom's runners refuse
// go mod edit, so the parser answers in its place, and go itself is the oracle, run on each file. Two shapes go refuses
// are left out because no go.mod holds them: a backquoted path (go reads only "-quoted strings) and a leading
// byte-order mark.
// Mutants, each failing a named case: a versioned replacement counted ("versioned replacements left out"); a block's
// entries ignored ("a block of several"); a comment line read as a directive ("comments everywhere"); a quoted path's
// quotes stripped without unquoting its escapes ("quoted escapes"); a line split at its first "=>" ("an old path
// quoting =>"); a "//" inside a quoted path taken for a comment ("comments everywhere"); an unquoted path read past
// the "//" that ends it ("a comment ending an unquoted path"); a line matched by the prefix "replace" ("replace in
// other names"); "replace(" unread as a block ("a block with no space before its paren"); CRLF's "\r" kept in a path
// ("CRLF line endings"); a one-line "replace ()" read as a directive ("empty blocks"); a quoted token taken for the
// punctuation it spells, "=>" for the arrow or ")" for a block's end ("an old path that is a quoted =>", "quoted
// parens as a block's old paths"); every replacement kept where go keeps only the last of those replacing one module
// at one version, in the last one's place ("the same module replaced twice", "a later replacement of the same module
// wins", "an identical duplicate inside a block and across one").
func TestGoModReplacementsAreGosForEveryShapeOfReplace(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, content string }{
		{"no replace at all", goModHead + "\nrequire example.com/x v1.0.0\n"},
		{"one line", goModHead + "\nreplace example.com/a => ../a\n"},
		{"a block of several", goModHead +
			"\nreplace (\n\texample.com/a => ../a\n\texample.com/b => ./b\n\texample.com/c => /absolute/c\n)\n"},
		{"versioned replacements left out", goModHead +
			"\nreplace example.com/a => example.com/fork v1.2.3\n\nreplace (\n\texample.com/b => ../b\n\texample.com/c => example.com/c-fork v0.0.0-20240101000000-abcdefabcdef\n\texample.com/d => ../d\n)\n"},
		{"an old-side version", goModHead +
			"\nreplace example.com/a v1.0.0 => ../a\n\nreplace (\n\texample.com/b v1.2.0 => example.com/fork v1.3.0\n\texample.com/c v2.0.0+incompatible => ./c\n)\n"},
		{"quoted paths with a space", goModHead +
			"\nreplace \"example.com/a\" => \"../a b\"\n\nreplace (\n\t\"example.com/c\" v1.0.0 => \"./c d\"\n)\n"},
		{
			"quoted escapes",
			goModHead + "\nreplace example.com/a => \"../a\\x20b\\u00e9\"\nreplace example.com/b => \"../b\\\"q\"\n",
		},
		{"an old path quoting =>", goModHead + "\nreplace \"example.com/a => ../decoy\" => ../real\n"},
		{"an old path that is a quoted =>", goModHead + "\nreplace \"=>\" => ../arrow\n"},
		{
			"quoted parens as a block's old paths",
			goModHead + "\nreplace (\n\t\")\" => ../close\n\t\"(\" => ../open\n\texample.com/a => ../a\n)\n",
		},
		{
			"quoted replace and // as old paths",
			goModHead + "\nreplace \"replace\" => ../word\nreplace \"//\" => \"../c//d\"\n",
		},
		{"a quoted new path holding =>", goModHead + "\nreplace example.com/a => \"../a => b\"\n"},
		{"comments everywhere", goModHead +
			"\n// replace example.com/decoy => ../decoy\nreplace example.com/a => ../a // at the end of a line\n\nreplace (\n\t// on its own line, inside a block\n\t// example.com/decoy => ../decoy\n\texample.com/b => \"../b//c\" // a // inside a quoted path is the path's\n\texample.com/c => \"../c // d\"\n)\n"},
		{"a comment ending an unquoted path", goModHead +
			"\nreplace example.com/a => ../a//not part of the path\nreplace example.com/b => ./b// neither\n"},
		{"absolute and ./ and bare dots", goModHead +
			"\nreplace (\n\texample.com/a => /absolute/a\n\texample.com/b => ./b\n\texample.com/c => .\n\texample.com/d => ..\n\texample.com/e => C:/windows/e\n\texample.com/f => ../ünïcode@v1\n)\n"},
		{"spread among other blocks", goModHead +
			"\ntoolchain go1.25.1\n\ngodebug default=go1.21\n\nrequire (\n\texample.com/x v1.0.0 // indirect\n\texample.com/y v1.1.0\n)\n\nreplace example.com/a => ../a\n\nexclude (\n\texample.com/x v0.9.0\n)\n\nreplace (\n\texample.com/b => ../b\n)\n\nretract [v1.0.0, v1.0.5] // a range\n\nretract (\n\tv0.1.0 // a mistake\n)\n\ntool example.com/x/cmd/tool\n\nreplace example.com/c => example.com/c-fork v1.0.0\n\nignore ./node_modules\n\nreplace example.com/d => ./d\n"},
		{"CRLF line endings", strings.ReplaceAll(
			goModHead+
				"\nreplace example.com/a => ../a\n\nreplace ( // a comment\n\texample.com/b => \"../b\"\n\texample.com/c => ./c // trailing\n)\n",
			"\n",
			"\r\n",
		)},
		{
			"a block whose parens carry comments",
			goModHead + "\nreplace ( // opens the block\n\texample.com/a => ../a\n) // closes it\n",
		},
		{"tabs and spaces", goModHead +
			"\nreplace\texample.com/a\t=>\t../a\nreplace   example.com/b   v1.0.0   =>   ../b   \n\nreplace (\n    example.com/c => ../c\n\t \texample.com/d\t => \t./d\t\n)\n"},
		{"empty blocks", goModHead + "\nreplace ()\n\nreplace (\n)\n\nreplace (\n\n\t// nothing but a comment\n\n)\n"},
		{"a block with no space before its paren", goModHead + "\nreplace(\n\texample.com/a => ../a\n)\n"},
		{
			"blank lines inside a block",
			goModHead + "\nreplace (\n\n\texample.com/a => ../a\n\n\n\texample.com/b => ../b\n\n)\n",
		},
		{
			"replace in other names",
			"module example.com/replace\n\ngo 1.25\n\nrequire replace.example.com/x v1.0.0\n\nrequire (\n\treplace.example.com/y v1.0.0\n)\n\nreplace replace.example.com/x => ../replace\n",
		},
		{"the same module replaced twice", goModHead +
			"\nreplace example.com/a => ../a\nreplace example.com/a v1.0.0 => ../a1\nreplace example.com/b => ../b\nreplace example.com/b => ../b\n"},
		{"a later replacement of the same module wins", goModHead +
			"\nreplace example.com/m => ../m1\nreplace example.com/b => ../b\nreplace \"example.com/m\" => ../m2\nreplace example.com/q => ../q\nreplace example.com/q => example.com/fork v1.0.0\nreplace example.com/r => example.com/fork v1.0.0\nreplace (\n\texample.com/r => ../r\n)\n"},
		{"an identical duplicate inside a block and across one", goModHead +
			"\nreplace (\n\texample.com/a => ../a\n\texample.com/b => ../b\n\texample.com/a => ../a\n)\n\nreplace example.com/b => ../b\n\nreplace (\n\texample.com/c v1.0.0 => ../c1\n\texample.com/c v1.1.0 => ../c2\n\texample.com/c => ../c\n)\n"},
		{"no newline at the end", goModHead + "\nreplace example.com/a => ../a"},
		{"no newline after a closing paren", goModHead + "\nreplace (\n\texample.com/a => ../a\n)"},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			// Reads: go.mod
			write(test, directory, "go.mod", testCase.content)
			want := goEditReplacements(test, "mod", filepath.Join(directory, "go.mod"))
			got, fileReplacementsError := module_graph.FileReplacements([]byte(testCase.content))
			if fileReplacementsError != nil {
				test.Fatalf("FileReplacements: %v\n%s", fileReplacementsError, testCase.content)
			}
			if !slices.Equal(got, want) {
				test.Fatalf("FileReplacements says %q, go says %q, of\n%s", got, want, testCase.content)
			}
		})
	}
}

// go.work's local replacements are read by module_graph.FileReplacements too, as localReplacements reads them, and are
// go's own: go work edit -json is the oracle, as go mod edit -json is the go.mod's above, for go.work's shapes of
// replace. Its parser is go.mod's, so the shapes are fewer: one line, a block, a versioned one left out, a quoted path,
// comments, and a module replaced twice, where go keeps the later. Mutant: every replacement of a module kept, red on
// "the same module replaced twice".
func TestGoWorkReplacementsAreGos(test *testing.T) {
	test.Parallel()
	const goWorkHead = "go 1.25\n\nuse .\n"
	for _, testCase := range []struct{ name, content string }{
		{"no replace at all", goWorkHead},
		{"one line", goWorkHead + "\nreplace example.com/a => ../a\n"},
		{"a block of several", goWorkHead + "\nreplace (\n\texample.com/a => ../a\n\texample.com/b => ./b\n)\n"},
		{"versioned replacements left out", goWorkHead +
			"\nreplace example.com/a => example.com/fork v1.2.3\nreplace example.com/b v1.0.0 => ./b\n"},
		{"a quoted path with a space", goWorkHead + "\nreplace \"example.com/a\" => \"../a b\"\n"},
		{"comments everywhere", goWorkHead +
			"\n// replace example.com/decoy => ../decoy\nreplace ( // a block\n\texample.com/a => ../a // trailing\n)\n"},
		{"the same module replaced twice", goWorkHead +
			"\nreplace example.com/m => ../m1\nreplace example.com/b => ../b\nreplace example.com/m => ../m2\n"},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			write(test, directory, "go.work", testCase.content)
			want := goEditReplacements(test, "work", filepath.Join(directory, "go.work"))
			got, fileReplacementsError := module_graph.FileReplacements([]byte(testCase.content))
			if fileReplacementsError != nil {
				test.Fatalf("FileReplacements: %v\n%s", fileReplacementsError, testCase.content)
			}
			if !slices.Equal(got, want) {
				test.Fatalf("FileReplacements says %q, go says %q, of\n%s", got, want, testCase.content)
			}
		})
	}
}

// Every go.mod the tree carries, its own and each checked-out submodule's (cohere's TypeScript shims replace one
// another), reads to go's local replacements: the parser meets the files the recipe reads, not only the shapes above.
// The tree's files are the ones Tracked names, so a runner's source, which has no .git, lists them from its manifest.
// Mutants: a block's entries ignored (the root go.mod replaces in a block); every replacement kept where go keeps the
// last of a module's (the root go.mod replaces the TypeScript shim's parser twice).
func TestGoModReplacementsAreGosForEveryTrackedGoMod(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	var found []string
	// Reads: */go.mod
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(name string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() {
			if name != root &&
				(entry.Name() == ".git" || entry.Name() == "node_modules" || !Tracked(root, name, true)) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() == "go.mod" && Tracked(root, name, false) {
			found = append(found, name)
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	if !slices.Contains(found, filepath.Join(root, "go.mod")) {
		test.Fatalf("the tree's own go.mod isn't among the %d found: %q", len(found), found)
	}
	for _, name := range found {
		relative, relativePathError := filepath.Rel(root, name)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		test.Run(relative, func(test *testing.T) {
			// Each go.mod is only read, by this subtest and by go mod edit -json, so the subtests run side by side.
			test.Parallel()
			content, readError := os.ReadFile(name)
			if readError != nil {
				test.Fatal(readError)
			}
			want := goEditReplacements(test, "mod", name)
			got, fileReplacementsError := module_graph.FileReplacements(content)
			if fileReplacementsError != nil {
				test.Fatalf("FileReplacements: %v", fileReplacementsError)
			}
			if !slices.Equal(got, want) {
				test.Fatalf("FileReplacements says %q, go says %q", got, want)
			}
		})
	}
	test.Logf("%d go.mod files", len(found))
}

// The tree's go.work.sum holds every checksum the workspace needs, so go never writes one beside the go.work: a
// product's key runs go list in the tree's root workspace (goRequest.keyInputs), and a unit's source is shared by every
// later unit of its tree on the box, so a sum go wrote there was one unit's write reaching the next (#2t2zgkf). It's
// checked as a runner's closed source would meet it: a copy of the root go.work naming the same modules by their
// absolute paths, beside a copy of the tree's go.work.sum, both read-only, listed by go itself over every package of
// the workspace and their tests, which must read and write nothing more. Mutant: any one line of the sums left out, red
// on the write.
func TestTheWorkspaceSumsAreWholeSoGoWritesNoneBesideTheWork(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	work, sums := filepath.Join(test.TempDir(), "workspace"), ""
	if createDirectoryError := os.Mkdir(work, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	test.Cleanup(func() {
		if changeModeError := os.Chmod(work, 0o755); changeModeError != nil {
			test.Error(changeModeError)
		}
	})
	run := func(arguments ...string) []byte {
		test.Helper()
		command := toolchain.CommandIn(root, "go", arguments...)
		command.Env = append(command.Env, "GOWORK="+filepath.Join(work, "go.work"))
		output, outputError := command.Output()
		if outputError != nil {
			var exit *exec.ExitError
			if errors.As(outputError, &exit) {
				test.Fatalf("go %s: %v\n%s", strings.Join(arguments, " "), outputError, exit.Stderr)
			}
			test.Fatalf("go %s: %v", strings.Join(arguments, " "), outputError)
		}
		return output
	}
	// Reads: go.work
	for _, name := range []string{"go.work", "go.work.sum"} {
		content, readError := os.ReadFile(filepath.Join(root, name))
		if readError != nil {
			test.Fatalf("the tree's %s: %v", name, readError)
		}
		if name == "go.work.sum" {
			sums = string(content)
		}
		if writeError := os.WriteFile(filepath.Join(work, name), content, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	var file struct {
		Use []struct{ DiskPath string }
	}
	if decodeError := json.Unmarshal(run("work", "edit", "-json"), &file); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(file.Use) == 0 {
		test.Fatal("the root go.work uses no module")
	}
	edit := []string{"work", "edit"}
	for _, use := range file.Use {
		module := filepath.Join(root, filepath.FromSlash(use.DiskPath))
		if _, statError := os.Stat(filepath.Join(module, "go.mod")); statError != nil {
			test.Fatalf(
				"the workspace's module %s isn't in this tree, as a checkout without its submodules: %v",
				use.DiskPath,
				statError,
			)
		}
		edit = append(edit, "-dropuse="+use.DiskPath, "-use="+module)
	}
	run(edit...)
	for _, name := range []string{"go.work", "go.work.sum"} {
		if changeModeError := os.Chmod(filepath.Join(work, name), 0o444); changeModeError != nil {
			test.Fatal(changeModeError)
		}
	}
	if changeModeError := os.Chmod(work, 0o555); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	// go list resolves every workspace package's //go:embed patterns, its tests' too, so a missing embedded file fails
	// the list while its bytes don't matter. These two lie outside this package's closure.
	// Reads paths: go/internal/host_configuration/configurations.json
	// Reads paths: go/tests/oracle/testdata/backend_divergences.json
	// It opens these two as well, so they are held by what they hold.
	// Reads: go/command/adamic_stock_js/transpile.cjs
	// Reads: go/command/steward/unit_key/build_floor/baseline.json
	run("list", "-deps", "-test", "-json", "all")
	after, readError := os.ReadFile(filepath.Join(work, "go.work.sum"))
	if readError != nil || string(after) != sums {
		test.Fatalf("go changed the workspace's sums (%v):\n%s", readError, after)
	}
	if entries, readDirectoryError := os.ReadDir(work); readDirectoryError != nil || len(entries) != 2 {
		test.Fatalf(
			"the workspace holds %d entries after go list, want its go.work and go.work.sum alone (%v)",
			len(entries),
			readDirectoryError,
		)
	}
}

// goEditReplacements is go's answer for the go.mod or go.work at name, as go <kind> edit -json reads it (kind is mod or
// work): each replacement's New path that names no version, in the order go lists them. A file go refuses fails the
// test, since no tree holds it.
func goEditReplacements(test *testing.T, kind, name string) []string {
	test.Helper()
	output, outputError := toolchain.CommandIn(filepath.Dir(name), "go", kind, "edit", "-json", name).Output()
	if outputError != nil {
		var exit *exec.ExitError
		if errors.As(outputError, &exit) {
			test.Fatalf("go %s edit -json refuses the file: %v\n%s", kind, outputError, exit.Stderr)
		}
		test.Fatalf("go %s edit -json: %v", kind, outputError)
	}
	var file struct {
		Replace []struct {
			New struct{ Path, Version string }
		}
	}
	if decodeError := json.Unmarshal(output, &file); decodeError != nil {
		test.Fatalf("go %s edit -json: %v\n%s", kind, decodeError, output)
	}
	var paths []string
	for _, replacement := range file.Replace {
		if replacement.New.Version == "" {
			paths = append(paths, replacement.New.Path)
		}
	}
	return paths
}
