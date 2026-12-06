package parser

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/toolchain"
)

const repository = "../../.."
const compilerCommit = "050880ce59e30b356b686bd3144efe24f875ebc8"

var portFiles = []string{"nodes.ts", "grammar.ts", "lookahead.ts", "statements.ts", "jsx.ts", "parser.ts", "main.ts"}

type execution struct {
	output   []byte
	duration time.Duration
}

func goOracle(test *testing.T) string {
	test.Helper()
	return parserGuardOracle(test)
}

type portBuild struct {
	once   sync.Once
	binary string
}

var portBuilds sync.Map

// buildPort is the port in directory built natively, as a product: the tree build makes each one ahead through its
// TestProduct_ (port_products_test.go), so no test pays for a lower and a native build inside its own time. Each
// source is fetched once per process, since many tests ask for the control.
func buildPort(test *testing.T, directory string, sanitize bool) string {
	test.Helper()
	value, _ := portBuilds.LoadOrStore(
		fmt.Sprintf("%s sanitize=%t", wholeMutantsSourceHash(test, directory), sanitize),
		&portBuild{},
	)
	build, isBuild := value.(*portBuild)
	if !isBuild {
		test.Fatalf("port build is stored as %T, not *portBuild", value)
	}
	build.once.Do(func() { build.binary = wholeMutantBuildPortProduct(test, directory, sanitize) })
	if build.binary == "" {
		test.Fatal("port product preparation failed in an earlier test")
	}
	return build.binary
}

func copyPort(test *testing.T, file, from, to string) string {
	test.Helper()
	directory := test.TempDir()
	for _, name := range portFiles {
		data, readError := os.ReadFile(name)
		if readError != nil {
			test.Fatal(readError)
		}
		source := string(data)
		// Reads: stage1/typescript/scanner/scanner.ts
		scannerDirectory, absolutePathError := filepath.Abs("../scanner/scanner.ts")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		source = strings.ReplaceAll(source, "../scanner/scanner.ts", scannerDirectory)
		if name == file {
			if strings.Count(source, from) != 1 {
				test.Fatalf("mutant must change exactly one site in %s: %q", file, from)
			}
			source = strings.Replace(source, from, to, 1)
		}
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return directory
}

func node(test *testing.T, directory, manifest string, count bool) execution {
	test.Helper()
	runner, absolutePathError := filepath.Abs(filepath.Join(repository, "oracle/node.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	arguments := []string{
		"--disable-warning=ExperimentalWarning",
		runner,
		filepath.Join(directory, "main.ts"),
		"--manifest",
		manifest,
	}
	if count {
		arguments = append(arguments, "--count")
	}
	return execute(test, "", "node", arguments...)
}

func difference(got, want []byte) string {
	if bytes.Equal(got, want) {
		return ""
	}
	gotLines, wantLines := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
	for lineIndex := 0; lineIndex < len(gotLines) || lineIndex < len(wantLines); lineIndex++ {
		left, right := "<EOF>", "<EOF>"
		if lineIndex < len(gotLines) {
			left = gotLines[lineIndex]
		}
		if lineIndex < len(wantLines) {
			right = wantLines[lineIndex]
		}
		if left != right {
			caseLine := ""
			for earlier := lineIndex; earlier >= 0; earlier-- {
				if earlier < len(wantLines) && strings.HasPrefix(wantLines[earlier], "case ") {
					caseLine = wantLines[earlier]
					break
				}
			}
			start := lineIndex - 5
			if start < 0 {
				start = 0
			}
			end := lineIndex + 5
			if end > len(wantLines) {
				end = len(wantLines)
			}
			return fmt.Sprintf(
				"%s line %d: port %q, Go %q\nGo context:\n%s",
				caseLine,
				lineIndex+1,
				left,
				right,
				strings.Join(wantLines[start:end], "\n"),
			)
		}
	}
	return "different bytes"
}

func compilerManifest(test *testing.T) (string, int) {
	test.Helper()
	source := os.Getenv("ADAMIC_TYPESCRIPT_SOURCE")
	if source == "" {
		test.Skip("set ADAMIC_TYPESCRIPT_SOURCE to the pinned v6.0.3 checkout")
	}
	output, outputError := toolchain.GitCommand("-C", source, "rev-parse", "HEAD").Output()
	if outputError != nil || strings.TrimSpace(string(output)) != compilerCommit {
		test.Fatalf("corpus pin differs: %q %v", output, outputError)
	}
	var manifest strings.Builder
	files := 0
	walkError := filepath.WalkDir(filepath.Join(
		source,
		"src/compiler",
	), func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".ts") {
			manifest.WriteString(path + "\n")
			files++
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	path := filepath.Join(test.TempDir(), "compiler.txt")
	if writeError := os.WriteFile(path, []byte(manifest.String()), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path, files
}

// Not parallel: initializes shared compilerExpressionsProducts before the parallel shards run.
func TestCompilerExpressionsAgree_Setup(test *testing.T) {
	compilerExpressionsSetup(test)
}
