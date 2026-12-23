package build_sites

import (
	"fmt"
	"go/ast"
	"go/token"
	"reflect"
	"strconv"
)

// A walkGroup is one package clause's files in a directory: its functions, constants and variables are one namespace.
type walkGroup struct {
	importPath string
	fileSet    *token.FileSet
	imported   map[string]*Reading
	files      []walkFile
	functions  map[string][]*ast.FuncDecl // plain functions by name, every definition of one
	constants  map[string]walkConstant
	variables  map[string]bool
	// definitions is how many times the package's files define each name, as anything but a method. Two files under two
	// build constraints can each define one, and which a build compiles is the build's to say.
	definitions map[string]int
	// ownFiles are the struct types the package declares with a field of their own named Files, but not one shaped as
	// build_cache.Inputs: a value declared as one is no product's inputs.
	ownFiles map[string]bool
	// reachesInputs says the package imports build_cache, or a package that does, however far, so its code can hold a
	// product's inputs whether or not the file at hand names their type.
	reachesInputs  bool
	scopes         []*walkScope
	wrappers       map[string]Wrapper
	built          map[string]bool
	builtVariables map[string]bool
	sites          []Site
	// variableAssignments are every assignment to a package-level variable, by its name, each read in the scope it sits
	// in.
	variableAssignments map[string][]walkVariableAssignment
	// addressTaken are package-level variables some code takes the address of, which can be written through it.
	addressTaken map[string]bool
	// changed is, for a package-level variable some code does more than read (readsList), the first place it does.
	changed map[string]string
	// variableLists and functionLists memoize variableList and functionList, by name.
	variableLists map[string]walkList
	functionLists map[string]walkList
}

// walk reads the group: its declarations, then which functions return a built path, then its sites and wrappers to a
// fixpoint, since a function becomes a wrapper when it calls one with its own parameter.
func (group *walkGroup) walk() error {
	group.variableAssignments = map[string][]walkVariableAssignment{}
	group.definitions = map[string]int{}
	group.ownFiles = map[string]bool{}
	group.addressTaken = map[string]bool{}
	group.changed = map[string]string{}
	group.variableLists = map[string]walkList{}
	group.functionLists = map[string]walkList{}
	for _, held := range group.files {
		for _, declaration := range held.file.Decls {
			switch typed := declaration.(type) {
			case *ast.FuncDecl:
				if typed.Recv == nil {
					group.definitions[typed.Name.Name]++
					group.functions[typed.Name.Name] = append(group.functions[typed.Name.Name], typed)
				}
			case *ast.GenDecl:
				group.declare(typed, held)
			}
		}
	}
	group.reachesInputs = group.reaches()
	for _, held := range group.files {
		packageScope := newWalkScope(group, held, nil)
		packageScope.dotImported()
		for _, declaration := range held.file.Decls {
			if typed, ok := declaration.(*ast.GenDecl); ok && (typed.Tok == token.VAR || typed.Tok == token.TYPE) {
				packageScope.collect(typed)
				for _, spec := range typed.Specs {
					valueSpec, isValueSpec := spec.(*ast.ValueSpec)
					if !isValueSpec {
						continue
					}
					group.initialized(packageScope, valueSpec)
				}
			}
		}
		packageScope.settle()
		group.scopes = append(group.scopes, packageScope)
		for _, declaration := range held.file.Decls {
			if typed, ok := declaration.(*ast.FuncDecl); ok && typed.Body != nil {
				scope := newWalkScope(group, held, typed)
				scope.constrained(typed.Type.TypeParams)
				scope.collect(typed.Body)
				scope.settle()
				group.scopes = append(group.scopes, scope)
			}
		}
	}
	group.markBuilt()
	// A wrapper found in one round can make its callers wrappers in the next. Each round reads every call afresh
	// against the last round's wrappers, so the rounds settle once no function's wrapping changes.
	limit := len(group.scopes) + 3
	for round := 0; ; round++ {
		wrappers := map[string]Wrapper{}
		sites := []Site{}
		for _, scope := range group.scopes {
			for _, call := range scope.calls {
				site, parameters, found := scope.site(call)
				if !found {
					continue
				}
				if len(parameters) > 0 {
					if _, taken := wrappers[scope.function]; !taken {
						wrappers[scope.function] = Wrapper{Site: site, Parameters: parameters}
						continue
					}
					// A wrapper holds one site. A second whose roles its parameters feed is said where it sits, keyed
					// wide for every unit whose closure holds this package.
					site.Unknown = joinUnknown(site.Unknown, "its function already wraps another site")
				}
				sites = append(sites, site)
			}
			for _, record := range scope.inputs {
				if site, found := scope.inputsSite(record); found {
					sites = append(sites, site)
				}
			}
		}
		if reflect.DeepEqual(wrappers, group.wrappers) {
			group.sites = sites
			return nil
		}
		if round >= limit {
			return fmt.Errorf("walking %s: its wrappers didn't settle after %d rounds", group.importPath, round)
		}
		group.wrappers = wrappers
	}
}

// declare notes a package-level declaration's constants and variables, and counts every name it defines.
func (group *walkGroup) declare(declaration *ast.GenDecl, held walkFile) {
	for _, spec := range declaration.Specs {
		if typeSpec, isTypeSpec := spec.(*ast.TypeSpec); isTypeSpec {
			group.definitions[typeSpec.Name.Name]++
			if structure, isStruct := typeSpec.Type.(*ast.StructType); isStruct && ownFiles(structure) {
				group.ownFiles[typeSpec.Name.Name] = true
			}
		}
		valueSpec, isValueSpec := spec.(*ast.ValueSpec)
		if !isValueSpec {
			continue
		}
		for index, name := range valueSpec.Names {
			if name.Name == "_" {
				continue
			}
			group.definitions[name.Name]++
			if declaration.Tok == token.VAR {
				group.variables[name.Name] = true
				continue
			}
			constant := walkConstant{scope: newWalkScope(group, held, nil)}
			if index < len(valueSpec.Values) {
				constant.value = valueSpec.Values[index]
			}
			group.constants[name.Name] = constant
		}
	}
}

// reaches says a file of the group imports build_cache, or a package whose reading reaches it.
func (group *walkGroup) reaches() bool {
	for _, held := range group.files {
		for _, spec := range held.file.Imports {
			importPath, unquoteError := strconv.Unquote(spec.Path.Value)
			if unquoteError != nil {
				continue
			}
			imported := group.imported[importPath]
			if importPath == BuildCacheImport || imported != nil && imported.ReachesInputs {
				return true
			}
		}
	}
	return false
}

// initialized notes a package-level variable's initializer as one of its assignments.
func (group *walkGroup) initialized(scope *walkScope, spec *ast.ValueSpec) {
	for index, name := range spec.Names {
		switch {
		case len(spec.Values) == len(spec.Names):
			group.variableAssignments[name.Name] = append(
				group.variableAssignments[name.Name],
				walkVariableAssignment{scope: scope, value: spec.Values[index], result: -1},
			)
		case len(spec.Values) == 1:
			group.variableAssignments[name.Name] = append(
				group.variableAssignments[name.Name],
				walkVariableAssignment{scope: scope, value: spec.Values[0], result: index},
			)
		}
	}
}

// markBuilt finds the plain functions every return of which is a built path, and the package-level variables only
// ever assigned one, to a fixpoint: a function returning another's built path is built once that one is.
func (group *walkGroup) markBuilt() {
	for changed := true; changed; {
		changed = false
		for _, scope := range group.scopes {
			if scope.declaration == nil || scope.method || group.built[scope.function] || !scope.returnsBuilt() {
				continue
			}
			every := true
			for _, declaration := range group.functions[scope.function] {
				every = every && declaration.Body != nil
			}
			if every && group.everyDefinitionBuilt(scope.function) {
				group.built[scope.function] = true
				changed = true
			}
		}
		for name, assignments := range group.variableAssignments {
			if group.builtVariables[name] || group.addressTaken[name] || !group.variables[name] ||
				len(assignments) == 0 {
				continue
			}
			every := true
			for _, assignment := range assignments {
				if assignment.value == nil {
					every = false
					break
				}
				var value walkValue
				if assignment.result >= 0 {
					value = assignment.scope.callResult(assignment.value, assignment.result, assignment.place, 0)
				} else {
					value = assignment.scope.value(assignment.value, assignment.place, 0)
				}
				every = every && value.Built
			}
			if every {
				group.builtVariables[name] = true
				changed = true
			}
		}
	}
}

// everyDefinitionBuilt says whether every definition of a function name, one a file under each build constraint,
// returns a built path.
func (group *walkGroup) everyDefinitionBuilt(name string) bool {
	for _, scope := range group.scopes {
		if scope.declaration != nil && !scope.method && scope.function == name && !scope.returnsBuilt() {
			return false
		}
	}
	return true
}
