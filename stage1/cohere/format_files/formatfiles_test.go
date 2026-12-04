// Package format_files holds the test of stage 1's fifth slice: cohere's format walk, which files a
// tree offers the formatter and why each other one was left, ported to Adamic (the .ts files beside this
// one, with the gitignore slice's matcher), compiled natively by stage 0 and run on Node, walking the
// same trees on disk that Go cohere walks and answering byte for byte as it does.
package format_files

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
)

// repository is the repository's root, from this package's directory.
const repository = "../../.."

// portFiles are the port and its driver.
var portFiles = []string{"golang.ts", "disk.ts", "enumerate.ts", "main.ts"}

// gitignoreFiles are the gitignore slice's files the port imports, copied beside it as ../gitignore.
var gitignoreFiles = []string{
	"path.ts",
	"position_set.ts",
	"glob.ts",
	"strings.ts",
	"sha.ts",
	"source.ts",
	"rule.ts",
	"gitignore.ts",
	"tracked_index.ts",
	"matcher.ts",
	"patterns.ts",
}

// generatedSeed fixes the generated trees, so a failure names trees anyone can make again. Setting
// COHERE_FORMATFILES_SEED asks for others, and COHERE_FORMATFILES_GENERATED for more or fewer of them.
const generatedSeed = 20261005

// run is one execution's observable behavior.
type run struct {
	stdout   []byte
	stderr   []byte
	exitCode int
}

// mutant is one change to one port file.
type mutant struct {
	name, file, from, to string
}

var mutants = []mutant{
	{
		name: "Adamic files declined instead of held back",
		file: "enumerate.ts",
		from: "if(path.endsWith('.a') && base(path) !== '.a') {",
		to:   "if(path.endsWith('.a') && base(path) !== '.a' && false) {",
	},
	{
		name: "a bare .a name held back as Adamic",
		file: "enumerate.ts",
		from: "if(path.endsWith('.a') && base(path) !== '.a') {",
		to:   "if(path.endsWith('.a')) {",
	},
	{
		name: "uppercase .A held back as Adamic",
		file: "enumerate.ts",
		from: "if(path.endsWith('.a') && base(path) !== '.a') {",
		to:   "if(path.toLowerCase().endsWith('.a') && base(path) !== '.a') {",
	},
	// JavaScript's lowercasing for Go's: U+0130 becomes two characters, and Σ ending a word ς.
	{
		name: "an extension lowercased as JavaScript does",
		file: "enumerate.ts",
		from: "let extension = goToLower(ext(path));",
		to:   "let extension = ext(path).toLowerCase();",
	},
	// The declined extensions in UTF-16 order, where Go's map is printed in UTF-8's: U+FF41 and U+1F600
	// trade places.
	{
		name: "the declined extensions sorted by UTF-16 unit",
		file: "main.ts",
		from: "return [...counts.keys()].sort(compareCodePoints);",
		to:   "return [...counts.keys()].sort((left, right) => (left < right ? -1 : left > right ? 1 : 0));",
	},
	// A symbolic link round a loop taken for nothing, as fileStatus's failure says, where Lstat finds the
	// link: the port's own first mistake, which the cases found.
	{
		name: "a link round a loop taken for nothing",
		file: "disk.ts",
		from: "if(!status.message.endsWith(': permission denied')) {",
		to:   "if(status.message.endsWith(': no such file')) {",
	},
	// The quoting's fast path missing DEL, or a quote, which a file's name can hold.
	{
		name: "DEL passed by the quoting's fast path",
		file: "main.ts",
		from: "if(unit < 0x20 || unit === 0x7f || unit === 0x22 || unit === 0x5c) {",
		to:   "if(unit < 0x20 || unit === 0x22 || unit === 0x5c) {",
	},
	{
		name: "a quote passed by the quoting's fast path",
		file: "main.ts",
		from: "if(unit < 0x20 || unit === 0x7f || unit === 0x22 || unit === 0x5c) {",
		to:   "if(unit < 0x20 || unit === 0x7f || unit === 0x5c) {",
	},
	// A symbolic link to nothing taken for nothing, as fileStatus says, where Lstat finds the link.
	{
		name: "a link to nothing taken for nothing",
		file: "disk.ts",
		from: "if(listing.kind === 'Ok' && listing.names.includes(base(path))) {",
		to:   "if(listing.kind === 'Ok' && listing.names.includes(base(path)) && listing.names.length < 0) {",
	},
	// filepath.Ext of a name ending in a dot is the dot; dropping it declines o. as (none).
	{
		name: "a trailing dot no extension",
		file: "golang.ts",
		from: "            return path.slice(index);",
		to:   "            return index === path.length - 1 ? '' : path.slice(index);",
	},
	// HasOwnRepository follows a .git link, as os.Stat does; a link to nothing is no repository.
	{
		name: "a .git link to nothing taken for a repository",
		file: "enumerate.ts",
		from: "return statExists(join(directory, '.git'));",
		to:   "return lstat(join(directory, '.git')).exists;",
	},
	// A .prettierignore that is a link to nothing is refused, as os.Lstat finds it.
	{
		name: "a .prettierignore link to nothing let through",
		file: "enumerate.ts",
		from: "if(lstat(leftover).exists) {",
		to:   "if(statExists(leftover)) {",
	},
	// cohere 3c3113268: the refusal of a .prettierignore names the settings files by their Cohere.jsonc names.
	{
		name: "the refusal names the project's settings CohereSettings.json",
		file: "enumerate.ts",
		from: "and the ignorePatterns of Cohere.jsonc say what the walk skips",
		to:   "and the ignorePatterns of CohereSettings.json say what the walk skips",
	},
	{
		name: "the refusal names the Nexus tier NexusCohereSettings.json",
		file: "enumerate.ts",
		from: "const nexusTierFileName = 'NexusCohere.jsonc';",
		to:   "const nexusTierFileName = 'NexusCohereSettings.json';",
	},
	// cohere 37c35a174: the repository's index is among the ignore files, present or not.
	{
		name: "the index left out of the ignore files",
		file: "enumerate.ts",
		from: "if(index !== '') {",
		to:   "if(index !== '' && false) {",
	},
	// cohere bcd625bce: a walk below its repository's root reads the repository's ignore files, and lists
	// every `.gitignore` from the root up to the repository's.
	{
		name: "the walk's repository is its root",
		file: "enumerate.ts",
		from: "const repository = found === '' ? root : found;",
		to:   "const repository = found === '' ? root : root;",
	},
	{
		name: "only the root's .gitignore listed",
		file: "enumerate.ts",
		from: "if(directory === clean(repository) || dir(directory) === directory) {",
		to:   "if(directory === clean(root) || dir(directory) === directory) {",
	},
	// cohere 76c33e857: a vendor directory beside a go.mod or a go.work file is never entered.
	{
		name: "a vendor directory beside a Go module entered",
		file: "enumerate.ts",
		from: "if(base(path) === GoVendoredLayer && holdsGoModule(dir(path))) {",
		to:   "if(base(path) === GoVendoredLayer && holdsGoModule(dir(path)) && false) {",
	},
	{
		name: "a go.work not taken for a Go module",
		file: "enumerate.ts",
		from: "const goModuleNames = ['go.mod', 'go.work'];",
		to:   "const goModuleNames = ['go.mod'];",
	},
	{
		name: "a directory named go.mod taken for a Go module",
		file: "enumerate.ts",
		from: "if(statFindsNonDirectory(join(directory, name))) {",
		to:   "if(statExists(join(directory, name))) {",
	},
}

// portDirectory copies the port into a directory of its own, with a mutant applied when there is one,
// and the gitignore slice it imports beside it, as it sits in the repository.
func portDirectory(test *testing.T, applied *mutant) string {
	test.Helper()
	directory := test.TempDir()
	port := filepath.Join(directory, "format_files")
	gitignore := filepath.Join(directory, "gitignore")
	for _, made := range []string{port, gitignore} {
		if createDirectoryError := os.Mkdir(made, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
	}
	for _, name := range gitignoreFiles {
		contents, readError := os.ReadFile(filepath.Join("..", "gitignore", name))
		if readError != nil {
			test.Fatal(readError)
		}
		if writeError := os.WriteFile(filepath.Join(gitignore, name), contents, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for _, name := range portFiles {
		contents, readError := os.ReadFile(name)
		if readError != nil {
			test.Fatal(readError)
		}
		source := string(contents)
		if applied != nil && applied.file == name {
			if strings.Count(source, applied.from) != 1 {
				test.Fatalf("the mutant %q must change exactly one place in %s", applied.name, name)
			}
			source = strings.Replace(source, applied.from, applied.to, 1)
		}
		if writeError := os.WriteFile(filepath.Join(port, name), []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return port
}

// firstDifference says where two outputs first differ, line by line, or "" when they don't.
func firstDifference(got string, want string) string {
	if got == want {
		return ""
	}
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
	for index := 0; index < len(gotLines) || index < len(wantLines); index++ {
		var gotLine string
		var wantLine string
		if index < len(gotLines) {
			gotLine = gotLines[index]
		}
		if index < len(wantLines) {
			wantLine = wantLines[index]
		}
		if gotLine != wantLine {
			return fmt.Sprintf("line %d: %q, Go cohere %q", index+1, gotLine, wantLine)
		}
	}
	return "the same lines, not the same bytes"
}

// lowered checks and lowers a program, failing the test with stage 0's refusal if it can't.
func lowered(test *testing.T, path string) *ir.Program {
	test.Helper()
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	result, lowerError := lower.Lower(context.Background(), program)
	if lowerError != nil {
		test.Fatalf("Lower: %v", lowerError)
	}
	return result
}
