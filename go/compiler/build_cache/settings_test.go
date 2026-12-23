package build_cache

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// plainKey and plainNameKey are the keys of plainInputs as they were made before any setting was held: the sha256 of
// its fields alone.
const (
	plainKey     = "4d0c404c241a2cdbb18afafed0288bc4194a5e43362fb9d196bc65ff9fbfb46a"
	plainNameKey = "c5394543456e33518d58f5f66d248a54744e7100b30af75f610828b2c62b88cb"
)

var plainInputs = Inputs{Name: "plain", Flags: []string{"-O2"}, Toolchain: []string{"clang 20"}}

// bothKeys are a product's key and its name key, as this process's environment has them.
func bothKeys(test *testing.T, inputs Inputs) [2]string {
	test.Helper()
	key, keyError := Key(test.TempDir(), inputs)
	if keyError != nil {
		test.Fatal(keyError)
	}
	return [2]string{key, NameKey(test.TempDir(), inputs)}
}

// withNoSetting unsets every keyed setting for test, and puts back what it had.
func withNoSetting(test *testing.T) {
	test.Helper()
	for _, name := range keyedSettings {
		test.Setenv(name, "")
		if unsetError := os.Unsetenv(name); unsetError != nil {
			test.Fatal(unsetError)
		}
	}
}

// Each setting that changes what a build makes moves both keys of a product whose recipe never names it, set to
// another value and set to nothing alike, and with none set the keys are the ones they were before any was held, byte
// for byte, so no product is built again. Mutants: each setting left out of keyedSettings, one at a time; a set and
// empty one taken for unset; the settings left out of the key; the settings left out of the name key, which a traced
// product is found by.
//
// Not parallel: test.Setenv changes the whole process's environment.
func TestASettingThatChangesABuildMovesBothItsKeys(test *testing.T) {
	withNoSetting(test)
	unset := bothKeys(test, plainInputs)
	if want := [2]string{plainKey, plainNameKey}; unset != want {
		test.Fatalf("with no setting the keys are %q, want them as they were, %q", unset, want)
	}
	for _, name := range []string{
		"ADAMIC_PROGRAM_REGION",
		"ADAMIC_OWNERSHIP_QUERY",
		"ADAMIC_NATIVE_SPLIT",
		"ADAMIC_APPLE_BINDINGS",
	} {
		seen := [][2]string{unset}
		values := []string{"", "1", "0"}
		if name == appleBindings {
			// Its value is a folder the keys read.
			values = []string{"", test.TempDir(), test.TempDir()}
		}
		for _, value := range values {
			test.Setenv(name, value)
			keys := bothKeys(test, plainInputs)
			for _, earlier := range seen {
				if keys[0] == earlier[0] || keys[1] == earlier[1] {
					test.Errorf("%s set to %q gives the keys %q, and another value %q, want both apart", name, value,
						keys, earlier)
				}
			}
			seen = append(seen, keys)
		}
		if unsetError := os.Unsetenv(name); unsetError != nil {
			test.Fatal(unsetError)
		}
	}
}

// A setting a product says can't reach it moves neither of its keys, whatever it's set to, so a run that sets it finds
// the product a run without it built, and every other setting moves both as it does any product's. The pointer a local
// product is found by keeps what it says. A product of another name that says the same, as one whose inputs begin as an
// archive's does, holds the setting, and is refused when it's asked for. Mutants: what a product says unread; one said
// setting taken for all of them; the pointer leaving it out; any product's word taken; any product's word asked for.
//
// Not parallel: test.Setenv changes the whole process's environment.
func TestASettingAProductSaysCantReachItMovesNoKey(test *testing.T) {
	withNoSetting(test)
	inherited := plainInputs
	inherited.Unreached = map[string]string{"ADAMIC_NATIVE_SPLIT": "an archive said it"}
	said := plainInputs
	said.Name = archiveName
	want := bothKeys(test, said)
	said.Unreached = map[string]string{"ADAMIC_NATIVE_SPLIT": "splits a program's own units, and this holds none"}
	encoded, encodeError := json.Marshal(said)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	var pointed Inputs
	if decodeError := json.Unmarshal(encoded, &pointed); decodeError != nil {
		test.Fatal(decodeError)
	}
	for _, value := range []string{"", "0", "1"} {
		test.Setenv("ADAMIC_NATIVE_SPLIT", value)
		if keys := bothKeys(test, inherited); keys[0] == plainKey || keys[1] == plainNameKey {
			test.Errorf("ADAMIC_NATIVE_SPLIT set to %q leaves the keys of a product that is no archive", value)
		}
		if keys := bothKeys(test, said); keys != want {
			test.Errorf("ADAMIC_NATIVE_SPLIT set to %q moves the keys to %q, though it can't reach the product", value,
				keys)
		}
		if keys := bothKeys(test, pointed); keys != want {
			test.Errorf("ADAMIC_NATIVE_SPLIT set to %q gives the pointer's inputs the keys %q, want %q", value,
				keys, want)
		}
	}
	_, refusal := Get(inherited, func(string) error { return nil })
	if refusal == nil || !strings.Contains(refusal.Error(), "take Unreached out of its Inputs") {
		test.Errorf("a product that is no archive says a setting can't reach it, and is refused with %v", refusal)
	}
	test.Setenv("ADAMIC_PROGRAM_REGION", "1")
	if keys := bothKeys(test, said); keys[0] == want[0] || keys[1] == want[1] {
		test.Errorf("ADAMIC_PROGRAM_REGION leaves the keys %q, though the product says nothing of it", keys)
	}
}

// saysUnreached are the functions that name Inputs.Unreached, each with what it does with it: one recipe says it, and
// the rest read it or prove it.
var saysUnreached = map[string]string{
	"go/compiler/native/runtime_products Inputs": "says it, of the runtime's archives, which hold no program",

	"go/compiler/build_cache refusedUnreached": "refuses it of any product but an archive",
	"go/compiler/build_cache unreachedOf":      "hands both keys what an archive says, and no other product's",

	"go/compiler/build_cache TestASettingAProductSaysCantReachItMovesNoKey":       "proves the keys leave it out",
	"go/compiler/native/runtime_products TestNoSettingAnArchiveSaysMissesReaches": "proves the archives' word",
}

// Only the runtime's archives say a setting can't reach them, so the way out of keyedSettings can't spread to a product
// nobody has proven it of: every function in go that names Unreached is listed, tests with the rest, since recipes are
// in them. A listed one that no longer does is red too. Mutant: a second product says it.
func TestOnlyTheRuntimeArchivesSayASettingCantReachThem(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	root := repositoryRootForTest(test)
	naming := map[string]bool{}
	walkError := filepath.WalkDir(filepath.Join(root, "go"), func(at string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() && (entry.Name() == "testdata" || entry.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if entry.IsDir() || filepath.Ext(at) != ".go" {
			return nil
		}
		contents, readError := os.ReadFile(at)
		if readError != nil || !bytes.Contains(contents, []byte("Unreached")) {
			return readError
		}
		file, parseError := parser.ParseFile(token.NewFileSet(), at, contents, parser.SkipObjectResolution)
		if parseError != nil {
			return parseError
		}
		relative, relativePathError := filepath.Rel(root, filepath.Dir(at))
		if relativePathError != nil {
			return relativePathError
		}
		for _, declaration := range file.Decls {
			function := filepath.ToSlash(relative) + " the package"
			switch declared := declaration.(type) {
			case *ast.FuncDecl:
				function = filepath.ToSlash(relative) + " " + declared.Name.Name
			case *ast.GenDecl:
				if declared.Tok == token.TYPE {
					continue
				}
			}
			ast.Inspect(declaration, func(node ast.Node) bool {
				if name, isName := node.(*ast.Ident); isName && name.Name == "Unreached" {
					naming[function] = true
				}
				return true
			})
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	for _, function := range slices.Sorted(maps.Keys(naming)) {
		if saysUnreached[function] == "" {
			test.Errorf("%s names Unreached: a product that says a setting can't reach it is found by every run that "+
				"sets it, so prove that by a test, and list it in saysUnreached", function)
		}
	}
	for _, function := range slices.Sorted(maps.Keys(saysUnreached)) {
		if !naming[function] {
			test.Errorf("%s is listed in saysUnreached, and doesn't name Unreached", function)
		}
	}
}

// The Apple bindings are held by what their files say and not by their path alone, so an edit to one moves the keys. A
// link is read through, the directory itself, a folder in it and a file in it alike, as the compiler reads one.
// Mutants: the directory held by its path; a linked file passed over; a linked folder passed over.
//
// Not parallel: test.Setenv changes the whole process's environment.
func TestTheAppleBindingsAreHeldByTheirFiles(test *testing.T) {
	withNoSetting(test)
	for _, row := range []struct{ name, linked, to string }{
		{"a file", "", ""},
		{"the directory linked", "bindings", "real"},
		{"a file linked", "bindings/app.d.ts", "../real/app.d.ts"},
		{"a folder linked", "bindings/more", "../real"},
	} {
		root := test.TempDir()
		edited, directory := filepath.Join(root, "real", "app.d.ts"), filepath.Join(root, "bindings")
		if row.linked == "" {
			directory = filepath.Dir(edited)
		}
		link := filepath.Join(root, filepath.FromSlash(row.linked))
		for _, folder := range []string{filepath.Dir(edited), filepath.Dir(link)} {
			if createDirectoryError := os.MkdirAll(folder, 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
		}
		if row.linked != "" {
			if linkError := os.Symlink(filepath.FromSlash(row.to), link); linkError != nil {
				test.Fatal(linkError)
			}
		}
		test.Setenv(appleBindings, directory)
		seen := [][2]string{}
		for _, text := range []string{"one", "two"} {
			if writeError := os.WriteFile(edited, []byte(text), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			seen = append(seen, bothKeys(test, plainInputs))
		}
		if seen[0][0] == seen[1][0] || seen[0][1] == seen[1][1] {
			test.Errorf("%s: a binding edited leaves the keys %q as %q", row.name, seen[1], seen[0])
		}
	}
}

// A folder a key would hold that can't be read whole is refused, by Get before it looks for a product and by Key, whose
// error HoldingProducts says too: a key that held why it can't be read would stand after every later edit. The bindings
// and the sysroot each hold a link to themselves, which has no end. Mutants: the error taken for a value; Get left to
// find it out once it has a name key.
//
// Not parallel: test.Setenv changes the whole process's environment.
func TestAFolderThatCantBeReadIsRefusedAndNeverKeyed(test *testing.T) {
	withNoSetting(test)
	// With the cache off a build asks for no key but the name's, so only Get's own refusal stands before it.
	test.Setenv("ADAMIC_BUILD_CACHE", "off")
	wasm := Inputs{Name: "wasm", Flags: []string{"flag " + wasiTarget}}
	for name, inputs := range map[string]Inputs{appleBindings: plainInputs, wasiSysroot: wasm} {
		folder := test.TempDir()
		if linkError := os.Symlink(".", filepath.Join(folder, "self")); linkError != nil {
			test.Fatal(linkError)
		}
		test.Setenv(name, folder)
		built := false
		_, getError := Get(inputs, func(string) error {
			built = true
			return nil
		})
		key, keyError := Key(test.TempDir(), inputs)
		_, holdingError := HoldingProducts(test.TempDir(), plainInputs, inputs)
		for by, refusal := range map[string]error{"Get": getError, "Key": keyError, "HoldingProducts": holdingError} {
			want := name + " names " + folder + ", which can't be read whole"
			if refusal == nil || !strings.Contains(refusal.Error(), want) {
				test.Errorf("%s: %s answers %v, want it refused by its folder", name, by, refusal)
			}
		}
		if built || key != "" {
			test.Errorf("%s: a product was built %t, or keyed %q, though its folder can't be read", name, built, key)
		}
		if unsetError := os.Unsetenv(name); unsetError != nil {
			test.Fatal(unsetError)
		}
	}
}

// A link that leads nowhere is left out, and one that leads back to a folder it's in is an error and never a walk with
// no end. Mutant: the folders above left unlooked at.
func TestALinkThatLeadsNowhereOrBackIsNoFile(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	if writeError := os.WriteFile(filepath.Join(directory, "a.txt"), []byte("one"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if linkError := os.Symlink("gone", filepath.Join(directory, "b")); linkError != nil {
		test.Fatal(linkError)
	}
	files, filesError := DirectoryFiles(directory)
	if filesError != nil || len(files) != 1 || files[0].Path != "a.txt" {
		test.Errorf("the files are %v (%v), want a.txt alone", files, filesError)
	}
	if linkError := os.Symlink(".", filepath.Join(directory, "c")); linkError != nil {
		test.Fatal(linkError)
	}
	files, filesError = DirectoryFiles(directory)
	if filesError == nil || !strings.Contains(filesError.Error(), "back to") {
		test.Errorf("a folder that holds itself gives %d files and %v, want an error that says so", len(files),
			filesError)
	}
}

// computedReads are the functions that read the environment by a name their source doesn't spell where they read it, or
// all of it at once, each with what they read and why no product's key misses it.
var computedReads = map[string]string{
	"go/compiler/build_cache CompilerReport":  "the build's platform, which the report is asked under",
	"go/compiler/build_cache locations":       "each ADAMIC_ variable that names a directory, to name its place",
	"go/compiler/build_cache relativePlaces":  "all of it, to know when its places are to be made again",
	"go/compiler/build_cache requireArtifact": "all of it, for a product it only runs to see that it runs",
	"go/compiler/build_cache settings":        "each of keyedSettings, for the keys",
	"go/compiler/toolchain Environment":       "what it carries to a tool, no keyed setting among it",
	"go/compiler/toolchain GitEnvironment":    "places git needs, for git alone",
	"go/compiler/toolchain GitReadIn":         "where the shared cache is, to let git read a product there",
	"go/compiler/toolchain GitReadOn":         "where the shared cache is, to let git read a product there",
	"go/internal/benchmark Environment":       "all of it, for a runtime being timed, which makes no product",
	"go/internal/fuzz isolatedEnvironment":    "all of it, for a program being tried, which makes no product",
	"go/internal/host_configuration Require":  "where a configuration's binary is, which it then verifies",
	"go/internal/host_configuration Skip":     "where a configuration's binary is, to say it's missing",
	"go/internal/leak_check bounded":          "all of it, for a program it runs, its keyed settings held",
	"go/internal/lowered processEnvironment":  "what its own keyedEnvironment names, each in its key",
	"go/internal/wasitest Leg":                "whether a WebAssembly leg runs, and its sysroot",
	"go/internal/wasitest Require":            "whether a WebAssembly leg runs, and its sysroot",
	"go/internal/wasitest Sysroot":            "whether a WebAssembly leg runs, and its sysroot",

	"go/compiler/build_cache/cmd/product_identity runWith": "all of it, for a go test that keys its own products",
	"go/compiler/native/agreement_products platform":       "the build's platform, which the product's tools hold",

	"go/compiler/native_runtime/c/host_runtime.c": "what a program asks process.env for, by the name it gives",
}

// getenvCall is a read of the environment in C, and the name it gives when that is written there.
var getenvCall = regexp.MustCompile(`\bgetenv\(\s*(?:"(\w+)"\s*\))?`)

// cReads are the places the C and its headers under each of tops from root read the environment, their testdata left
// out, each by its file.
func cReads(test *testing.T, root string, tops ...string) []environmentRead {
	test.Helper()
	var reads []environmentRead
	for _, top := range tops {
		walkError := filepath.WalkDir(filepath.Join(root, top), func(
			at string,
			entry fs.DirEntry,
			pathError error,
		) error {
			if pathError != nil {
				return pathError
			}
			if entry.IsDir() && (entry.Name() == "testdata" || entry.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if entry.IsDir() || filepath.Ext(at) != ".c" && filepath.Ext(at) != ".h" {
				return nil
			}
			contents, readError := os.ReadFile(at)
			if readError != nil {
				return readError
			}
			relative, relativePathError := filepath.Rel(root, at)
			if relativePathError != nil {
				return relativePathError
			}
			for _, call := range getenvCall.FindAllStringSubmatch(string(contents), -1) {
				reads = append(reads, environmentRead{call[1], filepath.ToSlash(relative)})
			}
			return nil
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
	}
	return reads
}

// An environmentRead is one place the source reads the environment: the variable, "" when it isn't spelled, and the
// function, as its package's directory and its name.
type environmentRead struct{ variable, function string }

// sourcePackage is one package's files and the string constants they declare, by name.
type sourcePackage struct {
	files     []*ast.File
	constants map[string]string
}

// sourcePackages are the packages under each of tops from root, their tests and testdata left out, by directory.
func sourcePackages(test *testing.T, root string, tops ...string) map[string]*sourcePackage {
	test.Helper()
	packages := map[string]*sourcePackage{}
	for _, top := range tops {
		walkError := filepath.WalkDir(filepath.Join(root, top), func(
			at string,
			entry fs.DirEntry,
			pathError error,
		) error {
			if pathError != nil {
				return pathError
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" || entry.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(at) != ".go" || strings.HasSuffix(at, "_test.go") {
				return nil
			}
			file, parseError := parser.ParseFile(token.NewFileSet(), at, nil, parser.SkipObjectResolution)
			if parseError != nil {
				return parseError
			}
			relative, relativePathError := filepath.Rel(root, filepath.Dir(at))
			if relativePathError != nil {
				return relativePathError
			}
			directory := filepath.ToSlash(relative)
			if packages[directory] == nil {
				packages[directory] = &sourcePackage{constants: map[string]string{}}
			}
			packages[directory].files = append(packages[directory].files, file)
			for _, declaration := range file.Decls {
				general, isGeneral := declaration.(*ast.GenDecl)
				if !isGeneral || general.Tok != token.CONST {
					continue
				}
				for _, spec := range general.Specs {
					values, isValues := spec.(*ast.ValueSpec)
					if !isValues || len(values.Names) != len(values.Values) {
						continue
					}
					for index, name := range values.Names {
						if text, isText := spelled(values.Values[index]); isText {
							packages[directory].constants[name.Name] = text
						}
					}
				}
			}
			return nil
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
	}
	return packages
}

// spelled is the text a string literal spells, and whether expression is one.
func spelled(expression ast.Expr) (string, bool) {
	literal, isLiteral := expression.(*ast.BasicLit)
	if !isLiteral || literal.Kind != token.STRING {
		return "", false
	}
	text, unquoteError := strconv.Unquote(literal.Value)
	return text, unquoteError == nil
}

// environmentReads are the places packages read the environment through os or syscall: a name spelled where it's read,
// or by a constant of this package or another of them, and "" for any other name, for all of it at once, and for a
// reader handed on as a value.
func environmentReads(packages map[string]*sourcePackage) []environmentRead {
	const module = "github.com/system-inc/adamic/"
	var reads []environmentRead
	for directory, each := range packages {
		for _, file := range each.files {
			imported := map[string]string{}
			for _, spec := range file.Imports {
				from, isText := spelled(spec.Path)
				if !isText {
					continue
				}
				name := path.Base(from)
				if spec.Name != nil {
					name = spec.Name.Name
				}
				imported[name] = strings.TrimPrefix(from, module)
			}
			for _, declaration := range file.Decls {
				function := directory + " the package"
				if declared, isFunction := declaration.(*ast.FuncDecl); isFunction {
					function = directory + " " + declared.Name.Name
				}
				named := map[*ast.SelectorExpr]string{}
				ast.Inspect(declaration, func(node ast.Node) bool {
					if call, isCall := node.(*ast.CallExpr); isCall && len(call.Args) == 1 {
						if reader, isReader := call.Fun.(*ast.SelectorExpr); isReader {
							named[reader] = variableNamed(call.Args[0], packages, each, imported)
						}
					}
					reader, isReader := node.(*ast.SelectorExpr)
					if !isReader {
						return true
					}
					from, isNamed := reader.X.(*ast.Ident)
					if !isNamed || imported[from.Name] != "os" && imported[from.Name] != "syscall" ||
						!slices.Contains([]string{"Getenv", "LookupEnv", "Environ"}, reader.Sel.Name) {
						return true
					}
					reads = append(reads, environmentRead{named[reader], function})
					return true
				})
			}
		}
	}
	return reads
}

// variableNamed is the variable expression names, by a literal or a constant, "" when it names none that can be read.
func variableNamed(
	expression ast.Expr,
	packages map[string]*sourcePackage,
	here *sourcePackage,
	imported map[string]string,
) string {
	if text, isText := spelled(expression); isText {
		return text
	}
	switch expression := expression.(type) {
	case *ast.Ident:
		return here.constants[expression.Name]
	case *ast.SelectorExpr:
		from, isNamed := expression.X.(*ast.Ident)
		if isNamed && packages[imported[from.Name]] != nil {
			return packages[imported[from.Name]].constants[expression.Sel.Name]
		}
	}
	return ""
}

// settingFolders are where what builds a product is: the compiler, the command a product's build runs it by, and what
// both share.
var settingFolders = []string{"go/compiler", "go/command/adamic", "go/internal"}

// Every ADAMIC_ variable settingFolders read outside their tests, in Go or in C, is held by every key or listed with
// why it changes no product, and a read by a name the source doesn't spell is listed by its function, or its C file,
// with what it reads, so a new setting can't leave the keys short unseen. A product that runs a built program and keeps
// what it prints hands the C's settings on, and no product's kept output changes with one. A listed name nothing reads
// is red too, so neither list outlives what it says. Mutants: a setting taken out of unkeyedSettings; a computed read
// taken out of computedReads; the command left out of settingFolders; the C left unread.
//
// Tests are left out, and recipes are in them. Of the names a recipe of go/command/steward/product_recipes reaches in a
// test file, followed from its function through every name its package and the packages it imports declare, two that
// are in neither list change what is built: ADAMIC_DECODE_RUNTIME and ADAMIC_WASI_RUNTIME each name a planted runtime,
// and decodeAsciiDecoder and strictWasiRuntime hold every file of it by its content.
func TestEverySettingReadIsKeyedOrExplained(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	// Reads: *.[ch]
	root := repositoryRootForTest(test)
	reads := environmentReads(sourcePackages(test, root, settingFolders...))
	reads = append(reads, cReads(test, root, settingFolders...)...)
	read, computed := map[string]bool{}, map[string]bool{}
	for _, each := range reads {
		switch {
		case each.variable == "":
			computed[each.function] = true
			if computedReads[each.function] == "" {
				test.Errorf("%s reads the environment by a name its source doesn't spell there, or all of it: list it "+
					"in computedReads with what it reads and why no key misses it", each.function)
			}
		case strings.HasPrefix(each.variable, "ADAMIC_"):
			read[each.variable] = true
			if !slices.Contains(keyedSettings, each.variable) && unkeyedSettings[each.variable] == "" {
				test.Errorf("%s reads %s, which no key holds: add it to keyedSettings if it can change what a build "+
					"makes, or to unkeyedSettings with why it can't", each.function, each.variable)
			}
		}
	}
	// The gate inputs' places are read through a list's names (imageCheckouts).
	read["ADAMIC_CSS_FIXTURES"], read["ADAMIC_CYCLE_LEDGER_ROOT"] = true, true
	for _, name := range slices.Concat(keyedSettings, slices.Sorted(maps.Keys(unkeyedSettings))) {
		if !read[name] {
			test.Errorf("%s is listed, and nothing in %q reads it", name, settingFolders)
		}
	}
	for _, function := range slices.Sorted(maps.Keys(computedReads)) {
		if !computed[function] {
			test.Errorf("%s is listed in computedReads, and reads no name its source doesn't spell", function)
		}
	}
	test.Logf("%d settings read, %d of them keyed; %d functions read names their source doesn't spell", len(read),
		len(keyedSettings), len(computed))
}
