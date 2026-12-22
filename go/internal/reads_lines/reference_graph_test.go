package reads_lines

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/internal/reads_lines/reads_comment"
)

// classFixture is a stand-in repository whose package reader declares a read from every place a // Reads comment
// can sit: a guard test, a helper only guard tests call, a var only a guard test reads, a product test, a helper a
// product test reaches only through a table of funcs (which a guard test also calls), a helper both kinds call,
// TestMain, a var's initializer, a function nothing reaches, a comment between declarations, and the package's
// non-test code. Its vars that wrap a function in sync.OnceValue declare one read a guard test asks for, one a product
// test does, one whose argument is a call, which runs at once, and one in a file whose sync is another package. A glob
// a guard and a product comment both declare is one line. Package broken holds a guard test beside a file that doesn't
// parse. Package starter starts reader's tests by names in strings: one whole, one by the start a -run pattern gives,
// and one only by a start in a string that is no pattern, which starts nothing.
func classFixture(test *testing.T) (string, []string) {
	test.Helper()
	root := test.TempDir()
	files := map[string]string{
		"go.mod":           "module example.com/standin\n\ngo 1.24\n",
		"reader/reader.go": "package reader\n\nfunc Load() {\n\t// Reads: nontest/data.txt\n}\n",
		"reader/reader_test.go": "package reader\n\nimport \"testing\"\n\n" +
			"func TestGuardOnly(test *testing.T) {\n\t// Reads: guard/test.txt\n\tguardHelper()\n\t_ = listed\n}\n\n" +
			"func guardHelper() {\n\t// Reads: guard/helper.txt\n\t// Reads: mixed/*.txt\n}\n\n" +
			"// Reads: guard/listed.txt\nvar listed = []string{\"guard\"}\n\n" +
			"func TestProduct_Make(test *testing.T) {\n\t// Reads: product/test.txt\n\t// Reads: mixed/*.txt\n" +
			"\tsteps := map[string]func(){\"tabled\": tabledHelper}\n" +
			"\tfor _, step := range steps {\n\t\tstep()\n\t}\n\tsharedHelper()\n}\n\n" +
			"func tabledHelper() {\n\t// Reads: product/tabled.txt\n}\n\n" +
			"func TestTabled(test *testing.T) {\n\ttabledHelper()\n}\n\n" +
			"func TestShared(test *testing.T) {\n\tsharedHelper()\n}\n\n" +
			"func sharedHelper() {\n\t// Reads: product/shared.txt\n}\n\n" +
			"func TestMain(m *testing.M) {\n\t// Reads: product/main.txt\n\tm.Run()\n}\n\n" +
			"var initialized = func() int {\n\t// Reads: product/initializer.txt\n\treturn 1\n}()\n\n" +
			"func unreached() {\n\t// Reads: unknown/unreached.txt\n}\n\n" +
			"// Reads: unknown/between.txt\n\n" +
			"const placed = 1\n",
		"reader/started_test.go": "package reader\n\nimport \"testing\"\n\n" +
			"func TestStartedByName(test *testing.T) {\n\t// Reads: named/whole.txt\n}\n\n" +
			"func TestPartlyNamed(test *testing.T) {\n\t// Reads: named/part.txt\n}\n\n" +
			"// TestMentionedOnly is named in this comment and by a part of its name.\n" +
			"func TestMentionedOnly(test *testing.T) {\n\t// Reads: named/mention.txt\n}\n",
		"starter/starter_test.go": "package starter\n\nimport \"testing\"\n\n" +
			"func TestProduct_Start(test *testing.T) {\n" +
			"\t_ = []string{\"-test.run=TestPartly\", \"\\nTestStartedByName\", \"TestMentioned\"}\n}\n",
		"reader/once_test.go": "package reader\n\nimport (\n\t\"sync\"\n\t\"testing\"\n)\n\n" +
			"var guardOnce = sync.OnceValue(func() int {\n\t// Reads: once/guard.txt\n\treturn 1\n})\n\n" +
			"var productOnce = sync.OnceValue(func() int {\n\t// Reads: once/product.txt\n\treturn 1\n})\n\n" +
			"var calledOnce = sync.OnceValue(func() func() int {\n" +
			"\t// Reads: once/called.txt\n\treturn nil\n}())\n\n" +
			"func TestOnce(test *testing.T) {\n\tguardOnce()\n\tproductOnce()\n\t_ = calledOnce\n}\n\n" +
			"func TestProduct_Once(test *testing.T) {\n\tproductOnce()\n}\n",
		"reader/other_sync_test.go": "package reader\n\n" +
			"import (\n\tsync \"example.com/standin/eager\"\n\t\"testing\"\n)\n\n" +
			"var eagerOnce = sync.OnceValue(func() int {\n\t// Reads: once/eager.txt\n\treturn 1\n})\n\n" +
			"func TestEager(test *testing.T) {\n\t_ = eagerOnce\n}\n",
		"broken/broken_test.go": "package broken\n\nimport \"testing\"\n\n" +
			"func TestGuard(test *testing.T) {\n\t// Reads: broken/guard.txt\n}\n",
		"broken/unparsed_test.go": "package broken\n\nfunc {\n",
	}
	var paths []string
	for name, text := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if makeError := os.MkdirAll(filepath.Dir(file), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(file, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		paths = append(paths, name)
	}
	slices.Sort(paths)
	return root, paths
}

// Each comment's class is what reaches the declaration it sits in, read as a reference graph: a helper a product test
// names in a table of funcs is Product though no call of it is written there. Mutant: a graph of calls alone, where
// only the function a call expression names is reached, leaves tabledHelper reached by TestTabled alone, a Guard.
// Mutant: a TestProduct_ test read as a guard test makes product/test.txt a Guard. Mutants of the once rule: every
// var's initializer run at the start makes once/guard.txt Product; any argument taken for a function not yet called
// makes once/called.txt a Guard; and a sync of another name's package taken for the standard library's makes
// once/eager.txt one. Mutants of the names in strings: none read, and named/whole.txt is a Guard; the start in a -run
// pattern unread, and named/part.txt is one.
func TestEachReadsCommentsClassIsWhatReachesItsDeclaration(test *testing.T) {
	test.Parallel()
	root, paths := classFixture(test)
	comments, commentsError := commentsIn(root, paths)
	if commentsError != nil {
		test.Fatal(commentsError)
	}
	got := map[string][]Class{}
	for _, comment := range comments {
		got[comment.Declaration.Glob] = append(got[comment.Declaration.Glob], comment.Class)
	}
	want := map[string][]Class{
		"nontest/data.txt":        {NonTest},
		"guard/test.txt":          {Guard},
		"guard/helper.txt":        {Guard},
		"guard/listed.txt":        {Guard},
		"mixed/*.txt":             {Guard, Product},
		"product/test.txt":        {Product},
		"product/tabled.txt":      {Product},
		"product/shared.txt":      {Product},
		"product/main.txt":        {Product},
		"product/initializer.txt": {Product},
		"once/guard.txt":          {Guard},
		"once/product.txt":        {Product},
		"once/called.txt":         {Product},
		"once/eager.txt":          {Product},
		"named/whole.txt":         {Product},
		"named/part.txt":          {Product},
		"named/mention.txt":       {Guard},
		"unknown/unreached.txt":   {Unknown},
		"unknown/between.txt":     {Unknown},
		"broken/guard.txt":        {Unknown},
	}
	for glob, classes := range want {
		if !slices.Equal(got[glob], classes) {
			test.Errorf("%s's comments are %v, want %v", glob, got[glob], classes)
		}
	}
	if len(got) != len(want) {
		test.Errorf("the comments declare %d globs, want %d: %v", len(got), len(want), got)
	}
}

// A reads line gets a guard-only line only when every comment that declares it is a Guard: mixed/*.txt, which a
// product test declares too, gets none, and neither does a comment in non-test code, one the AST can't place or one in
// a package a file of which doesn't parse. Mutant: non-test code read as a Guard writes nontest/data.txt's mark.
func TestAGuardOnlyLineMarksALineOnlyGuardTestsDeclare(test *testing.T) {
	test.Parallel()
	root, paths := classFixture(test)
	lines, linesError := linesOf(root, paths, nil)
	if linesError != nil {
		test.Fatal(linesError)
	}
	var marked []string
	for _, line := range lines {
		if line.GuardOnly {
			marked = append(marked, line.GuardOnlyString())
		}
	}
	want := []string{
		"guard-only reader guard/helper.txt",
		"guard-only reader guard/listed.txt",
		"guard-only reader guard/test.txt",
		"guard-only reader named/mention.txt",
		"guard-only reader once/guard.txt",
	}
	if !slices.Equal(marked, want) {
		test.Errorf("guard-only lines:\n%s\nwant:\n%s", strings.Join(marked, "\n"), strings.Join(want, "\n"))
	}
}

// Render writes each guard-only line after every reads line, in the lines' order and with the mode's word, and drops
// the guard-only lines the file held, as it drops its reads lines. Mutant: guard-only lines left unwritten.
func TestRenderWritesEachGuardOnlyLineAfterTheReadsLinesInPlaceOfTheOldOnes(test *testing.T) {
	test.Parallel()
	existing := "# The reads lines are generated.\nreads old a.txt\nguard-only old a.txt\nmode guard-reads\n"
	lines := []Line{
		{Package: "new", Declaration: reads_comment.Declaration{Mode: reads_comment.Contents, Glob: "c.txt"}},
		{
			Package:     "new",
			Declaration: reads_comment.Declaration{Mode: reads_comment.Paths, Glob: "d/*"},
			GuardOnly:   true,
		},
		{
			Package:     "new",
			Declaration: reads_comment.Declaration{Mode: reads_comment.Generated, Glob: "e.json"},
			GuardOnly:   true,
		},
	}
	want := "# The reads lines are generated.\nmode guard-reads\n" +
		"reads new c.txt\nreads new d/* paths\nreads new e.json generated\n" +
		"guard-only new d/* paths\nguard-only new e.json generated\n"
	if rendered := string(Render([]byte(existing), lines)); rendered != want {
		test.Errorf("rendered:\n%s\nwant:\n%s", rendered, want)
	}
	for _, line := range []string{"guard-only a b", "  guard-only\ta b paths"} {
		if !IsGuardOnlyLine(line) || IsReadsLine(line) {
			test.Errorf("%q isn't read as a guard-only line alone", line)
		}
	}
	for _, line := range []string{"reads a b", "# guard-only a b", "guard-onlyx a b", ""} {
		if IsGuardOnlyLine(line) {
			test.Errorf("%q is read as a guard-only line", line)
		}
	}
}
