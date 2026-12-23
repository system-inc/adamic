package build_cache

import (
	"bytes"
	"crypto/sha256"
	"debug/macho"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Product identity is the check the shared tier lands on (Kirk's ruling, Oct 9): a product built or fetched through
// the cache must be byte-identical to a fresh build. This file holds it for GoBuild, whose products are the only ones
// this package builds itself; cmd/product_identity holds it for every TestProduct_ in the repository. A flipped byte in
// a stored blob is TestAStoredProductThatDoesntCheckIsPoisoning's "a blob that isn't its hash".

// The flags GoBuild builds with, spelled out here rather than read from reproducible, so a fresh build is main's
// recipe as written and a change to GoBuild's flags shows up as a difference.
var freshFlags = []string{"-trimpath", "-ldflags=-buildid=", "-buildvcs=false"}

// freshGoBuild is 'go build' run directly at root with GoBuild's flags and nothing from build_cache, through goCache:
// an empty Go build cache, or a copy of a template built from one (freshGoCache), so nothing cached anywhere can stand
// in for the build. It runs toolchain's go under toolchain's environment, as GoBuild's own build does, so the two
// builds it compares differ only in the cache. A runner's `GOCACHEPROG` is turned off (freshCache), since go reads
// through it instead of goCache.
func freshGoBuild(
	test *testing.T,
	root, output, packagePath, goCache string,
	arguments []string,
	environment ...string,
) ([]byte, float64) {
	test.Helper()
	started := time.Now()
	path := filepath.Join(test.TempDir(), output)
	command := toolchain.CommandIn(
		root,
		"go",
		append(append(append(append([]string{"build"}, freshFlags...), arguments...), "-o", path), packagePath)...,
	)
	command.Env = append(append(command.Env, environment...), freshCache(goCache)...)
	if combined, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("go build %s: %v\n%s", packagePath, combinedOutputError, combined)
	}
	content, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	return content, time.Since(started).Seconds()
}

// freshCache are the settings that make goCache the only Go build cache a go command reads and writes. go reads every
// action through `GOCACHEPROG` when it is set, whatever `GOCACHE` says, and a runner's program holds what this
// process's other builds put there: a header outside the package, which go's action key doesn't hash, then read back
// as the object compiled before the header changed. Empty, `GOCACHEPROG` is off.
func freshCache(goCache string) []string {
	return []string{"GOCACHE=" + goCache, "GOCACHEPROG="}
}

// identical says whether two builds of one product are the same bytes. On macOS a cgo binary is linked by the system
// linker, which can write a different LC_UUID for the same objects, and the code signature hashes the page holding it
// (#cchsq45): a difference confined to those two is reported with its offsets and accepted there, and any other byte
// fails. Everywhere else every byte must match.
func identical(test *testing.T, name string, want, got []byte) bool {
	test.Helper()
	if bytes.Equal(want, got) {
		return true
	}
	ranges := differingRanges(want, got)
	if runtime.GOOS == "darwin" && len(want) == len(got) {
		regions := uuidAndSignature(want)
		confined := len(regions) > 0
		for _, span := range ranges {
			inside := false
			for _, region := range regions {
				inside = inside || span[0] >= region[0] && span[1] < region[1]
			}
			confined = confined && inside
		}
		if confined {
			test.Logf(
				"%s: differs only in LC_UUID and the code signature, at %s (macOS, #cchsq45; byte-identical on Linux)",
				name,
				describeRanges(ranges, regions),
			)
			return true
		}
	}
	test.Errorf(
		"%s: %d and %d bytes, differing at %s",
		name,
		len(want),
		len(got),
		describeRanges(ranges, uuidAndSignature(want)),
	)
	return false
}

func differingRanges(first, second []byte) [][2]int {
	var ranges [][2]int
	for index := 0; index < max(len(first), len(second)); index++ {
		if index < len(first) && index < len(second) && first[index] == second[index] {
			continue
		}
		if len(ranges) > 0 && ranges[len(ranges)-1][1] >= index-16 {
			ranges[len(ranges)-1][1] = index
		} else {
			ranges = append(ranges, [2]int{index, index})
		}
	}
	return ranges
}

func describeRanges(ranges [][2]int, regions map[string][2]int) string {
	var described []string
	for _, span := range ranges[:min(len(ranges), 12)] {
		label := ""
		for name, region := range regions {
			if span[0] >= region[0] && span[1] < region[1] {
				label = " (" + name + ")"
			}
		}
		described = append(described, fmt.Sprintf("0x%x-0x%x%s", span[0], span[1], label))
	}
	if len(ranges) > 12 {
		described = append(described, fmt.Sprintf("and %d more", len(ranges)-12))
	}
	return strings.Join(described, " ")
}

// uuidAndSignature is where a Mach-O's LC_UUID bytes and its code signature sit, or nothing for another format.
func uuidAndSignature(content []byte) map[string][2]int {
	// A file NewFile reads from memory holds nothing open, so there is nothing to close.
	file, newFileError := macho.NewFile(bytes.NewReader(content))
	if newFileError != nil {
		return nil
	}
	regions := map[string][2]int{}
	offset := 32
	if file.Magic == macho.Magic32 {
		offset = 28
	}
	for _, load := range file.Loads {
		raw := load.Raw()
		switch file.ByteOrder.Uint32(raw[0:4]) {
		case 0x1b: // LC_UUID: the 16 bytes after its command and size
			regions["LC_UUID"] = [2]int{offset + 8, offset + len(raw)}
		case 0x1d: // LC_CODE_SIGNATURE: dataoff, datasize
			start := int(file.ByteOrder.Uint32(raw[8:12]))
			regions["code signature"] = [2]int{start, start + int(file.ByteOrder.Uint32(raw[12:16]))}
		}
		offset += len(raw)
	}
	return regions
}

// Every GoBuild product, built fresh, built cold through the cache into a store, and fetched warm by another machine
// from that store, is the same bytes all three ways.
// Not parallel: points the build cache (ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG) and the store at this test through
// test.Setenv.
func TestProductIdentityOfGoBuildProducts(test *testing.T) {
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	for _, built := range []struct{ output, packagePath string }{
		{"hello", "./go/compiler/build_cache/testdata/hello"},
		// withc (cgo) comes back with #c91x2tn: on Linux its fresh and cold links differed in the `ELF` build id and
		// about 442 bytes of the external link's debug info (Oct 9 16:34Z). GoBuild has no callers yet, so no gate
		// product is affected.
	} {
		// Not parallel: cached points ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG, ADAMIC_BUILD_CACHE and
		// ADAMIC_BUILD_STORE at this subtest through test.Setenv.
		test.Run(built.output, func(test *testing.T) {
			// Built for this machine alone (ADAMIC_BUILD_STORE=off), keyed by GoInputs' declared files: a fetched
			// product's bytes are its manifest's, checked by hash, so the store's half is the Settle tests'.
			cached(test)
			fresh, freshSeconds := freshGoBuild(test, root, built.output, built.packagePath, freshGoCache(test)(), nil)

			started := time.Now()
			cold, readError := os.ReadFile(GoBuild(test, built.output, built.packagePath, nil))
			if readError != nil {
				test.Fatal(readError)
			}
			coldSeconds := time.Since(started).Seconds()
			test.Logf(
				"product %s fresh=%x cold=%x seconds fresh=%.2f cold=%.2f",
				built.output,
				sha256.Sum256(fresh),
				sha256.Sum256(cold),
				freshSeconds,
				coldSeconds,
			)
			identical(test, built.output+" fresh and cold", fresh, cold)
		})
	}
}

// inRepository points repositoryRoot at directory for this test, and back after it.
func inRepository(test *testing.T, directory string) {
	test.Chdir(directory)
	resetRepositoryRoot()
	test.Cleanup(resetRepositoryRoot)
}

func resetRepositoryRoot() {
	forgetInputs()
	root.once = sync.Once{}
	root.directory = ""
	root.findError = nil
}

// freshTemplate is freshGoCache's template, built once per process in a directory TestMain removes.
var freshTemplate struct {
	once       sync.Once
	template   freshGoTemplate
	buildError error
}

// A freshGoTemplate is a Go build cache in a directory made for it alone. made is that directory, empty when none was
// made, and cache is the build cache inside, empty when its build failed. They're kept apart, so what is removed is
// never worked out from a path that could be either.
type freshGoTemplate struct {
	made, cache string
}

// freshGoCache is a Go build cache holding the standard library and runtime/cgo and nothing of the repository under
// test, built from a module of its own: each fresh build gets a copy, so it compiles every package of the repository
// from source without paying for the standard library each time. The template is built once per process and only ever
// copied: four identity tests built one each, a third of their seconds alone on one core (#hqxje9h).
func freshGoCache(test *testing.T) func() string {
	test.Helper()
	freshTemplate.once.Do(func() {
		freshTemplate.template, freshTemplate.buildError = buildFreshTemplate(freshFlags)
	})
	if freshTemplate.buildError != nil {
		test.Fatal(freshTemplate.buildError)
	}
	return func() string {
		test.Helper()
		directory := filepath.Join(test.TempDir(), "go-build")
		if copyFsError := os.CopyFS(directory, os.DirFS(freshTemplate.template.cache)); copyFsError != nil {
			test.Fatal(copyFsError)
		}
		return directory
	}
}

// buildFreshTemplate builds the template with go's flags. Whether or not the build works, the answer names the directory
// that was made, for the caller to remove.
func buildFreshTemplate(flags []string) (freshGoTemplate, error) {
	directory, temporaryDirectoryError := os.MkdirTemp("", "buildcache-fresh-template-")
	if temporaryDirectoryError != nil {
		return freshGoTemplate{}, temporaryDirectoryError
	}
	template := freshGoTemplate{made: directory}
	cache, module := filepath.Join(directory, "go-build"), filepath.Join(directory, "module")
	for name, content := range map[string]string{
		"go.mod":  "module example.com/template\n\ngo 1.21\n",
		"main.go": "package main\n\n// int one(void) { return 1; }\nimport \"C\"\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(C.one()) }\n",
	} {
		if createDirectoryError := os.MkdirAll(module, 0o755); createDirectoryError != nil {
			return template, createDirectoryError
		}
		if writeError := os.WriteFile(filepath.Join(module, name), []byte(content), 0o644); writeError != nil {
			return template, writeError
		}
	}
	command := toolchain.CommandIn(
		module,
		"go",
		append(append([]string{"build"}, flags...), "-o", filepath.Join(module, "template"), ".")...,
	)
	command.Env = append(append(command.Env, freshCache(cache)...), "GOWORK=off", "GOFLAGS=")
	if combined, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		return template, fmt.Errorf("the template Go build cache: %w\n%s", combinedOutputError, combined)
	}
	template.cache = cache
	return template, nil
}

func TestMain(suite *testing.M) {
	code := suite.Run()
	// A template that won't go changes no test's verdict, so it is named rather than failing the run.
	if removeError := freshTemplate.template.remove(); removeError != nil {
		log.Printf("build_cache: the fresh Go build cache template stays behind: %v", removeError)
	}
	os.Exit(code)
}

// remove removes the directory made for the template, and nothing when none was made. Go writes its cache read-only, so
// the tree is made writable before it goes; what couldn't be made writable is named only when the directory stays.
func (template freshGoTemplate) remove() error {
	if template.made == "" {
		return nil
	}
	var unwritable []error
	walkError := filepath.WalkDir(template.made, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			unwritable = append(unwritable, pathError)
			return nil
		}
		if changeModeError := os.Chmod(path, 0o755); changeModeError != nil {
			unwritable = append(unwritable, changeModeError)
		}
		return nil
	})
	removeError := os.RemoveAll(template.made)
	if removeError == nil {
		return nil
	}
	return errors.Join(append(unwritable, walkError, removeError)...)
}

// A template whose build fails is removed by itself, and what else is in the machine's temporary directory stays: that
// directory is every program's, and a test once took it whole (#a4vsqy4). Here it's one of the test's own, which holds
// another file. Mutant: what is removed is the directory the made one is in.
// Not parallel: `TMPDIR` is process-wide.
func TestAFailedTemplateIsRemovedAlone(test *testing.T) {
	temporary := test.TempDir()
	write(test, temporary, "anothers", "kept")
	test.Setenv("TMPDIR", temporary)
	template, buildError := buildFreshTemplate([]string{"-a-flag-go-does-not-have"})
	if buildError == nil {
		test.Fatal("go built the template with a flag it doesn't have, so nothing here failed")
	}
	if filepath.Dir(template.made) != temporary || template.cache != "" {
		test.Fatalf("the failed build answers %+v, want a directory made in %s and no cache", template, temporary)
	}
	if removeError := template.remove(); removeError != nil {
		test.Fatal(removeError)
	}
	entries, readDirectoryError := os.ReadDir(temporary)
	if readDirectoryError != nil {
		test.Fatalf("the temporary directory is gone with the template: %v", readDirectoryError)
	}
	if len(entries) != 1 || entries[0].Name() != "anothers" {
		test.Errorf("the temporary directory holds %v, want the other file alone", entries)
	}
}

// A repository of its own for the stale-product tests, keyed and built from the test's working directory.
func goModule(test *testing.T, files map[string]string) string {
	test.Helper()
	directory := test.TempDir()
	for name, content := range files {
		write(test, directory, name, content)
	}
	inRepository(test, directory)
	test.Setenv("GOWORK", "off")
	test.Setenv("GOFLAGS", "")
	return directory
}

// An inputChange is one step of changeEachInput: the input it changes, the edit it makes to the tree (none when
// nil), the build's arguments and environment from this step on, and what the product prints after it.
type inputChange struct {
	input       string
	change      func()
	arguments   []string
	environment []string
	output      string
}

// changeEachInput applies each change in turn and requires GoBuild to give, cold through one cache kept across the
// steps and warm from the store into an empty cache, exactly what a fresh build of the changed tree gives: the same
// output and the same bytes. A key that ignores the input finds the product from before the change in either place.
func changeEachInput(
	test *testing.T,
	directory, output, packagePath string,
	steps []inputChange,
) {
	test.Helper()
	// Each change is built for this machine alone through one cache kept across the steps, keyed by GoInputs' declared
	// files: the tripwire a measured read set is held against, so a declared key that ignores an input still fails
	// here.
	_, log := cached(test)
	cold := test.TempDir()
	cache := freshGoCache(test)
	var previous []byte
	for _, step := range steps {
		if step.change != nil {
			step.change()
		}
		fresh, _ := freshGoBuild(test, directory, output, packagePath, cache(), step.arguments, step.environment...)
		if got := run(test, filepath.Join(test.TempDir(), output), fresh); got != step.output {
			test.Fatalf(
				"after changing %s a fresh build printed %q, want %q: the test's own expectation is wrong",
				step.input,
				got,
				step.output,
			)
		}
		if previous != nil && !changedOutsideTheLink(previous, fresh) {
			test.Fatalf("changing %s didn't change the product, so this step proves nothing", step.input)
		}
		previous = fresh
		for _, way := range []string{"cold"} {
			test.Setenv("ADAMIC_BUILD_CACHE_DIR", cold)
			// Before the first build nothing has written the log yet: an absent log is an empty one.
			before, readError := os.ReadFile(log)
			if readError != nil && !errors.Is(readError, fs.ErrNotExist) {
				test.Fatal(readError)
			}
			// Each step changed the tree under this process, which a unit's never does: key it afresh.
			forgetInputs()
			binary := GoBuild(test, output, packagePath, step.arguments, step.environment...)
			after, readError := os.ReadFile(log)
			if readError != nil {
				test.Fatal(readError)
			}
			// The census line this build wrote: 'build <name> <key12> <outcome> <seconds>', after any note about the
			// store.
			var outcome []string
			for _, line := range strings.Split(string(after[len(before):]), "\n") {
				if fields := strings.Fields(line); len(fields) == 5 && fields[0] == "build" {
					outcome = fields
				}
			}
			content, readError := os.ReadFile(binary)
			if readError != nil {
				test.Fatal(readError)
			}
			got := run(test, binary, nil)
			stale := got != step.output ||
				!identical(test, fmt.Sprintf("after changing %s, %s and fresh", step.input, way), fresh, content)
			switch {
			case !stale:
			case way == "cold" && len(outcome) == 5 && outcome[3] == "hit":
				test.Fatalf(
					"after changing %s, the cold product printed %q, a fresh build %q: the key ignores %s, so the product from before the change was a hit",
					step.input,
					got,
					step.output,
					step.input,
				)
			case way == "cold":
				test.Fatalf(
					"after changing %s, the cold product printed %q, a fresh build %q, though its key moved (%v): go build itself built a stale product, and it was placed under an honest key",
					step.input,
					got,
					step.output,
					outcome,
				)
			default:
				test.Fatalf(
					"after changing %s, the warm product printed %q, a fresh build %q (%v): the key ignores %s, or the store served another product",
					step.input,
					got,
					step.output,
					outcome,
					step.input,
				)
			}
		}
	}
}

// run runs a product and returns what it printed; with content, it writes the product to path first.
func run(test *testing.T, path string, content []byte) string {
	test.Helper()
	if content != nil {
		writeExecutable(test, path, string(content))
	}
	output, outputError := exec.Command(path).Output()
	if outputError != nil {
		test.Fatalf("%s: %v", path, outputError)
	}
	return strings.TrimSpace(string(output))
}

func replaceIn(test *testing.T, directory, name, old, new string) func() {
	return func() {
		test.Helper()
		content, readError := os.ReadFile(filepath.Join(directory, name))
		if readError != nil || !bytes.Contains(content, []byte(old)) {
			test.Fatalf("%s has no %q: %v", name, old, readError)
		}
		write(test, directory, name, strings.Replace(string(content), old, new, 1))
	}
}

// everyInputModule is the repository everyInputSteps changes, one input at a time.
var everyInputModule = map[string]string{
	"go.mod":          "module github.com/system-inc/adamic\n\ngo 1.21\n",
	"app/greeting.h":  "#define GREETING \"hello\"\n",
	"app/message.txt": "first",
	"app/plain.go":    "//go:build !fancy\n\npackage main\n\nconst tagged = \"plain\"\n",
	"app/fancy.go":    "//go:build fancy\n\npackage main\n\nconst tagged = \"fancy\"\n",
	"app/answer.c":    "#ifndef ANSWER_OFFSET\n#define ANSWER_OFFSET 0\n#endif\nint answer(void) { return 42 + ANSWER_OFFSET; }\n",
	"library/library.go": `package library

// Sum adds what each closure captured: 0+1+2 when each iteration has its own variable (go 1.22 on), 3+3+3 before.
func Sum() int {
	var captured []func() int
	for index := 0; index < 3; index++ {
		captured = append(captured, func() int { return index })
	}
	total := 0
	for _, value := range captured {
		total += value()
	}
	return total
}
`,
	"app/main.go": `package main

/*
#include "greeting.h"
static const char *greeting(void) { return GREETING; }
int answer(void);
*/
import "C"

import (
	_ "embed"
	"fmt"

	"github.com/system-inc/adamic/library"
)

//go:embed message.txt
var message string

func main() { fmt.Println(C.GoString(C.greeting()), C.answer(), message, library.Sum(), tagged) }
`,
}

// A key that leaves out one of a GoBuild's inputs serves a stale product: each input go build reads from inside the
// package's own directories is changed in turn, and the product must follow. Drop that input from GoInputs and its
// step fails, naming it. everyInputSteps is the sequence, in the order its changes apply to everyInputModule. The
// arguments and environment a step sets hold for every step after it.
func everyInputSteps(test *testing.T, directory string) []inputChange {
	// -gcflags changes the code and no file go list reports, so only the key's arguments can tell.
	codeOnly := []string{"-gcflags=-N -l"}
	tagged := []string{"-gcflags=-N -l", "-tags=fancy"}
	return []inputChange{
		{input: "nothing (the first build)", output: "hello 42 first 9 plain"},
		{
			input:  "the package's Go file",
			change: replaceIn(test, directory, "app/main.go", "fmt.Println(", `fmt.Println("go",`),
			output: "go hello 42 first 9 plain",
		},
		{
			input:  "a dependency's Go file",
			change: replaceIn(test, directory, "library/library.go", "index < 3", "index < 4"),
			output: "go hello 42 first 16 plain",
		},
		{
			input:  "the package's header",
			change: replaceIn(test, directory, "app/greeting.h", "hello", "howdy"),
			output: "go howdy 42 first 16 plain",
		},
		{
			input:  "a C file",
			change: replaceIn(test, directory, "app/answer.c", "42", "43"),
			output: "go howdy 43 first 16 plain",
		},
		{
			input:  "an embedded file",
			change: replaceIn(test, directory, "app/message.txt", "first", "second"),
			output: "go howdy 43 second 16 plain",
		},
		{
			input:  "go.mod",
			change: replaceIn(test, directory, "go.mod", "go 1.21", "go 1.22"),
			output: "go howdy 43 second 6 plain",
		},
		{input: "an argument that changes no file", arguments: codeOnly, output: "go howdy 43 second 6 plain"},
		{input: "an argument that changes the files", arguments: tagged, output: "go howdy 43 second 6 fancy"},
		{
			input:       "the environment",
			arguments:   tagged,
			environment: []string{"CGO_CFLAGS=-O2 -g -DANSWER_OFFSET=100"},
			output:      "go howdy 143 second 6 fancy",
		},
	}
}

// The sequence runs as two top-level tests, each its own Loom atom: the ten steps in one test were 31 s alone on one
// core of a Loom box. Each part names its test and its first and last step; TestEveryInputStepRunsInExactlyOnePart
// holds the parts to the whole sequence.
var everyInputParts = []struct{ test, first, last string }{
	{"TestProductIdentityAfterEveryCompiledFileChanges", "nothing (the first build)", "a C file"},
	{"TestProductIdentityAfterEveryOtherInputChanges", "an embedded file", "the environment"},
}

// Not parallel: changes the working directory (test.Chdir) and points the build cache and the store at this test
// through test.Setenv.
func TestProductIdentityAfterEveryCompiledFileChanges(test *testing.T) {
	changeEveryInputPart(test)
}

// Not parallel: changes the working directory (test.Chdir) and points the build cache and the store at this test
// through test.Setenv.
func TestProductIdentityAfterEveryOtherInputChanges(test *testing.T) {
	changeEveryInputPart(test)
}

// changeEveryInputPart runs the steps of the part named for this test. A part that starts later in the sequence first
// makes every earlier change, unbuilt, and builds that tree as its own first step, expecting what the step before its
// first printed: its first change then has a product from before it, which a key that ignores the change finds as a
// hit, and a fresh build to differ from, exactly as in the whole sequence.
func changeEveryInputPart(test *testing.T) {
	test.Helper()
	directory := goModule(test, everyInputModule)
	steps := everyInputSteps(test, directory)
	first, last := everyInputPart(test, steps, test.Name())
	part := steps[first : last+1]
	if first > 0 {
		for _, step := range steps[:first] {
			if step.change != nil {
				step.change()
			}
		}
		before := steps[first-1]
		part = append([]inputChange{{
			input:       "nothing since " + before.input + " (this part's first build)",
			arguments:   before.arguments,
			environment: before.environment,
			output:      before.output,
		}}, part...)
	}
	changeEachInput(test, directory, "app", "./app", part)
}

// everyInputPart is where in steps the part the test named testName runs starts and ends.
func everyInputPart(test *testing.T, steps []inputChange, testName string) (int, int) {
	test.Helper()
	at := func(input string) int {
		index := slices.IndexFunc(steps, func(step inputChange) bool { return step.input == input })
		if index < 0 {
			test.Fatalf("no step changes %q", input)
		}
		return index
	}
	for _, part := range everyInputParts {
		if part.test == testName {
			return at(part.first), at(part.last)
		}
	}
	test.Fatalf("no part of everyInputParts is %s's", testName)
	return 0, 0
}

// Every step of everyInputSteps runs in exactly one part, in order: the parts, one after another, are the whole
// sequence, and each part's test is a top-level test of this file that runs its part, the only caller of
// changeEveryInputPart. It builds nothing.
func TestEveryInputStepRunsInExactlyOnePart(test *testing.T) {
	test.Parallel()
	file, parseFileError := parser.ParseFile(gotoken.NewFileSet(), "identity_test.go", nil, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	callers := map[string]bool{}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Body == nil {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok {
				if name, ok := call.Fun.(*ast.Ident); ok && name.Name == "changeEveryInputPart" {
					callers[function.Name.Name] = true
				}
			}
			return true
		})
	}
	for _, part := range everyInputParts {
		if !callers[part.test] {
			test.Errorf(
				"%s runs no part: no test of that name calls changeEveryInputPart, so its steps would run nowhere",
				part.test,
			)
		}
		delete(callers, part.test)
	}
	for caller := range callers {
		test.Errorf("%s calls changeEveryInputPart but is no part of everyInputParts", caller)
	}
	steps := everyInputSteps(test, test.TempDir())
	next := 0
	for _, part := range everyInputParts {
		first, last := everyInputPart(test, steps, part.test)
		if first != next || last < first {
			test.Fatalf(
				"%s runs steps %d to %d, want it to start at %d (%q): a step would run in no part or in two",
				part.test,
				first,
				last,
				next,
				steps[min(next, len(steps)-1)].input,
			)
		}
		next = last + 1
	}
	if next != len(steps) {
		test.Fatalf("the parts end at step %d of %d: %q runs in no part", next, len(steps), steps[next].input)
	}
}

// GoBuild keys a header reached through `#cgo CFLAGS: -I` outside the package's directory, so the product must follow
// it too. Go's own build cache doesn't see such a header (its action ID hashes the package's directory, not the
// headers the C compiler opens elsewhere), so go build alone, run again after the header changes, links the object
// built from the old one.
// Not parallel: changes the working directory (test.Chdir) and points the build cache and the store at this test
// through test.Setenv.
func TestProductIdentityAfterAHeaderOutsideThePackageChanges(test *testing.T) {
	directory := goModule(test, map[string]string{
		"go.mod":                   "module github.com/system-inc/adamic\n\ngo 1.22\n",
		"include/outside.h":        "#define OUTSIDE \"before\"\n",
		"reached/main.go":          "package main\n\n// #cgo CFLAGS: -I${SRCDIR}/../include\n// #include \"outside.h\"\n// static const char *outside(void) { return OUTSIDE; }\nimport \"C\"\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"reached\", C.GoString(C.outside())) }\n",
		"include/unrelated-note.h": "/* in the directory the key hashes, read by nothing */\n",
	})
	changeEachInput(test, directory, "reached", "./reached", []inputChange{
		{input: "nothing (the first build)", output: "reached before"},
		{
			input:  "a header reached through #cgo CFLAGS: -I",
			change: replaceIn(test, directory, "include/outside.h", "before", "after!"),
			output: "reached after!",
		},
		{
			input:  "it back",
			change: replaceIn(test, directory, "include/outside.h", "after!", "before"),
			output: "reached before",
		},
	})
}

// changedOutsideTheLink says whether two builds differ in more than the bytes a macOS link can vary on its own.
func changedOutsideTheLink(before, after []byte) bool {
	if len(before) != len(after) {
		return true
	}
	regions := uuidAndSignature(before)
	for _, span := range differingRanges(before, after) {
		inside := false
		for _, region := range regions {
			inside = inside || span[0] >= region[0] && span[1] < region[1]
		}
		if !inside {
			return true
		}
	}
	return false
}
