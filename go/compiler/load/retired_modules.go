package load

import (
	"fmt"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
)

// retiredModules are the host modules the adamic: namespace replaced (Adamic on #za5680j): the
// 'adamic' barrel, which held every host function, and its two siblings. None is an alias for its
// successor, since backwards compatibility is a cost, so the checker finds no module of the name:
// TS2307 for an import, and TS2882 for a side-effect import. Each sibling maps to its one successor.
// The barrel's names each have their own, so it maps to none.
var retiredModules = map[string]string{
	"adamic":         "",
	"adamic/workers": WorkersModule,
	"adamic/http":    HttpModule,
}

// fileMembers are the barrel's functions that are now members of File, by the name each had.
var fileMembers = map[string]string{
	"readTextFile":   "readText",
	"readBinaryFile": "readBytes",
	"writeTextFile":  "write",
}

// renamedFunctions are the barrel's functions whose home gave them a new name, by the name each had.
var renamedFunctions = map[string]string{"utf8Length": "utf8ByteLength"}

// retiredModule is the refusal of an import from a retired host module, or "" when the diagnostic is
// another. An import that names its bindings is told each one's home, the adamic: module the prelude
// declares it in. A side-effect import, which ran nothing, is told to go. One that names nothing, a
// namespace or default import, an export * or an import() call, is told its successor, or for the
// barrel every module its names now live in. The words are Diagnostics' (#0t7w29t).
func retiredModule(diagnostic *ast.Diagnostic, program *compiler.Program) string {
	if diagnostic.Code() != 2307 && diagnostic.Code() != 2882 {
		return ""
	}
	if diagnostic.File() == nil || len(diagnostic.MessageArgs()) == 0 {
		return ""
	}
	module := strings.Trim(diagnostic.MessageArgs()[0], "'\"")
	successor, retired := retiredModules[module]
	if !retired {
		return ""
	}
	refused := fmt.Sprintf(
		"Adamic 0.1 refuses the module '%s', which the adamic: namespace replaced",
		module,
	)
	if diagnostic.Code() == 2882 {
		return refused + "; it had no effects, so remove the import"
	}
	homes, modules := hostModuleHomes(program)
	names := importedNames(diagnostic.File(), diagnostic.Pos())
	if len(names) == 0 {
		if successor != "" {
			return refused + "; import from '" + successor + "'"
		}
		return refused + ", and has no barrel; import each name from its own module: " +
			strings.Join(barrelHomes(modules), ", ")
	}
	// Each home once, in the order the import first names it, with its names in the import's order.
	order := []string{}
	byHome := map[string][]string{}
	renamed := []string{}
	for _, name := range names {
		if member, isMember := fileMembers[name]; isMember {
			renamed = append(renamed, name+" is now File."+member)
			name = "File"
		}
		if renamedTo, isRenamed := renamedFunctions[name]; isRenamed {
			renamed = append(renamed, name+" is now "+renamedTo)
			name = renamedTo
		}
		// A name no adamic: module exports is "" here, and said as such.
		home := homes[name]
		if _, seen := byHome[home]; !seen {
			order = append(order, home)
		}
		if !slices.Contains(byHome[home], name) {
			byHome[home] = append(byHome[home], name)
		}
	}
	clauses := make([]string, 0, len(order))
	for _, home := range order {
		names := strings.Join(byHome[home], ", ")
		if home == "" {
			clauses = append(clauses, names+", which no adamic: module declares")
			continue
		}
		clauses = append(clauses, names+" from '"+home+"'")
	}
	refused += "; import " + strings.Join(clauses, ", and ")
	if len(renamed) > 0 {
		refused += "; " + strings.Join(renamed, ", and ")
	}
	return refused
}

// barrelHomes are the modules the barrel's names now live in, quoted: every adamic: module but the
// siblings' successors, in the prelude's order.
func barrelHomes(modules []string) []string {
	successors := map[string]bool{}
	for _, successor := range retiredModules {
		successors[successor] = true
	}
	homes := []string{}
	for _, module := range modules {
		if !successors[module] {
			homes = append(homes, "'"+module+"'")
		}
	}
	return homes
}

// importedNames are the names an import or export declaration at position brings from its module, as
// the module spells them: an alias's property name, never the local one.
func importedNames(file *ast.SourceFile, position int) []string {
	for _, statement := range file.Statements.Nodes {
		if statement.Pos() > position || statement.End() <= position {
			continue
		}
		var bindings *ast.Node
		switch statement.Kind {
		case ast.KindImportDeclaration:
			if clause := statement.AsImportDeclaration().ImportClause; clause != nil {
				bindings = clause.AsImportClause().NamedBindings
			}
		case ast.KindExportDeclaration:
			bindings = statement.AsExportDeclaration().ExportClause
		}
		if bindings == nil {
			return nil
		}
		if bindings.Kind != ast.KindNamedImports && bindings.Kind != ast.KindNamedExports {
			return nil
		}
		names := []string{}
		for _, element := range bindings.Elements() {
			names = append(names, element.PropertyNameOrName().Text())
		}
		return names
	}
	return nil
}

// hostModuleHomes is the adamic: module each host declaration is exported from, by name, and every
// adamic: module in the order the prelude declares them. Both are read from the prelude the program
// was given, so a refusal names the homes the program would find.
func hostModuleHomes(program *compiler.Program) (map[string]string, []string) {
	homes := map[string]string{}
	modules := []string{}
	for _, file := range program.GetSourceFiles() {
		if !IsPrelude(file) {
			continue
		}
		for _, statement := range file.Statements.Nodes {
			if statement.Kind != ast.KindModuleDeclaration ||
				statement.Name().Kind != ast.KindStringLiteral ||
				!strings.HasPrefix(statement.Name().Text(), "adamic:") {
				continue
			}
			module := statement.Name().Text()
			modules = append(modules, module)
			body := statement.AsModuleDeclaration().Body
			if body == nil || body.Kind != ast.KindModuleBlock {
				continue
			}
			for _, member := range body.AsModuleBlock().Statements.Nodes {
				for _, name := range declaredNames(member) {
					homes[name] = module
				}
			}
		}
	}
	return homes, modules
}

// declaredNames are the names one of a module block's statements declares: a function's or a type's own,
// and each binding of a const, as File is.
func declaredNames(member *ast.Node) []string {
	names := []string{}
	if member.Kind == ast.KindVariableStatement {
		list := member.AsVariableStatement().DeclarationList.AsVariableDeclarationList()
		for _, declaration := range list.Declarations.Nodes {
			if name := declaration.Name(); name != nil && ast.IsIdentifier(name) {
				names = append(names, name.Text())
			}
		}
		return names
	}
	if name := member.Name(); name != nil && ast.IsIdentifier(name) {
		names = append(names, name.Text())
	}
	return names
}
