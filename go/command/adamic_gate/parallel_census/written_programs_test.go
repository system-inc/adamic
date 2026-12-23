package parallel_census

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// programWriteReason begins the comment a write says why with, on its own line or the one above, when it can't go
// through child_guard.WriteProgram.
const programWriteReason = "// Not WriteProgram: "

// Every program a test writes is written by child_guard.WriteProgram, or says why not. A test that writes one another
// way can find it busy when it runs it, once some other test of its package has started a child during the write, and
// only on a busy machine (#2gkbw83, J-p5gsnyw). A program is known by what is done to it, never by a list: a file
// written with a mode that lets it run, or written and then given one, whether or not anything here runs it.
//
// What it can't see: a program written by a helper that isn't in a _test.go, since only those are read, and one made
// runnable in another function than wrote it. Mutant: one write moved back to os.WriteFile, red here.
func TestEveryProgramATestWritesHoldsTheForkLock(test *testing.T) {
	test.Parallel()
	// Reads: *_test.go
	root := parallelCheckRoot(test)
	programs := 0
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
		for _, write := range programWrites(file, positions, lines) {
			test.Errorf("%s:%d: %s; write it with child_guard.WriteProgram, or say why not in a comment beginning %q",
				rel, write.line, write.what, programWriteReason)
		}
	})
	if walkError != nil {
		test.Fatal(walkError)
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
