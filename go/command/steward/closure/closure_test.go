package closure

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The commits the fixture tree pins, shaped as the real tree's are: the root pins cohere, and cohere pins its
// TypeScript port.
const (
	cohereCommit     = "d03b73eea80eb23c7c83bda1378bf1cf1260fffd"
	typeScriptCommit = "4c947079567871c49398ee901979f411e59f1ab6"
	blobObject       = "0123456789abcdef0123456789abcdef01234567"
)

// winioSumLine is the go.sum line the fixture's typescript port holds for go-winio, as the real tree's does.
const winioSumLine = "github.com/Microsoft/go-winio v0.6.4 h1:kJF2pamtYCWXf0xAT8sAkwKC0pMl2HYBrRPHAqyUc+g=\n" +
	"github.com/Microsoft/go-winio v0.6.4/go.mod h1:1xl5JXG4ze/m74GH6Dc4Mwxfc3VL5siRVQjIAlHH07U=\n"

// fixtureLockfile is a version 2 lockfile resolving zod, as adamic/language/typescript's does.
const fixtureLockfile = `{
  "name": "typescript",
  "lockfileVersion": 2,
  "packages": {
    "": {"name": "typescript", "version": "6.0.3"},
    "node_modules/zod": {
      "version": "4.3.6",
      "resolved": "https://registry.npmjs.org/zod/-/zod-4.3.6.tgz",
      "integrity": "sha512-zod"
    },
    "node_modules/@scope/inner/node_modules/left-pad": {
      "version": "1.0.0",
      "resolved": "https://registry.npmjs.org/left-pad/-/left-pad-1.0.0.tgz",
      "integrity": "sha512-left-pad"
    }
  },
  "dependencies": {}
}
`

// fixtureCorpusFile declares its pins as the real file does, beside a decoy no parser reads as a declaration.
const fixtureCorpusFile = `package corpus_files

// const DecoyCommit = "ffffffffffffffffffffffffffffffffffffffff"
const CohereCommit = "d03b73eea80eb23c7c83bda1378bf1cf1260fffd"
const TypeScriptCommit = "050880ce59e30b356b686bd3144efe24f875ebc8"
const TypeScriptGoCommit = "4c947079567871c49398ee901979f411e59f1ab6"

func helper() {
	const InnerCommit = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	_ = InnerCommit
}
`

// fakeRunner answers each command the listing runs from a table keyed by `<directory relative to root>: <name>
// <arguments>`, and refuses any command the table doesn't hold, so a test names every command it expects.
type fakeRunner struct {
	root    string
	answers map[string]string
}

func (fake *fakeRunner) run(directory string, name string, arguments ...string) ([]byte, error) {
	relative, relativeError := filepath.Rel(fake.root, directory)
	if relativeError != nil {
		return nil, relativeError
	}
	key := filepath.ToSlash(relative) + ": " + name + " " + strings.Join(arguments, " ")
	answer, held := fake.answers[key]
	if !held {
		return nil, fmt.Errorf("the fake runner holds no answer for %q", key)
	}
	return []byte(answer), nil
}

// writeFile writes contents at path under root, its directories made first.
func writeFile(test *testing.T, root string, path string, contents string) {
	test.Helper()
	file := filepath.Join(root, filepath.FromSlash(path))
	if makeError := os.MkdirAll(filepath.Dir(file), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(file, []byte(contents), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// indexLines is `git ls-files -s -z` output for entries, each `<mode> <path>`, a gitlink's object its commit.
func indexLines(entries ...string) string {
	var output strings.Builder
	for _, entry := range entries {
		mode, path, _ := strings.Cut(entry, " ")
		object := blobObject
		if mode == gitlinkMode {
			object, path, _ = strings.Cut(path, " ")
		}
		fmt.Fprintf(&output, "%s %s 0\t%s\x00", mode, object, path)
	}
	return output.String()
}

// fixtureTree writes a tree shaped as zero's is at its root, and the runner that answers for it.
func fixtureTree(test *testing.T) (string, *fakeRunner) {
	test.Helper()
	root, resolveError := filepath.EvalSymlinks(test.TempDir())
	if resolveError != nil {
		test.Fatal(resolveError)
	}
	writeFile(test, root, ".gitmodules", "[submodule \"cohere\"]\n")
	writeFile(test, root, "cohere/.git", "gitdir: elsewhere\n")
	writeFile(test, root, "cohere/.gitmodules", "[submodule \"TypeScript\"]\n")
	writeFile(test, root, "cohere/libraries/typescript_go/.git", "gitdir: elsewhere\n")
	writeFile(test, root, "cohere/libraries/typescript_go/tsc/go.sum", winioSumLine)
	writeFile(test, root, "go.work", "go 1.27\n")
	writeFile(test, root, "go.work.sum", "golang.org/x/tools v0.53.0 h1:tools=\n")
	writeFile(test, root, "adamic/language/typescript/package.json", "{}\n")
	writeFile(test, root, "adamic/language/typescript/package-lock.json", fixtureLockfile)
	writeFile(test, root, "stage1/json/testdata/audit/package-lock.json", "[1,2]\n")
	writeFile(test, root, "tools/node_modules/thing/package.json", "{}\n")
	writeFile(test, root, "tools/node_modules/thing/package-lock.json", "{}\n")
	writeFile(test, root, corpusPinsFile, fixtureCorpusFile)

	modules := []map[string]any{
		{"Path": "github.com/system-inc/adamic", "Main": true, "Dir": root, "GoVersion": "1.27"},
		{"Path": "github.com/microsoft/TypeScript/tsc", "Main": true,
			"Dir": filepath.Join(root, "cohere", "libraries", "typescript_go", "tsc")},
		{"Path": "github.com/Microsoft/go-winio", "Version": "v0.6.4", "Indirect": true,
			"Dir":      "/var/cache/box/go/pkg/mod/github.com/!microsoft/go-winio@v0.6.4",
			"Sum":      "h1:kJF2pamtYCWXf0xAT8sAkwKC0pMl2HYBrRPHAqyUc+g=",
			"GoModSum": "h1:1xl5JXG4ze/m74GH6Dc4Mwxfc3VL5siRVQjIAlHH07U="},
		{"Path": "github.com/system-inc/cohere", "Version": "v0.0.0",
			"Replace": map[string]any{"Path": "./cohere", "Dir": filepath.Join(root, "cohere")}},
		{"Path": "golang.org/x/tools", "Version": "v0.53.0", "Sum": "h1:tools="},
	}
	var listed strings.Builder
	for _, module := range modules {
		encoded, encodeError := json.MarshalIndent(module, "", "\t")
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		listed.Write(encoded)
		listed.WriteString("\n")
	}

	configured := "git config --file .gitmodules -z --get-regexp ^submodule\\..*\\.(path|url)$"
	fake := &fakeRunner{root: root, answers: map[string]string{}}
	fake.answers[".: go mod edit -json go.mod"] = `{"Module": {"Path": "github.com/system-inc/adamic"}, ` +
		`"Go": "1.27", "Toolchain": "go1.27.1"}`
	fake.answers[".: go env GOWORK"] = filepath.Join(root, "go.work") + "\n"
	fake.answers[".: go work edit -json go.work"] = `{"Go": "1.27", "Toolchain": "go1.27.1", ` +
		`"Use": [{"DiskPath": "."}]}`
	fake.answers[".: go list -m -json all"] = listed.String()
	fake.answers[".: git ls-files -s -z"] = indexLines("100644 .gitmodules", "160000 "+cohereCommit+" cohere",
		"100644 go.mod", "100644 stage1/json/testdata/audit/package-lock.json",
		"100644 adamic/language/typescript/package-lock.json", "100644 adamic/language/typescript/package.json",
		"100644 tools/node_modules/thing/package-lock.json", "100644 tools/node_modules/thing/package.json")
	fake.answers[".: "+configured] = "submodule.cohere.path\ncohere\x00" +
		"submodule.cohere.url\nhttps://github.com/system-inc/cohere.git\x00"
	fake.answers["cohere: git rev-parse --verify HEAD^{commit}"] = cohereCommit + "\n"
	fake.answers["cohere: git ls-files -s -z"] = indexLines("100644 .gitmodules",
		"160000 "+typeScriptCommit+" libraries/typescript_go", "100644 go.mod")
	fake.answers["cohere: "+configured] = "submodule.TypeScript.path\nlibraries/typescript_go\x00" +
		"submodule.TypeScript.url\nhttps://github.com/system-inc/TypeScript.git\x00"
	fake.answers["cohere/libraries/typescript_go: git rev-parse --verify HEAD^{commit}"] = typeScriptCommit + "\n"
	fake.answers["cohere/libraries/typescript_go: git ls-files -s -z"] = indexLines("100644 go.work",
		"100644 tsc/go.sum")
	return root, fake
}

// sha256Of is the hex sha256 of contents.
func sha256Of(contents string) string {
	sum := sha256.Sum256([]byte(contents))
	return hex.EncodeToString(sum[:])
}

func TestReadListsTheToolchainModulesAndTheGoSumThatHoldsEach(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	listing, readError := Read(root, fake.run)
	if readError != nil {
		test.Fatal(readError)
	}
	if listing.Go.Version != "1.27" || listing.Go.Toolchain != "go1.27.1" {
		test.Errorf("go %q toolchain %q, want 1.27 and go1.27.1", listing.Go.Version, listing.Go.Toolchain)
	}
	if listing.Go.Workspace == nil || listing.Go.Workspace.Path != "go.work" ||
		listing.Go.Workspace.Toolchain != "go1.27.1" {
		test.Errorf("workspace %+v, want go.work at go1.27.1", listing.Go.Workspace)
	}
	wantSumFiles := []HashedFile{
		{Path: "cohere/libraries/typescript_go/tsc/go.sum", Sha256: sha256Of(winioSumLine)},
		{Path: "go.work.sum", Sha256: sha256Of("golang.org/x/tools v0.53.0 h1:tools=\n")},
	}
	if fmt.Sprint(listing.Go.SumFiles) != fmt.Sprint(wantSumFiles) {
		test.Errorf("sum files %+v, want %+v (the root's go.sum is absent, as zero's is)", listing.Go.SumFiles,
			wantSumFiles)
	}
	byPath := map[string]GoModule{}
	for _, module := range listing.Go.Modules {
		byPath[module.Path] = module
	}
	winio := byPath["github.com/Microsoft/go-winio"]
	if winio.Version != "v0.6.4" || winio.Sum != "h1:kJF2pamtYCWXf0xAT8sAkwKC0pMl2HYBrRPHAqyUc+g=" ||
		fmt.Sprint(winio.SumFiles) != "[cohere/libraries/typescript_go/tsc/go.sum]" {
		test.Errorf("go-winio %+v, want v0.6.4 with its hash, from the typescript port's go.sum", winio)
	}
	if main := byPath["github.com/microsoft/TypeScript/tsc"]; !main.Main ||
		main.Directory != "cohere/libraries/typescript_go/tsc" {
		test.Errorf("the tsc main module %+v, want its directory in the tree", main)
	}
	if replaced := byPath["github.com/system-inc/cohere"]; replaced.Replace == nil ||
		replaced.Replace.Directory != "cohere" {
		test.Errorf("cohere's module %+v, want replaced by the directory cohere", replaced)
	}
	if tools := byPath["golang.org/x/tools"]; fmt.Sprint(tools.SumFiles) != "[go.work.sum]" {
		test.Errorf("x/tools sum files %v, want go.work.sum", tools.SumFiles)
	}
	encoded, encodeError := json.Marshal(listing)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if strings.Contains(string(encoded), "/var/cache/box/go/pkg/mod") {
		test.Errorf("the listing names the module cache, one machine's path: %s", encoded)
	}
}

// One line of a go.sum moved moves the listing: the file's hash, so a box that laid the old one is seen to differ.
func TestReadMovesWhenAGoSumLineMoves(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	before, beforeError := Read(root, fake.run)
	if beforeError != nil {
		test.Fatal(beforeError)
	}
	writeFile(test, root, "cohere/libraries/typescript_go/tsc/go.sum",
		strings.Replace(winioSumLine, "h1:kJF2", "h1:XXXX", 1))
	after, afterError := Read(root, fake.run)
	if afterError != nil {
		test.Fatal(afterError)
	}
	if before.Go.SumFiles[0].Sha256 == after.Go.SumFiles[0].Sha256 {
		test.Errorf("the typescript port's go.sum hashes to %s before and after its line moved",
			after.Go.SumFiles[0].Sha256)
	}
}

func TestReadListsNestedGitlinks(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	listing, readError := Read(root, fake.run)
	if readError != nil {
		test.Fatal(readError)
	}
	want := []Gitlink{
		{Path: "cohere", Commit: cohereCommit, Url: "https://github.com/system-inc/cohere.git"},
		{Path: "cohere/libraries/typescript_go", Commit: typeScriptCommit,
			Url: "https://github.com/system-inc/TypeScript.git"},
	}
	if fmt.Sprint(listing.Gitlinks) != fmt.Sprint(want) {
		test.Errorf("gitlinks %+v, want %+v", listing.Gitlinks, want)
	}
}

func TestReadRefusesASubmoduleLaidAtAnotherCommit(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	fake.answers["cohere/libraries/typescript_go: git rev-parse --verify HEAD^{commit}"] = blobObject + "\n"
	_, readError := Read(root, fake.run)
	if readError == nil || !strings.Contains(readError.Error(), "laid at "+blobObject+", and the tree pins "+
		typeScriptCommit) {
		test.Errorf("error %v, want the submodule refused for its commit", readError)
	}
}

// A submodule laid by archive, with no repository, holds its gitlinks nowhere the listing can read: refused, never
// listed as pinning none.
func TestReadRefusesASubmoduleLaidWithoutItsRepository(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	if removeError := os.Remove(filepath.Join(root, "cohere", ".git")); removeError != nil {
		test.Fatal(removeError)
	}
	_, readError := Read(root, fake.run)
	if readError == nil || !strings.Contains(readError.Error(), "the submodule cohere isn't laid as a repository") {
		test.Errorf("error %v, want cohere refused as laid without its repository", readError)
	}
}

func TestReadListsLockfilesBesideAPackageJsonAlone(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	listing, readError := Read(root, fake.run)
	if readError != nil {
		test.Fatal(readError)
	}
	if len(listing.Lockfiles) != 1 {
		test.Fatalf(
			"lockfiles %+v, want adamic/language/typescript's alone: the audit fixture has no package.json, and "+
				"node_modules is an install's",
			listing.Lockfiles,
		)
	}
	lockfile := listing.Lockfiles[0]
	if lockfile.Path != "adamic/language/typescript/package-lock.json" ||
		lockfile.Sha256 != sha256Of(fixtureLockfile) ||
		lockfile.LockfileVersion != 2 {
		test.Errorf("lockfile %s %s version %d, want adamic/language/typescript's with its sha256", lockfile.Path,
			lockfile.Sha256, lockfile.LockfileVersion)
	}
	want := []LockedPackage{
		{Path: "node_modules/@scope/inner/node_modules/left-pad", Name: "left-pad", Version: "1.0.0",
			Resolved: "https://registry.npmjs.org/left-pad/-/left-pad-1.0.0.tgz", Integrity: "sha512-left-pad"},
		{Path: "node_modules/zod", Name: "zod", Version: "4.3.6",
			Resolved: "https://registry.npmjs.org/zod/-/zod-4.3.6.tgz", Integrity: "sha512-zod"},
	}
	if fmt.Sprint(lockfile.Packages) != fmt.Sprint(want) {
		test.Errorf("packages %+v, want %+v", lockfile.Packages, want)
	}
}

func TestReadListsCorpusPinsByGoParser(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	listing, readError := Read(root, fake.run)
	if readError != nil {
		test.Fatal(readError)
	}
	want := []CorpusPin{
		{Name: "CohereCommit", Commit: cohereCommit},
		{Name: "TypeScriptCommit", Commit: "050880ce59e30b356b686bd3144efe24f875ebc8"},
		{Name: "TypeScriptGoCommit", Commit: typeScriptCommit},
	}
	if fmt.Sprint(listing.CorpusPins) != fmt.Sprint(want) {
		test.Errorf("corpus pins %+v, want %+v, the commented decoy and the function's constant left out",
			listing.CorpusPins, want)
	}
}

func TestReadRefusesACorpusPinThatNamesNoCommit(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	writeFile(test, root, corpusPinsFile, "package corpus_files\n\nconst CohereCommit = \"main\"\n")
	_, readError := Read(root, fake.run)
	if readError == nil || !strings.Contains(readError.Error(), `CohereCommit is "main", no full commit`) {
		test.Errorf("error %v, want CohereCommit refused", readError)
	}
}

func TestReadRefusesAModuleGoListsWithAnError(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	fake.answers[".: go list -m -json all"] = `{"Path": "example.com/gone", "Version": "v1.0.0", ` +
		`"Error": {"Err": "not in the module cache"}}`
	_, readError := Read(root, fake.run)
	if readError == nil ||
		!strings.Contains(readError.Error(), "example.com/gone with an error: not in the module cache") {
		test.Errorf("error %v, want the module's error named", readError)
	}
}

func TestReadRefusesAMainModuleOutsideTheTree(test *testing.T) {
	test.Parallel()
	root, fake := fixtureTree(test)
	outside := test.TempDir()
	fake.answers[".: go list -m -json all"] = fmt.Sprintf(`{"Path": "example.com/outside", "Main": true, "Dir": %q}`,
		outside)
	_, readError := Read(root, fake.run)
	if readError == nil || !strings.Contains(readError.Error(), "is outside the tree") {
		test.Errorf("error %v, want the main module refused as outside the tree", readError)
	}
}
