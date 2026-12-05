package postcss

import (
	"encoding/json"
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
	"unicode/utf8"
)

func adamicCohereTexts(t *testing.T) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(path, "_test.go") && !strings.HasPrefix(entry.Name(), "adamic_") {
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
		if !strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "adamic_") {
			continue
		}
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

func TestAdamicPortCases(t *testing.T) {
	var request struct {
		Cases, Answers, Repository, Fixtures string
		Roots                                []string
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
	texts := adamicCohereTexts(t)
	parseFixtures := adamicParseFixtures(t, request.Repository, "postcss.json")
	for _, fixture := range parseFixtures {
		texts = append(texts, fixture.Text)
	}
	for _, fixture := range adamicParseFixtures(t, request.Repository, "postcss_scss.json") {
		texts = append(texts, fixture.Text)
	}
	files := map[string]int{}
	// The repository's corpus is its corpus roots (css's cssCorpusRoots), never the whole repository (#t128y5x).
	if len(request.Roots) == 0 {
		t.Fatal("the request names no corpus roots")
	}
	var roots []string
	for _, root := range request.Roots {
		roots = append(roots, filepath.Join(request.Repository, filepath.FromSlash(root)))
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
			ext := strings.ToLower(filepath.Ext(path))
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
			files[ext]++
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("corpus files: %v", files)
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
	// Every truncation of the fixture strings, at valid Unicode boundaries.
	for _, fixture := range parseFixtures {
		for index := range fixture.Text {
			texts = append(texts, fixture.Text[:index])
		}
	}
	escape := strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)
	var cases strings.Builder
	for _, text := range texts {
		if !utf8.ValidString(text) {
			t.Fatal("invalid UTF-8 in generated corpus")
		}
		for _, mode := range []string{"C", "S"} {
			cases.WriteString(">" + mode + escape.Replace(text) + "\n")
		}
	}
	if err := os.WriteFile(request.Cases, []byte(cases.String()), 0644); err != nil {
		t.Fatal(err)
	}
	t.Logf("enumerated %d cases", strings.Count(cases.String(), "\n"))
}
