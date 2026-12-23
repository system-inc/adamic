package parallel_census

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// programWriteReason begins the comment a write says why with, on its own line or the one above, when it can't go
// through child_guard.WriteProgram.
const programWriteReason = "// Not WriteProgram: "

// cantChangeYet is why each file it names keeps the programs it writes another way, by its path: a file no change can
// touch, so its writes can't say why themselves.
var cantChangeYet = map[string]string{
	"go/internal/apple/generate/platform_test.go": "a change under go/internal/apple is merged only with a record " +
		"made on a Mac, which a pull request can't bring before #4vs808e",
}

// Every program a test writes is written by child_guard.WriteProgram, or says why not. A test that writes one another
// way can find it busy when it runs it, once some other test of its package has started a child during the write, and
// only on a busy machine (#2gkbw83, J-p5gsnyw). A program is known by what is done to it, never by a list: a file
// written with a mode that lets it run, or written and then given one, whether or not anything here runs it.
//
// What it can't see: a program written by a helper that isn't in a _test.go, since only those are read, one made
// runnable in another function than wrote it, and one made runnable by a path it wasn't written by, as the name of a
// file os.CreateTemp opened. Mutants: one write moved back to os.WriteFile, red here; an excuse in cantChangeYet kept
// once its file needs none, red in TestAFileThatCantChangeIsExcusedOnlyWhileItNeedsIt.
func TestEveryProgramATestWritesHoldsTheForkLock(test *testing.T) {
	test.Parallel()
	// Reads: *_test.go
	root := parallelCheckRoot(test)
	programs := 0
	found := map[string][]programWrite{}
	walkError := parallelCheckEachFile(root, func(
		rel string,
		file *ast.File,
		positions *token.FileSet,
		lines []string,
	) {
		if strings.HasPrefix(rel, "go/tests/helpers/child_guard/") {
			return
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if call, isCall := node.(*ast.CallExpr); isCall && calledName(call) == "child_guard.WriteProgram" {
				programs++
			}
			return true
		})
		if writes := programWrites(file, positions, lines); len(writes) > 0 {
			found[rel] = writes
		}
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	for _, finding := range programWriteFindings(found, cantChangeYet) {
		test.Error(finding)
	}
	// A walk that finds no program at all isn't reading the tests.
	if programs == 0 {
		test.Fatal("no test writes a program with child_guard.WriteProgram, so this check read nothing")
	}
	test.Logf("%d writes of a program go through child_guard.WriteProgram", programs)
}

type programWrite struct {
	line int
	what string
}

// programWriteFindings is what is wrong with found, each file's writes by its path: every write of a file that excused
// doesn't name, and every file excused that needs no excuse.
func programWriteFindings(found map[string][]programWrite, excused map[string]string) []string {
	var findings []string
	for _, file := range slices.Sorted(maps.Keys(found)) {
		if excused[file] != "" {
			continue
		}
		for _, write := range found[file] {
			findings = append(findings, fmt.Sprintf(
				"%s:%d: %s; write it with child_guard.WriteProgram, or say why not in a comment beginning %q",
				file,
				write.line,
				write.what,
				programWriteReason,
			))
		}
	}
	for _, file := range slices.Sorted(maps.Keys(excused)) {
		if len(found[file]) == 0 {
			findings = append(findings, fmt.Sprintf(
				"%s is in cantChangeYet and writes no program another way: take it off the list",
				file,
			))
		}
	}
	return findings
}

// programWrites is each place in file that writes a program another way than child_guard.WriteProgram and doesn't say
// why.
func programWrites(file *ast.File, positions *token.FileSet, lines []string) []programWrite {
	var writes []programWrite
	for _, declaration := range file.Decls {
		function, isFunction := declaration.(*ast.FuncDecl)
		if !isFunction || function.Body == nil {
			continue
		}
		// written names each path the function has written so far, by its last element or its variable.
		written := map[string]bool{}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			call, isCall := node.(*ast.CallExpr)
			if !isCall {
				return true
			}
			what := ""
			switch name := calledName(call); {
			case name == "os.WriteFile" && len(call.Args) == 3:
				if letsRun(call.Args[2]) {
					what = "os.WriteFile writes a program"
				}
				written[pathName(call.Args[0])] = true
			case name == "os.OpenFile" && len(call.Args) == 3:
				if letsRun(call.Args[2]) {
					what = "os.OpenFile opens a program to write"
				}
				written[pathName(call.Args[0])] = true
			case name == "os.Create" && len(call.Args) == 1:
				written[pathName(call.Args[0])] = true
			case name == "os.Chmod" && len(call.Args) == 2:
				if letsRun(call.Args[1]) && written[pathName(call.Args[0])] {
					what = "os.Chmod makes a program of a file written before it"
				}
			case strings.HasSuffix(name, ".Chmod") && len(call.Args) == 1:
				if letsRun(call.Args[0]) {
					what = "Chmod makes a program of a file open for writing"
				}
			case strings.Contains(strings.ToLower(name), "write") && len(call.Args) >= 2:
				// A helper that writes takes what it writes last, and where just before.
				written[pathName(call.Args[len(call.Args)-2])] = true
			}
			line := positions.Position(call.Pos()).Line
			if what != "" && !saysWhyNotWriteProgram(lines, line) {
				writes = append(writes, programWrite{line, what})
			}
			return true
		})
	}
	return writes
}

// calledName is what call calls, as written: a function's name, or a package's or variable's and the name after it.
func calledName(call *ast.CallExpr) string {
	switch called := call.Fun.(type) {
	case *ast.Ident:
		return called.Name
	case *ast.SelectorExpr:
		if of, isIdent := called.X.(*ast.Ident); isIdent {
			return of.Name + "." + called.Sel.Name
		}
		return "." + called.Sel.Name
	}
	return ""
}

// letsRun is whether mode lets anyone run the file. A mode that isn't written out may, so it counts as one that does.
func letsRun(mode ast.Expr) bool {
	literal, isLiteral := mode.(*ast.BasicLit)
	if !isLiteral {
		return true
	}
	bits, parseError := strconv.ParseUint(literal.Value, 0, 32)
	return parseError != nil || bits&0o111 != 0
}

// pathName is what tells a path from another within one function: its last element where that is written out, the
// variable where it isn't, and empty for anything else.
func pathName(expression ast.Expr) string {
	switch expression := expression.(type) {
	case *ast.Ident:
		return expression.Name
	case *ast.BasicLit:
		if value, unquoteError := strconv.Unquote(expression.Value); unquoteError == nil {
			return strconv.Quote(path.Base(value))
		}
	case *ast.CallExpr:
		if calledName(expression) == "filepath.Join" && len(expression.Args) > 0 {
			return pathName(expression.Args[len(expression.Args)-1])
		}
	}
	return ""
}

// saysWhyNotWriteProgram is whether the comment is on line, counted from 1, or the one above, with a reason after it.
func saysWhyNotWriteProgram(lines []string, line int) bool {
	for _, at := range []int{line, line - 1} {
		if at < 1 || at > len(lines) {
			continue
		}
		if _, reason, found := strings.Cut(lines[at-1], programWriteReason); found && strings.TrimSpace(reason) != "" {
			return true
		}
	}
	return false
}

// Each way of writing a program is seen, and a file nothing can run, a directory and a write that says why are not.
func TestAWrittenProgramIsKnownByWhatIsDoneToIt(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name, body string
		want       []int
	}{
		{"a mode that lets it run", "os.WriteFile(path, text, 0o700)", []int{3}},
		{"a mode only its group can use", "os.WriteFile(path, text, 0o610)", []int{3}},
		{"a mode nothing can run", "os.WriteFile(path, text, 0o644)", nil},
		{"a mode that isn't written out", "os.WriteFile(path, text, mode)", []int{3}},
		{"opened to write", "os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o755)", []int{3}},
		{"made runnable while it is open", "file.Chmod(0o700)", []int{3}},
		{"written, then made runnable", "os.WriteFile(path, text, 0o644)\nos.Chmod(path, 0o755)", []int{4}},
		{"created, then made runnable", "os.Create(path)\nos.Chmod(path, 0o755)", []int{4}},
		{
			"opened to write, then made runnable",
			"os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)\nos.Chmod(path, 0o755)",
			[]int{4},
		},
		{
			"written by a helper, then made runnable",
			"write(test, bin, \"tool\", text)\nos.Chmod(filepath.Join(bin, \"tool\"), 0o755)",
			[]int{4},
		},
		{"the directory it lies in", "write(test, bin, \"tool\", text)\nos.Chmod(bin, 0o755)", nil},
		{"never written here", "os.Chmod(path, 0o755)", nil},
		{"the shared helper", "child_guard.WriteProgram(path, text)", nil},
		{"one that says why", "// Not WriteProgram: nothing runs it\nos.WriteFile(path, text, 0o755)", nil},
		{"one that says nothing", "// Not WriteProgram: \nos.WriteFile(path, text, 0o755)", []int{4}},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			source := "package example\nfunc example() {\n" + testCase.body + "\n}\n"
			positions := token.NewFileSet()
			file, parseError := parser.ParseFile(positions, "example_test.go", source, parser.ParseComments)
			if parseError != nil {
				test.Fatal(parseError)
			}
			var got []int
			for _, write := range programWrites(file, positions, strings.Split(source, "\n")) {
				got = append(got, write.line)
			}
			if !slices.Equal(got, testCase.want) {
				test.Fatalf("programs written on lines %v, want %v, of\n%s", got, testCase.want, source)
			}
		})
	}
}

// A file in cantChangeYet has its writes passed over while it has any, and is named once it has none, so the list can't
// outlive its reason. Any other file's writes are named, each with its line. Mutant: an excused file that writes none
// passed over too.
func TestAFileThatCantChangeIsExcusedOnlyWhileItNeedsIt(test *testing.T) {
	test.Parallel()
	excused := map[string]string{"held_test.go": "it can't change", "done_test.go": "it can't change"}
	found := map[string][]programWrite{
		"held_test.go":  {{line: 3, what: "os.WriteFile writes a program"}},
		"other_test.go": {{line: 7, what: "os.WriteFile writes a program"}},
	}
	want := []string{
		"other_test.go:7: os.WriteFile writes a program; write it with child_guard.WriteProgram, or say why not in a " +
			"comment beginning \"// Not WriteProgram: \"",
		"done_test.go is in cantChangeYet and writes no program another way: take it off the list",
	}
	if got := programWriteFindings(found, excused); !slices.Equal(got, want) {
		test.Errorf("the findings are %q, want %q", got, want)
	}
}
