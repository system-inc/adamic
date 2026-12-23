package dry

import (
	"fmt"
	"go/ast"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// quotedInclude is an include of C's that names its file from the folder of the file it stands in.
var quotedInclude = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*include[ \t]*"([^"]+)"`)

// embedDirective is the comment that has go build files into a package.
const embedDirective = "//go:embed "

// cgoFolder is one folder's Go files as outsideIncludes reads them: what they import and embed, and the C each file
// that imports "C" holds in its comments, by the file.
type cgoFolder struct {
	imports, embeds []string
	preambles       map[string]string
}

// Go hashes a cgo package by the files in the package's own folder. It doesn't see what a header there includes from
// another folder, so an edit to that file gets the old compile from a warm cache, and what's built holds old code. A
// package that includes one has to import the package that embeds it, whose build changes with the file.
// Mutants: the archive's import taken out; a file in a folder below passed over; an include in an included file passed
// over; an import of a package that doesn't embed the file taken for one that does.
func TestNoPackageIncludesAFileGoDoesntHash(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	// Reads: *.c
	// Reads: *.h
	problems, includesError := outsideIncludes(filepath.Join("..", "..", ".."))
	if includesError != nil {
		test.Fatal(includesError)
	}
	for _, problem := range problems {
		test.Error(problem)
	}
}

// Each tree has the package p, whose Go file imports "C" and includes p.h, and says which files outside p's folder p
// builds in without go's knowing.
func TestAnIncludeOutOfItsFolderNeedsAnImportThatEmbedsIt(test *testing.T) {
	test.Parallel()
	const (
		plain    = "package p\n\n// #include \"p.h\"\nimport \"C\"\n"
		imported = "package p\n\n// #include \"p.h\"\nimport \"C\"\n\nimport _ \"example.invalid/out\"\n"
		embeds   = "package out\n\nimport _ \"embed\"\n\n//go:embed out.h\nvar Header []byte\n"
	)
	for name, tree := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"a header beside it": {files: map[string]string{"p/p.go": plain, "p/p.h": "int p;\n"}},
		"a header in another folder": {
			files: map[string]string{"p/p.go": plain, "p/p.h": "#include \"../out/out.h\"\n", "out/out.h": "int o;\n"},
			want:  []string{"out/out.h"},
		},
		"a header in a folder below": {
			files: map[string]string{"p/p.go": plain, "p/p.h": "#include \"below/b.h\"\n", "p/below/b.h": "int b;\n"},
			want:  []string{"p/below/b.h"},
		},
		"a header a C file includes": {
			files: map[string]string{
				"p/p.go": plain, "p/p.h": "int p;\n", "p/p.c": "#include \"../out/out.h\"\n", "out/out.h": "int o;\n",
			},
			want: []string{"out/out.h"},
		},
		"imported and embedded": {
			files: map[string]string{
				"p/p.go": imported, "p/p.h": "#include \"../out/out.h\"\n", "out/out.h": "int o;\n",
				"out/out.go": embeds,
			},
		},
		"imported, and it includes another": {
			files: map[string]string{
				"p/p.go": imported, "p/p.h": "#include \"../out/out.h\"\n", "out/out.h": "#include \"more.h\"\n",
				"out/more.h": "int m;\n", "out/out.go": embeds,
			},
			want: []string{"out/more.h"},
		},
		"imported and not embedded": {
			files: map[string]string{
				"p/p.go": imported, "p/p.h": "#include \"../out/out.h\"\n", "out/out.h": "int o;\n",
				"out/out.go": "package out\n",
			},
			want: []string{"out/out.h"},
		},
		"a header an include path finds": {
			files: map[string]string{"p/p.go": plain, "p/p.h": "#include \"elsewhere.h\"\n"},
		},
	} {
		root := test.TempDir()
		for file, content := range tree.files {
			place := filepath.Join(root, filepath.FromSlash(file))
			if createDirectoryError := os.MkdirAll(filepath.Dir(place), 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			if writeError := os.WriteFile(place, []byte(content), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
		problems, includesError := outsideIncludes(root)
		if includesError != nil {
			test.Fatalf("%s: %v", name, includesError)
		}
		if len(problems) != len(tree.want) {
			test.Errorf("%s: got %q, want one for each of %q", name, problems, tree.want)
			continue
		}
		for index, file := range tree.want {
			if !strings.HasPrefix(problems[index], "p builds in "+file+",") {
				test.Errorf("%s: got %q, want it to name %s", name, problems[index], file)
			}
		}
	}
}

// outsideIncludes says, a problem each, which file outside its folder a cgo package of the tree at root builds in with
// no import of the package that embeds it. An include that names no file from where it stands is one an include path
// finds, whose folders the build cache holds by themselves.
func outsideIncludes(root string) ([]string, error) {
	folders := map[string]*cgoFolder{}
	readError := goFiles(root, func(file string, parsed *ast.File, _ fileValues) error {
		folder := folders[path.Dir(file)]
		if folder == nil {
			folder = &cgoFolder{preambles: map[string]string{}}
			folders[path.Dir(file)] = folder
		}
		comments := ""
		for _, group := range parsed.Comments {
			for _, comment := range group.List {
				if embedded, found := strings.CutPrefix(comment.Text, embedDirective); found {
					folder.embeds = append(folder.embeds, strings.Fields(embedded)...)
				}
				comments += strings.TrimPrefix(strings.TrimPrefix(comment.Text, "//"), "/*") + "\n"
			}
		}
		for _, imported := range parsed.Imports {
			named, unquoteError := strconv.Unquote(imported.Path.Value)
			if unquoteError != nil {
				return fmt.Errorf("%s: the import %s: %w", file, imported.Path.Value, unquoteError)
			}
			if named == "C" {
				folder.preambles[file] = comments
			}
			folder.imports = append(folder.imports, named)
		}
		return nil
	})
	if readError != nil {
		return nil, readError
	}
	problems := []string{}
	for name, folder := range folders {
		if len(folder.preambles) == 0 {
			continue
		}
		outside, outsideError := builtInFromOutside(root, name, folder.preambles)
		if outsideError != nil {
			return nil, outsideError
		}
		for _, file := range outside {
			holder := path.Dir(file)
			if folders[holder] != nil && slices.Contains(folders[holder].embeds, path.Base(file)) &&
				slices.ContainsFunc(folder.imports, func(imported string) bool {
					return strings.HasSuffix(imported, "/"+holder)
				}) {
				continue
			}
			problems = append(problems, fmt.Sprintf("%s builds in %s, and go doesn't hash a file outside a cgo "+
				"package's own folder, so an edit to it gets the old compile from a warm cache. Embed the file in a "+
				"package in its folder, and import that one here", name, file))
		}
	}
	slices.Sort(problems)
	return problems, nil
}

// builtInFromOutside is every file of the tree at root outside folder that the cgo package there includes, by its
// preambles, its C files and headers and whatever those include, each once and sorted.
func builtInFromOutside(root, folder string, preambles map[string]string) ([]string, error) {
	entries, readDirectoryError := fs.ReadDir(os.DirFS(root), folder)
	if readDirectoryError != nil {
		return nil, readDirectoryError
	}
	reached := []string{}
	for _, entry := range entries {
		if extension := path.Ext(entry.Name()); !entry.IsDir() && (extension == ".c" || extension == ".h") {
			reached = append(reached, path.Join(folder, entry.Name()))
		}
	}
	follow := func(file, content string) {
		for _, include := range quotedInclude.FindAllStringSubmatch(content, -1) {
			target := path.Join(path.Dir(file), include[1])
			if !fs.ValidPath(target) || slices.Contains(reached, target) {
				continue
			}
			if held, statError := fs.Stat(os.DirFS(root), target); statError == nil && !held.IsDir() {
				reached = append(reached, target)
			}
		}
	}
	for file, content := range preambles {
		follow(file, content)
	}
	outside := []string{}
	// follow adds to reached, so a file an included one includes is read in its turn.
	for index := 0; index < len(reached); index++ {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(reached[index])))
		if readError != nil {
			return nil, readError
		}
		follow(reached[index], string(content))
		if path.Dir(reached[index]) != folder {
			outside = append(outside, reached[index])
		}
	}
	slices.Sort(outside)
	return outside, nil
}
