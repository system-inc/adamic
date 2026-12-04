package postcss

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	goparser "go/parser"
	gotoken "go/token"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// adamicCohereTexts is every distinct string constant in cohere's css test files, in walk order: the live files beside
// this package, or with frozen set, the copies stage 1 froze there, each named with .txt after its name.
func adamicCohereTexts(t *testing.T, frozen string) []string {
	t.Helper()
	directory, suffix := "..", "_test.go"
	if frozen != "" {
		directory, suffix = filepath.Join(frozen, "cohere", "internal", "format", "css"), "_test.go.txt"
	}
	var paths []string
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(path, suffix) && !strings.HasPrefix(entry.Name(), "adamic_") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	seen := map[string]bool{}
	var constant func(expression ast.Expr) (string, bool)
	constant = func(expression ast.Expr) (string, bool) {
		switch typed := expression.(type) {
		case *ast.BasicLit:
			if typed.Kind != gotoken.STRING {
				return "", false
			}
			text, err := strconv.Unquote(typed.Value)
			return text, err == nil
		case *ast.ParenExpr:
			return constant(typed.X)
		case *ast.BinaryExpr:
			if typed.Op != gotoken.ADD {
				return "", false
			}
			left, isLeft := constant(typed.X)
			right, isRight := constant(typed.Y)
			return left + right, isLeft && isRight
		}
		return "", false
	}
	files := gotoken.NewFileSet()
	for _, name := range paths {
		file, err := goparser.ParseFile(files, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if _, isImport := node.(*ast.ImportSpec); isImport {
				return false
			}
			expression, isExpression := node.(ast.Expr)
			if !isExpression {
				return true
			}
			text, isConstant := constant(expression)
			if !isConstant {
				return true
			}
			if !seen[text] {
				seen[text] = true
				texts = append(texts, text)
			}
			// A sum is one text; its parts are not texts of their own.
			return false
		})
	}
	return texts
}

// adamicParseFixture is one of cohere's inline parse fixtures, as stage 1 keeps them (testdata/parse_fixtures).
type adamicParseFixture struct{ Name, Text string }

// adamicParseFixtures reads one of stage 1's parse fixture files, cohere 5360753e's inline PostCSS inputs, which left
// cohere with its Prettier fork (c075b4a19bd): file is postcss.json or postcss_scss.json, under repository.
func adamicParseFixtures(t *testing.T, repository, file string) []adamicParseFixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repository, "stage1", "cohere", "css", "testdata", "parse_fixtures", file))
	if err != nil {
		t.Fatal(err)
	}
	var fixtures struct {
		About  string
		Inputs []adamicParseFixture
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&fixtures); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	if len(fixtures.Inputs) == 0 {
		t.Fatalf("%s holds no inputs", file)
	}
	return fixtures.Inputs
}

// TestAdamicPortCases enumerates the corpus and writes its cases, Go's answers to them and their keys to the paths the
// request in ADAMIC_PORT_REQUEST names.
//
// With Frozen set, the request asks for the corpus the Prettier fork's recorded answers cover (stage 1's
// testdata/forkcorpus): cohere's test literals and the corpus roots' stylesheets are read from the copies there, each
// at its repository path under Frozen with .txt after its name, and keyed as the live files are.
func TestAdamicPortCases(t *testing.T) {
	t.Parallel()
	var request struct {
		Cases, Answers, IDs, Repository, Fixtures, Frozen string
		Roots                                             []string
	}
	path := os.Getenv("ADAMIC_PORT_REQUEST")
	if path == "" {
		t.Skip("run by Adamic CSS slice")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &request); err != nil {
		t.Fatal(err)
	}
	texts := adamicCohereTexts(t, request.Frozen)
	keys := make([]string, len(texts))
	for i := range keys {
		keys[i] = fmt.Sprintf("pinned/cohere@7945d102a6c18dd36adf9114a758ce646e8b2359/%d", i)
	}
	parseFixtures := adamicParseFixtures(t, request.Repository, "postcss.json")
	for _, fixture := range parseFixtures {
		texts = append(texts, fixture.Text)
		keys = append(keys, "parse_fixtures/postcss/"+fixture.Name)
	}
	for _, fixture := range adamicParseFixtures(t, request.Repository, "postcss_scss.json") {
		texts = append(texts, fixture.Text)
		keys = append(keys, "parse_fixtures/postcss_scss/"+fixture.Name)
	}
	files := map[string]int{}
	repositoryFiles := 0
	// The repository's corpus is its corpus roots (css's cssCorpusRoots), walked in order, never the whole repository,
	// whose listings would enter every product's read set that reads the corpus (#t128y5x). Keys stay relative to the
	// repository, so the corpus is the one a whole-repository walk found.
	if len(request.Roots) == 0 {
		t.Fatal("the request names no corpus roots")
	}
	// base is the directory the roots lie under and keys are relative to, and suffix is what a file's name adds to the
	// stylesheet's: the repository's own files, or their frozen copies. ADAMIC_CSS_FIXTURES is never frozen.
	base, suffix := request.Repository, ""
	if request.Frozen != "" {
		base, suffix = request.Frozen, ".txt"
	}
	var roots []string
	for _, root := range request.Roots {
		roots = append(roots, filepath.Join(base, filepath.FromSlash(root)))
	}
	if request.Fixtures != "" {
		roots = append(roots, request.Fixtures)
	} else {
		t.Log("Prettier fixtures absent; set ADAMIC_CSS_FIXTURES")
	}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == ".git" || entry.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			copySuffix := suffix
			if root == request.Fixtures {
				copySuffix = ""
			}
			stylesheet, isCopy := strings.CutSuffix(path, copySuffix)
			if !isCopy {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(stylesheet))
			if ext != ".css" && ext != ".scss" && ext != ".less" {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !utf8.Valid(data) {
				return fmt.Errorf("%s is not UTF-8", path)
			}
			texts = append(texts, string(data))
			keyBase, prefix := request.Fixtures, "fixtures/"
			if root != request.Fixtures {
				keyBase, prefix = base, "repository/"
				repositoryFiles++
			}
			relative, err := filepath.Rel(keyBase, stylesheet)
			if err != nil {
				return err
			}
			keys = append(keys, prefix+filepath.ToSlash(relative)+":0")
			files[ext]++
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if repositoryFiles == 0 {
		t.Fatal("repository CSS corpus is empty")
	}
	t.Logf("corpus files: %v", files)
	generatedStart := len(texts)
	parts := []string{"a", ".a", "#a", "&", "@unknown", "@media screen", "@supports (a:b)", "@a", " ", "\n", "\t", "/*x*/", "/* */", "// a\n", ":", ";", "{", "}", "(", ")", "[", "]", "--x", "b", "c", "!important", "! IMPORTANT", "1px", "#{$x}", "\"a\"", "'x'", "url(x)", "url(a(b))", "a\\:b", "\\e9 ", "😀", "é", ",", "!default"}
	random := rand.New(rand.NewSource(20261006))
	for range 6000 {
		var b strings.Builder
		for range 1 + random.Intn(18) {
			b.WriteString(parts[random.Intn(len(parts))])
		}
		texts = append(texts, b.String())
	}
	for _, comment := range []string{"", "/*x*/", "/* */", "// x\n"} {
		for _, value := range []string{"", "a", "(a:b)", "{a:b}", "{a:{b:c}}", "url(a(b))", "'/*x*/'", "[a;b]", "!important", "#{a}", "a:b", "a b:c"} {
			texts = append(texts, "a"+comment+"{"+comment+"--x"+comment+":"+comment+value+comment+";"+comment+"}")
		}
	}
	for i := generatedStart; i < len(texts); i++ {
		keys = append(keys, fmt.Sprintf("generated/seed-20261006/%d", i-generatedStart))
	}
	// Every truncation of the fixture strings, at valid Unicode boundaries.
	for _, fixture := range parseFixtures {
		for index := range fixture.Text {
			texts = append(texts, fixture.Text[:index])
			keys = append(keys, fmt.Sprintf("truncations/postcss/%s/%d", fixture.Name, index))
		}
	}
	escape := strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)
	var ids []string
	var cases, answers strings.Builder
	count, parsed := 0, 0
	for textIndex, text := range texts {
		if !utf8.ValidString(text) {
			t.Fatal("invalid UTF-8 in generated corpus")
		}
		for _, mode := range []string{"C", "S"} {
			ids = append(ids, keys[textIndex]+":"+mode)
			cases.WriteString(">" + mode + escape.Replace(text) + "\n")
			fmt.Fprintf(&answers, "case %d\n", count)
			count++
			tree, err := Parse(text)
			if mode == "S" {
				tree, err = ParseScss(text)
			}
			var answer any
			if err != nil {
				var syntax *CssSyntaxError
				if errors.As(err, &syntax) {
					fields := map[string]any{"name": syntax.Name(), "reason": syntax.Reason, "line": syntax.Line, "column": syntax.Column, "offset": syntax.Offset}
					if syntax.HasEnd {
						fields["endLine"] = syntax.EndLine
						fields["endColumn"] = syntax.EndColumn
						fields["endOffset"] = syntax.EndOffset
					}
					answer = fields
				} else {
					answer = map[string]any{"notCssSyntaxError": err.Error()}
				}
				answers.WriteString("error ")
			} else {
				answer = dumpParseValue(tree, func(index int) int { return index })
				parsed++
			}
			encoder := json.NewEncoder(&answers)
			encoder.SetEscapeHTML(false)
			if err := encoder.Encode(answer); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(request.Cases, []byte(cases.String()), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(request.Answers, []byte(answers.String()), 0644); err != nil {
		t.Fatal(err)
	}
	if request.IDs != "" {
		data, err := json.Marshal(ids)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(request.IDs, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d cases, %d parsed", count, parsed)
	// The frozen corpus is only enumerated, for the fork's comparison; the parser's throughput is the live corpus's.
	if request.Frozen != "" {
		return
	}
	started := time.Now()
	checked, nodes := 0, 0
	for range 10 {
		for _, text := range texts {
			for _, scss := range []bool{false, true} {
				parse := Parse
				if scss {
					parse = ParseScss
				}
				tree, err := parse(text)
				if err == nil {
					checked++
					nodes += len(tree.List("nodes"))
				}
			}
		}
	}
	t.Logf("Go: %d stylesheets in %s, %.0f stylesheets/s; %d parsed, %d children", len(texts)*20, time.Since(started), float64(len(texts)*20)/time.Since(started).Seconds(), checked, nodes)
}
