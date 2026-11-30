package load

import (
	"fmt"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
)

// retiredModules are the host modules the adamic: namespace replaced (Adamic on #za5680j): the 'adamic' barrel, which
// held every host function, and its two siblings. None is an alias for its successor, since backwards compatibility
// is a cost, so the checker finds no module of the name and says TS2307. Each maps to what an import that names no
// binding is told to read instead.
var retiredModules = map[string]string{
	"adamic":         "the adamic: module of each name it imports",
	"adamic/workers": "'adamic:workers/Kv'",
	"adamic/http":    "'adamic:http/Http'",
}

// retiredModule is the refusal of an import from a retired host module, naming each imported binding's home, the
// adamic: module the prelude declares it in, or "" when the diagnostic is another. The words are a draft for
// Diagnostics (#0t7w29t).
func retiredModule(diagnostic *ast.Diagnostic, program *compiler.Program) string {
	if diagnostic.Code() != 2307 || diagnostic.File() == nil || len(diagnostic.MessageArgs()) == 0 {
		return ""
	}
	module := strings.Trim(diagnostic.MessageArgs()[0], "'\"")
	successor, retired := retiredModules[module]
	if !retired {
		return ""
	}
	names := importedNames(diagnostic.File(), diagnostic.Pos())
	if len(names) == 0 {
		return fmt.Sprintf("Adamic refuses the module '%s', which the adamic: namespace replaced; import from %s", module, successor)
	}
	homes := hostModuleHomes(program)
	// Each home once, in the order the import first names it, with its names in the import's order.
	order := []string{}
	byHome := map[string][]string{}
	for _, name := range names {
		// A name no adamic: module exports is "" here, and said as such.
		home := homes[name]
		if _, seen := byHome[home]; !seen {
			order = append(order, home)
		}
		byHome[home] = append(byHome[home], name)
	}
	clauses := make([]string, 0, len(order))
	for _, home := range order {
		if home == "" {
			clauses = append(clauses, strings.Join(byHome[home], ", ")+", which no adamic: module declares")
			continue
		}
		clauses = append(clauses, strings.Join(byHome[home], ", ")+" from '"+home+"'")
	}
	return fmt.Sprintf("Adamic refuses the module '%s', which the adamic: namespace replaced; import %s", module, strings.Join(clauses, ", and "))
}

// importedNames are the names an import or export declaration at position brings from its module, as the module
// spells them: an alias's property name, never the local one.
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
		if bindings == nil || (bindings.Kind != ast.KindNamedImports && bindings.Kind != ast.KindNamedExports) {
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

// hostModuleHomes is the adamic: module each host declaration is exported from, by name, read from the prelude the
// program was given, so the refusal names the home the program would find.
func hostModuleHomes(program *compiler.Program) map[string]string {
	homes := map[string]string{}
	for _, file := range program.GetSourceFiles() {
		if !IsPrelude(file) {
			continue
		}
		for _, statement := range file.Statements.Nodes {
			if statement.Kind != ast.KindModuleDeclaration || statement.Name().Kind != ast.KindStringLiteral || !strings.HasPrefix(statement.Name().Text(), "adamic:") {
				continue
			}
			body := statement.AsModuleDeclaration().Body
			if body == nil || body.Kind != ast.KindModuleBlock {
				continue
			}
			for _, member := range body.AsModuleBlock().Statements.Nodes {
				if name := member.Name(); name != nil && ast.IsIdentifier(name) {
					homes[name.Text()] = statement.Name().Text()
				}
			}
		}
	}
	return homes
}
