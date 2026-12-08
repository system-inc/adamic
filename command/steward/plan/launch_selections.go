package plan

import (
	"go/ast"
	"go/constant"
	"go/types"
)

// launchSelections is one file as go/types resolved it (launchSource.typeChecked): which import each package-qualified
// name reaches, and the constant value of each expression the file alone decides.
type launchSelections struct {
	source launchSource
	info   *types.Info
}

// launchSelectionsOf is source's file resolved with names, each import's name.
func launchSelectionsOf(source launchSource, names launchImporter) *launchSelections {
	return &launchSelections{source: source, info: source.typeChecked(names)}
}

// imported is the import path selector's package name reaches, and false when selector isn't a package's member: a
// field or method of a value, a local variable that shadows an import's name among them.
func (selections *launchSelections) imported(selector *ast.SelectorExpr) (string, bool) {
	name, isIdentifier := selector.X.(*ast.Ident)
	if !isIdentifier {
		return "", false
	}
	packageName, isPackage := selections.info.Uses[name].(*types.PkgName)
	if !isPackage {
		return "", false
	}
	return packageName.Imported().Path(), true
}

// launchMember is the first member of importPath the file names that launches or makes a raw system call, and false
// when it names none.
func (selections *launchSelections) launchMember(importPath string) (string, bool) {
	member := ""
	ast.Inspect(selections.source.file, func(node ast.Node) bool {
		selector, isSelector := node.(*ast.SelectorExpr)
		if member != "" || !isSelector {
			return member == ""
		}
		if imported, isImported := selections.imported(selector); isImported && imported == importPath &&
			isLaunchMember(importPath, selector.Sel.Name) {
			member = selector.Sel.Name
		}
		return true
	})
	return member, member != ""
}

// constantString is expression's value when the file alone decides it is a constant string, a literal or a constant
// the file declares, and false otherwise.
func (selections *launchSelections) constantString(expression ast.Expr) (string, bool) {
	value := selections.info.Types[expression].Value
	if value == nil || value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(value), true
}
