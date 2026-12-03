// Functions and declarations moved unchanged from lower.go.
package lower

import (
	"slices"
	"sort"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// moduleOrder is the order the program's modules run in, ECMAScript's: each module's imports first,
// depth-first in the order they're written, then the module itself. The prelude's 'adamic' module
// has no body to run. A module already in progress is the cycle back edge and is skipped.
//
// It's answered once per lowering and entry (moduleOrdered), its error with it: 25 callers ask, and
// plainReceiver asks once a receiver, which on a cyclic program reran proveModuleReads over the whole
// program each time (#20pb346: tsc's entry census 776 to 1,324 s, dumpTypes 5 to 106 s). The answer
// is the same each time for one program and entry: ESMModuleOrder and dynamicImportGap read only the
// program's syntax and the checker's symbols. Its side effects, cyclicModules and provenModuleReads,
// are made by the first answer and written nowhere else, so a held answer leaves them as they were.
// A different entry is answered afresh and replaces the held one.
func (l *lowering) moduleOrder(entry *ast.SourceFile) ([]*ast.SourceFile, error) {
	if held := l.moduleOrdered; held != nil && held.entry == entry {
		return slices.Clone(held.order), held.err
	}
	order, orderModulesError := l.orderModules(entry)
	l.moduleOrdered = &moduleOrdering{entry: entry, order: order, err: orderModulesError}
	return slices.Clone(order), orderModulesError
}

// moduleOrdering is moduleOrder's answer for one entry: the order, or the error that refused it.
type moduleOrdering struct {
	entry *ast.SourceFile
	order []*ast.SourceFile
	err   error
}

// orderModules computes moduleOrder's answer and makes its side effects; moduleOrder holds it.
func (l *lowering) orderModules(entry *ast.SourceFile) ([]*ast.SourceFile, error) {
	l.moduleOrders++
	order, cyclic := ESMModuleOrder(l.checker, entry)
	// Dynamic imports are not lowered. Refuse them before imported types can
	// request source identities during declaration or initializer lowering.
	for _, module := range order {
		if dynamicImportGapError := l.dynamicImportGap(module); dynamicImportGapError != nil {
			return nil, dynamicImportGapError
		}
	}
	l.cyclicModules = cyclic
	if cyclic {
		l.proveModuleReads(order)
	}
	return order, nil
}

// ESMModuleOrder is shared with the source-ledger audit (cycleledger) so it measures the
// compiler's actual scheduling proof, rather than replaying observed Node order.
func ESMModuleOrder(typeChecker *checker.Checker, entry *ast.SourceFile) ([]*ast.SourceFile, bool) {
	order := []*ast.SourceFile{}
	state := map[*ast.SourceFile]int{} // 1 while its imports are being visited, 2 once placed
	cyclic := false
	var visit func(module *ast.SourceFile)
	visit = func(module *ast.SourceFile) {
		switch state[module] {
		case 1:
			cyclic = true
			return
		case 2:
			return
		}
		state[module] = 1
		for _, statement := range module.Statements.Nodes {
			if statement.Kind != ast.KindImportDeclaration && statement.Kind != ast.KindExportDeclaration {
				continue
			}
			if !runtimeModuleStatement(statement) {
				continue
			}
			specifier := statement.ModuleSpecifier()
			if specifier == nil {
				continue
			}
			target := typeChecker.GetSymbolAtLocation(specifier)
			if target == nil || len(target.Declarations) == 0 || target.Declarations[0].Kind != ast.KindSourceFile {
				// 'adamic' is an ambient module in the prelude: nothing to run.
				continue
			}
			imported := target.Declarations[0].AsSourceFile()
			if load.IsPrelude(imported) || load.IsLibrary(imported) {
				continue
			}
			visit(imported)
		}
		state[module] = 2
		order = append(order, module)
	}
	visit(entry)
	return order, cyclic
}

// declareModule registers the module's globals and functions before anything is lowered, so a
// function can call one declared below it and read a global declared below it, as JavaScript
// allows. Every function's signature is written, from the checker, before any body is lowered, so a
// call knows what the function it calls returns wherever that function is declared, and two
// functions can call each other. Then each body is lowered.
func (l *lowering) declareModule(statements []*ast.Node) error {
	statements = namespaceDeclarations(statements)
	declarations := []*ast.Node{}
	for _, statement := range statements {
		switch statement.Kind {
		case ast.KindVariableStatement:
			if l.hostBindingDeclared(statement) {
				continue // the host's names are the host's (host_bindings.go)
			}
			list := statement.AsVariableStatement().DeclarationList
			if list.Flags&ast.NodeFlagsBlockScoped == 0 && !assertionVarList(list) && !namespaceVariable(list) {
				continue // statements() refuses var where it stands
			}
			for _, declaration := range list.AsVariableDeclarationList().Declarations.Nodes {
				// A module's const [a, b] = tuple, or { x, y } = object, declares globals too, each name
				// its own.
				if declaration.Name().Kind == ast.KindArrayBindingPattern ||
					declaration.Name().Kind == ast.KindObjectBindingPattern {
					for _, binding := range declaration.Name().AsBindingPattern().Elements.Nodes {
						if skipped(binding) || !ast.IsIdentifier(binding.Name()) {
							continue
						}
						local, declareLocalError := l.declareLocal(binding.Name())
						if declareLocalError != nil {
							return declareLocalError
						}
						l.result.Locals[local].Global = true
						l.result.Locals[local].Hoisted = list.Flags&ast.NodeFlagsBlockScoped == 0
						if namespaceVariable(list) && list.Flags&ast.NodeFlagsBlockScoped == 0 {
							l.result.Locals[local].NamespaceVar = true
							l.result.Locals[local].NamespaceState = true
						}
					}
					continue
				}
				// An admitted dispatch's fn is no global: it holds no value, and its uses read the kind its
				// declaration holds (dispatch_lower.go).
				if ast.IsIdentifier(declaration.Name()) &&
					!l.nodeStdoutAlias(declaration) &&
					l.dispatchCallee(declaration) == nil {
					local, declareLocalError := l.declareLocal(declaration.Name())
					if declareLocalError != nil {
						return declareLocalError
					}
					l.result.Locals[local].Global = true
					l.result.Locals[local].Hoisted = list.Flags&ast.NodeFlagsBlockScoped == 0
					if namespaceVariable(list) {
						l.result.Locals[local].NamespaceVar = list.Flags&ast.NodeFlagsBlockScoped == 0
						l.result.Locals[local].NamespaceState = declaration.Initializer() == nil ||
							l.result.Locals[local].NamespaceVar
					}
				}
			}
		case ast.KindEnumDeclaration:
			// Every enum with an object is declared here, before any function body lowers: a const enum
			// a namespace cast reaches inside a function, as each of debug.ts's formatters does, reads
			// its binding before the declaring module's statements are lowered (#52zja36).
			built, enumObjectBuiltError := l.enumObjectBuilt(statement)
			if enumObjectBuiltError != nil {
				return enumObjectBuiltError
			}
			if built {
				local, enumLocalError := l.enumLocal(statement)
				if enumLocalError != nil {
					return enumLocalError
				}
				l.result.Locals[local].Global = true
			}
		case ast.KindClassDeclaration:
			if l.classes == nil {
				l.classes = map[*ast.Symbol]*ast.Node{}
			}
			l.classes[l.symbol(statement.Name())] = statement
			if l.needsStatics(statement) {
				if l.staticGlobals == nil {
					l.staticGlobals = map[*ast.Symbol]int{}
				}
				local, declareLocalError := l.declareLocal(statement.Name())
				if declareLocalError != nil {
					return declareLocalError
				}
				l.result.Locals[local].Global = true
				l.staticStorage(statement)
			}
		case ast.KindFunctionDeclaration:
			if generatorDeclaration(statement) && !loweredGenerator(statement) {
				// export default function* () has no name to declare it by (#qk8rztp).
				return l.generatorNotYet(statement, generatorForm(statement))
			}
			if statement.Body() == nil && l.censusImplementation(statement) != nil {
				continue
			}
			// A function constructor an allocator getter hands out is lowered as its synthesized class, where a
			// new first needs it, never as a function: nothing calls it, and its this takes no argument
			// (#837zjkt, function_constructor.go).
			if l.functionConstructorRoads().constructors[l.closedKindFunctionSymbol(statement)] != nil {
				continue
			}
			// The set's verdicts are recorded here, before any body lowers, and an unserved overload stops
			// each call that resolves to it, never its declaration (#4czdn4q).
			l.censusOverloads(statement)
			symbol := l.symbol(statement.Name())
			if len(statement.TypeParameters()) > 0 {
				// A generic function is lowered once per instantiation, where it's called (generic.go).
				if l.generics == nil {
					l.generics = map[*ast.Symbol]*ast.Node{}
				}
				l.generics[symbol] = statement
				continue
			}
			if l.functions == nil {
				l.functions = map[*ast.Symbol]int{}
			}
			l.functions[symbol] = len(l.result.Functions)
			l.result.Functions = append(l.result.Functions, ir.Function{Name: statement.Name().Text()})
			declarations = append(declarations, statement)
		}
	}
	for _, declaration := range declarations {
		if l.firstLinkTraps {
			// A signature that stops traps its function instead (first_link_traps.go).
			if firstLinkSignatureError := l.firstLinkSignature(
				l.functions[l.symbol(declaration.Name())],
				declaration,
			); firstLinkSignatureError != nil {
				return firstLinkSignatureError
			}
			continue
		}
		if signatureError := l.signature(
			l.functions[l.symbol(declaration.Name())],
			declaration,
			-1,
		); signatureError != nil {
			return signatureError
		}
	}
	for _, statement := range statements {
		if statement.Kind == ast.KindClassDeclaration && l.needsStatics(statement) {
			if l.firstLinkTraps {
				// Statics that stop trap their class's statement instead (first_link_traps.go).
				if firstLinkStaticsError := l.firstLinkStatics(statement); firstLinkStaticsError != nil {
					return firstLinkStaticsError
				}
				continue
			}
			if _, staticInstanceError := l.staticInstance(statement); staticInstanceError != nil {
				return staticInstanceError
			}
		}
	}
	for _, declaration := range declarations {
		if _, trapped := l.signatureTraps[l.symbol(declaration.Name())]; trapped {
			// Its signature trapped, so its body is the trap already, and nothing lowers it.
			continue
		}
		if functionBodyError := l.functionBody(declaration); functionBodyError != nil {
			return functionBodyError
		}
	}
	return nil
}

// recordExports preserves the entry's public names after module flattening. Aliases and
// reexports resolve through the checker, never by matching a function's spelling. An exported overload
// set is called by its host with no call the checker resolved, so it's the set as a value: a set with an
// unserved overload stops in its whole set's words, where that overload is declared (#4czdn4q).
func (l *lowering) recordExports(entry *ast.SourceFile) error {
	exports := l.checker.GetExportsOfModule(entry.AsNode().Symbol())
	sort.Slice(exports, func(left, right int) bool { return exports[left].Name < exports[right].Name })
	for _, exported := range exports {
		if l.checker.GetTypeOnlyAliasDeclaration(exported) != nil {
			continue
		}
		target := exported
		if target.Flags&ast.SymbolFlagsAlias != 0 {
			target = l.checker.GetAliasedSymbol(target)
		}
		target = l.checker.GetExportSymbolOfSymbol(target)
		if function, ok := l.functions[target]; ok {
			if implementation := l.overloadSetImplementation(target); implementation != nil {
				if overloadSetVerdictError := l.overloadSetVerdict(implementation); overloadSetVerdictError != nil {
					return overloadSetVerdictError
				}
				l.activateCallbackSetReads(implementation)
			}
			l.result.Exports = append(l.result.Exports, ir.Export{Name: exported.Name, Function: function})
		} else if local, ok := l.locals[target]; ok && l.result.Locals[local].Type == ir.Closure {
			l.result.Exports = append(l.result.Exports, ir.Export{Name: exported.Name, Function: -1, Local: local})
		}
	}
	return nil
}

// Explicit type imports and exports have no ESM evaluation edge. With verbatimModuleSyntax,
// even an empty named import after inline type stripping still evaluates its module.
func runtimeModuleStatement(statement *ast.Node) bool {
	if statement.Kind == ast.KindImportDeclaration {
		clause := statement.AsImportDeclaration().ImportClause
		return clause == nil || !clause.IsTypeOnly()
	}
	return !statement.AsExportDeclaration().IsTypeOnly
}
