package load

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
)

// Program is a loaded Adamic program that the checker accepted.
type Program struct {
	// tsgo opts this compilation into the external native checker library.
	tsgo bool

	compiler *compiler.Program
	fs       *sourceFileSystem

	// files is the program's own source, in the order Load was given it: no prelude, no lib.
	files []*ast.SourceFile
}

// Files is the program's own source files, in the order Load was given them: no prelude, no lib.
func (program *Program) Files() []*ast.SourceFile {
	return program.files
}

// SourceFiles is every source file the program holds but the prelude and the bundled library: its roots,
// every module they import, and every file they only import types from, declaration files among them, which
// Files and moduleOrder's runnable modules both leave out. A walk that must see every type the program
// declares reads it (#b5w3ycg head 2's kind carriers, Lower's must).
func (program *Program) SourceFiles() []*ast.SourceFile {
	files := []*ast.SourceFile{}
	for _, sourceFile := range program.compiler.GetSourceFiles() {
		if !IsPrelude(sourceFile) && !IsLibrary(sourceFile) {
			files = append(files, sourceFile)
		}
	}
	return files
}

// AppleFiles is the program's binding files for Apple's frameworks: the apple/ modules it loaded.
func (program *Program) AppleFiles() []*ast.SourceFile {
	files := []*ast.SourceFile{}
	for _, sourceFile := range program.compiler.GetSourceFiles() {
		if IsApple(sourceFile) {
			files = append(files, sourceFile)
		}
	}
	return files
}

// Checker returns the checker that owns a file, and the function that releases it.
func (program *Program) Checker(callerContext context.Context, sourceFile *ast.SourceFile) (*checker.Checker, func()) {
	return program.compiler.GetTypeCheckerForFile(callerContext, sourceFile)
}

// FileName is a source file's name as written: a .a file is named .a, never by the .a.ts the checker
// knows it as.
func (program *Program) FileName(sourceFile *ast.SourceFile) string {
	return program.fs.displayName(sourceFile.FileName())
}

// Where is a node's position as people write it: file:line:column, the file named as written.
func (program *Program) Where(node *ast.Node) string {
	sourceFile := ast.GetSourceFileOfNode(node)
	line, column := program.lineAndColumn(sourceFile, scanner.GetTokenPosOfNode(node, sourceFile, false))
	return fmt.Sprintf("%s:%d:%d", program.fs.displayName(sourceFile.FileName()), line, column)
}

// Line is the one-based line where a node's first token starts.
func (program *Program) Line(node *ast.Node) int {
	file := ast.GetSourceFileOfNode(node)
	line, _ := program.lineAndColumn(file, scanner.GetTokenPosOfNode(node, file, false))
	return line
}

// diagnostics is everything the checker says about the program, formatted, in a stable order.
//
// Syntax first, and only syntax when there is any: a file that doesn't parse produces cascades from
// the later phases that bury the real error.
func (program *Program) diagnostics(callerContext context.Context) []string {
	all := program.compiler.GetSyntacticDiagnostics(callerContext, nil)
	if len(all) == 0 {
		all = append(all, program.compiler.GetConfigFileParsingDiagnostics()...)
		all = append(all, program.compiler.GetProgramDiagnostics()...)
		all = append(all, program.compiler.GetGlobalDiagnostics(callerContext)...)
		all = append(all, program.compiler.GetBindDiagnostics(callerContext, nil)...)
		all = append(all, program.compiler.GetSemanticDiagnostics(callerContext, nil)...)
	}
	formatted := make([]string, 0, len(all))
	for _, diagnostic := range all {
		formatted = append(formatted, program.formatDiagnostic(diagnostic))
	}
	sort.Strings(formatted)
	return formatted
}

// formatDiagnostic writes one diagnostic as file:line:column: error TS<code>: message, with the
// checker's elaboration indented beneath it.
func (program *Program) formatDiagnostic(diagnostic *ast.Diagnostic) string {
	var builder strings.Builder
	if diagnostic.File() != nil {
		line, column := program.lineAndColumn(diagnostic.File(), diagnostic.Pos())
		fmt.Fprintf(&builder, "%s:%d:%d: ", program.fs.displayName(diagnostic.File().FileName()), line, column)
	}
	message := starCollision(diagnostic)
	if message == "" {
		message = retiredModule(diagnostic, program.compiler)
	}
	if message == "" {
		message = diagnostic.Localize(english)
	}
	fmt.Fprintf(&builder, "error TS%d: %s", diagnostic.Code(), message)
	writeChain(&builder, diagnostic.MessageChain(), 1)
	return builder.String()
}

// lineAndColumn is a position as people count it: lines from 1, and columns from 1 in UTF-16 code
// units, the way tsc and every editor report them.
func (program *Program) lineAndColumn(sourceFile *ast.SourceFile, position int) (int, int) {
	lineStarts := scanner.GetECMALineStarts(sourceFile)
	line := sort.Search(len(lineStarts), func(index int) bool { return int(lineStarts[index]) > position }) - 1
	line = max(line, 0)
	prefix := sourceFile.Text()[int(lineStarts[line]):position]
	return line + 1, len(utf16.Encode([]rune(prefix))) + 1
}

// CompilerProgram exposes the checked program to public checker and lint adapters.
func (program *Program) CompilerProgram() *compiler.Program { return program.compiler }

// RelationOverflow is the first TS2859 the checker holds, formatted as diagnostics formats one, or ""
// when it holds none (#apyq5ve).
//
// A relation query that spends its step budget answers "not related", the checker caches that pair
// as failed by overflow, and it reports TS2859 once: globally when nothing was being checked, as
// after load, or on the file of the node a type query set it checking. Lowering reads a relation's
// answer as a fact, and sometimes as permission, so a program whose checker holds one is never
// lowered. This asks whether the checker holds any, never whether one was added during a lowering,
// because a cached overflow answers false again with no new diagnostic.
//
// It reads the checker's whole collection, global and attached to any file, so a TS2859 the checker
// pinned to a node in the prelude or a lib file is read too (Compiler's question 1). Asking the
// checker file by file would check any lib file load skipped. The collection is unexported, so it's
// read the way class_generic_calls.go reads a signature's mapper: by name, with its existence checked.
// A checker whose collection can't be read is reported as an overflow, which fails closed.
func (program *Program) RelationOverflow(typeChecker *checker.Checker) string {
	field := reflect.ValueOf(typeChecker).Elem().FieldByName("diagnostics")
	if !field.IsValid() || field.Type() != reflect.TypeOf(ast.DiagnosticsCollection{}) {
		return "the checker's diagnostics collection isn't readable, so an overflowed relation can't be ruled out"
	}
	// Unsafe: field is the checker's own diagnostics field, held just above to be an ast.DiagnosticsCollection by its
	// type, and addressable since it is reached through the checker's pointer, so the pointer is to a live value of
	// that type, read here and never kept.
	all := (*ast.DiagnosticsCollection)(field.Addr().UnsafePointer()).GetDiagnostics()
	if RelationOverflowMarked(typeChecker) {
		// addDiagnostic drops a diagnostic made while TypeToString is at its deepest nesting
		// (checker.go:14261), and node building runs relations, so a dropped TS2859 is read from the
		// relation caches' marks instead (Compiler's condition (b) on #apyq5ve).
		for _, diagnostic := range all {
			if diagnostic.Code() == relationOverflowCode {
				return program.formatDiagnostic(diagnostic)
			}
		}
		return "a type relation the checker marked as overflowed, whose diagnostic it dropped"
	}
	var overflows []string
	for _, diagnostic := range all {
		if diagnostic.Code() == relationOverflowCode {
			overflows = append(overflows, program.formatDiagnostic(diagnostic))
		}
	}
	if len(overflows) == 0 {
		return ""
	}
	sort.Strings(overflows)
	return overflows[0]
}
