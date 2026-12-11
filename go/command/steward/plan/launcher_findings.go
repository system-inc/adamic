package plan

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// launcherFindings is each reason one Go file of the declared launcher in launcher, running only runs, can't pass
// (checkLaunchers says which), each a finding on its line, read through house, with each function, variable and type
// with methods of an allowed house package the file names, by what allows it, for the dead allow-launch lines. Every
// reason is named, not only the first, so a launcher learns all of it in one round.
func launcherFindings(
	house *launchHouse,
	launcher string,
	runs []string,
	allows map[launchAllowed]map[string]uint64,
	source launchSource,
) ([]report.Finding, map[launchAllowed]map[string]bool, error) {
	references := map[launchAllowed]map[string]bool{}
	var findings []report.Finding
	refuse := func(line uint64, rule string, message string) {
		finding := report.Finding{File: new(source.path), Rule: rule, Message: message}
		if line > 0 {
			finding.Line = new(line)
		}
		findings = append(findings, finding)
	}
	// The compiler reference is read in the file's text, comments and strings among it, since a cgo preamble and a
	// go:generate line run.
	number := uint64(0)
	for line := range strings.Lines(string(source.content)) {
		number++
		if compiler_census.CompilerReference([]byte(line)) {
			refuse(number, "LauncherCompilerReference",
				"references the compiler, which a declared launcher asserts it never runs: declare its package a "+
					"compiler consumer instead")
		}
	}
	if source.parseError != nil {
		refuse(source.parseErrorLine(), "LauncherUnparsed",
			"doesn't parse as Go, so what it launches can't be read: "+source.parseError.Error())
		return findings, references, nil
	}
	// judgedImports are the imports whose members the file is held to, each a house package's directory, or "" for a
	// launch road's package.
	judgedImports := map[string]string{}
	for _, spec := range source.file.Imports {
		importPath, unquoteError := strconv.Unquote(spec.Path.Value)
		line := source.line(spec.Pos())
		if unquoteError != nil {
			refuse(line, "LauncherUnparsed", "has an import that can't be read")
			continue
		}
		if importPath == "C" {
			refuse(line, "LauncherCgo", "uses cgo, so its launches can't be read")
			continue
		}
		directory, isHouse := launchHouseDirectory(importPath)
		where := ""
		if isHouse {
			houseWhere, launchesError := house.launches(directory, nil)
			if launchesError != nil {
				return nil, nil, launchesError
			}
			if houseWhere == "" {
				continue
			}
			where = houseWhere
		} else if !isLaunchRoad(importPath) {
			continue
		}
		if spec.Name != nil && (spec.Name.Name == "." || spec.Name.Name == "_") {
			refuse(line, "LauncherHiddenImport", fmt.Sprintf(
				"imports %s as %s, so its launches can't be read: import it by its name", importPath, spec.Name.Name))
			continue
		}
		if isHouse && allows[launchAllowed{launcher: launcher, imported: directory}] == nil {
			refuse(line, "LauncherUnallowedImport", fmt.Sprintf(
				"imports %s, which launches (%s), and no allow-launch line of the base's %s names it for %s",
				directory, where, reads_lines.ExecutorsPath, launcher))
			continue
		}
		judgedImports[importPath] = directory
	}
	names, namesError := house.importNames(source)
	if namesError != nil {
		return nil, nil, namesError
	}
	selections := launchSelectionsOf(source, names)
	var walkError error
	launchInspect(source.file, func(node ast.Node, ancestors []ast.Node) {
		if walkError != nil {
			return
		}
		if written, isWritten := launchPathWrite(node); isWritten {
			refuse(source.line(written.Pos()), "LauncherPathWrite",
				"writes a Path field by hand, so what it launches can't be read")
		}
		selector, isSelector := node.(*ast.SelectorExpr)
		if !isSelector {
			return
		}
		importPath, isImported := selections.imported(selector)
		if !isImported {
			return
		}
		member, line := selector.Sel.Name, source.line(selector.Pos())
		named := source.text(selector)
		if importPath == "os/exec" && member == "Cmd" && !launchPointerOutsideLiteral(selector, ancestors) {
			refuse(line, "LauncherHandBuiltCommand", "names "+named+" other than as a pointer another call made, "+
				"so its Path can't be read: take the *exec.Cmd a launch road makes")
		}
		directory, isJudged := judgedImports[importPath]
		if !isJudged {
			return
		}
		if directory != "" {
			isDeclared, reaches, declaredError := house.declared(directory, member)
			if declaredError != nil {
				walkError = declaredError
				return
			}
			allowed := launchAllowed{launcher: launcher, imported: directory}
			switch {
			case !isDeclared:
				refuse(line, "LauncherUndeclaredMember",
					fmt.Sprintf("names %s, which %s doesn't declare, so it can't be read", named, directory))
			case reaches && allows[allowed][member] == 0:
				refuse(line, "LauncherUnallowedMember", fmt.Sprintf(
					"names %s.%s, and no allow-launch line of the base's %s names it for %s: land one, naming the "+
						"trace job of its run, before this change", directory, member, reads_lines.ExecutorsPath,
					launcher))
			case reaches:
				if references[allowed] == nil {
					references[allowed] = map[string]bool{}
				}
				references[allowed][member] = true
			}
			return
		}
		if slices.Contains(rawSystemCalls[importPath], member) {
			refuse(line, "LauncherRawSystemCall", "makes a raw system call, "+named+", so its launches can't be read")
			return
		}
		argument, launches := launchArguments[importPath][member]
		launched, fixed := launchFixed[importPath][member]
		if !launches && !fixed {
			return
		}
		call, isCalled := launchCallOf(selector, ancestors)
		if !isCalled {
			refuse(line, "LauncherUncalled", "names "+named+" without calling it, so what it launches can't be read")
			return
		}
		if !fixed {
			if len(call.Args) < argument || call.Ellipsis.IsValid() && len(call.Args) <= argument {
				refuse(line, "LauncherUnreadArguments", "launches by "+named+
					" with arguments it can't read: hand the executable as its own argument")
				return
			}
			executable := call.Args[argument-1]
			value, isConstant := selections.constantString(executable)
			if !isConstant {
				refuse(line, "LauncherComputedExecutable", fmt.Sprintf(
					"launches a computed executable, %s(%s): name a constant string its declaration's runs list",
					named, source.text(executable)))
				return
			}
			launched = value
		}
		// By its exact name, never its base name: /tmp/built/git or ./node is no git or node the runs name.
		if !slices.Contains(runs, launched) {
			refuse(line, "LauncherUndeclaredExecutable", fmt.Sprintf(
				"launches %s, which the runs of %s's declaration in %s don't name", launched, launcher,
				compiler_census.DeclarationsPath))
		}
	})
	if walkError != nil {
		return nil, nil, walkError
	}
	return findings, references, nil
}

// launchInspect walks root as ast.Inspect does, handing visit each node with its ancestors, the root first.
func launchInspect(root ast.Node, visit func(node ast.Node, ancestors []ast.Node)) {
	var ancestors []ast.Node
	ast.Inspect(root, func(node ast.Node) bool {
		if node == nil {
			ancestors = ancestors[:len(ancestors)-1]
			return true
		}
		visit(node, ancestors)
		ancestors = append(ancestors, node)
		return true
	})
}

// launchPathWrite is the Path field node writes by hand, and false when it writes none: a Path as an assignment's
// target in any form, a range clause's among them, incremented or decremented, or its address taken, whatever it's
// a field of, since a sibling's write reaches a Cmd this file made.
func launchPathWrite(node ast.Node) (ast.Expr, bool) {
	var targets []ast.Expr
	switch typed := node.(type) {
	case *ast.AssignStmt:
		targets = typed.Lhs
	case *ast.IncDecStmt:
		targets = []ast.Expr{typed.X}
	case *ast.RangeStmt:
		if typed.Tok == token.ASSIGN {
			targets = []ast.Expr{typed.Key, typed.Value}
		}
	case *ast.UnaryExpr:
		if typed.Op == token.AND {
			targets = []ast.Expr{typed.X}
		}
	}
	for _, target := range targets {
		if selector, isSelector := ast.Unparen(target).(*ast.SelectorExpr); isSelector && selector.Sel.Name == "Path" {
			return selector, true
		}
	}
	return nil, false
}

// launchPointerOutsideLiteral says selector, os/exec's Cmd, is named only as a pointer another call made: directly
// under a pointer type, as a parameter's, a result's, a variable's or a field's type, or a type assertion's, and in no
// composite literal's type, since a literal of []*exec.Cmd or map[K]*exec.Cmd builds each Cmd its elements elide.
func launchPointerOutsideLiteral(selector *ast.SelectorExpr, ancestors []ast.Node) bool {
	if len(ancestors) == 0 {
		return false
	}
	if pointer, isPointer := ancestors[len(ancestors)-1].(*ast.StarExpr); !isPointer || pointer.X != selector {
		return false
	}
	var child ast.Node = selector
	for index := len(ancestors) - 1; index >= 0; index-- {
		if literal, isLiteral := ancestors[index].(*ast.CompositeLit); isLiteral && literal.Type == child {
			return false
		}
		child = ancestors[index]
	}
	return true
}

// launchCallOf is the call that calls selector, through any parentheses, and false when selector isn't called.
func launchCallOf(selector *ast.SelectorExpr, ancestors []ast.Node) (*ast.CallExpr, bool) {
	var child ast.Node = selector
	for index := len(ancestors) - 1; index >= 0; index-- {
		switch typed := ancestors[index].(type) {
		case *ast.ParenExpr:
			child = typed
			continue
		case *ast.CallExpr:
			return typed, typed.Fun == child
		}
		return nil, false
	}
	return nil, false
}
