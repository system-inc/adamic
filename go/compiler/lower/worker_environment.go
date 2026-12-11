package lower

import (
	"fmt"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// CheckWorkerEnvironment checks the bridge's projected environment, after the Worker
// signature is checked and before lowering or writing output. All imported modules
// share the entry interface's symbol. No checker fact escapes into IR or a cache.
func CheckWorkerEnvironment(
	program *load.Program,
	types *checker.Checker,
	environment *checker.Type,
	capabilitySites map[ir.SourcePosition]bool,
) error {
	// The checked Worker contract owns discovery. Never rediscover it here: a
	// missed export must not silently disable the environment boundary.
	if environment == nil {
		return fmt.Errorf("worker: compiler bug: two-parameter handle has no checked environment type")
	}
	return checkWorkerBindings(program, types, environment, capabilitySites)
}

// One shared walk, with the environment absent for a one-parameter handler.
func CheckWorkerCapabilities(program *load.Program, types *checker.Checker, sites map[ir.SourcePosition]bool) error {
	return checkWorkerBindings(program, types, nil, sites)
}
func checkWorkerBindings(
	program *load.Program,
	types *checker.Checker,
	environment *checker.Type,
	capabilitySites map[ir.SourcePosition]bool,
) error {
	entry := program.Files()[0]
	lowering := &lowering{program: program, checker: types}
	rules := workerEnvironmentRules{lowering: lowering, environment: environment, capabilitySites: capabilitySites}
	modules, _ := EsmModuleOrder(types, entry)
	for _, module := range modules {
		var found error
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			found = rules.workerEnvironmentCheck(node)
			if found != nil {
				return true
			}
			return node.ForEachChild(visit)
		}
		module.AsNode().ForEachChild(visit)
		if found != nil {
			return found
		}
	}
	return nil
}

// Adamic, #bxaz0p1, 14:45Z: these are valid programs Workers has an answer
// for. Shape observations and widenings are NotYet, never Refused.
const workerEnvironmentLift = "; the environment holds only the declared bindings here; observing its shape waits on a bridge that passes Workers' own env"

func workerEnvironmentFunction(node *ast.Node) *ast.Node {
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if ast.IsFunctionLike(parent) {
			return parent
		}
	}
	return nil
}

func workerEnvironmentUse(node *ast.Node) string {
	switch node.Kind {
	case ast.KindCallExpression:
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		if callee.Kind == ast.KindPropertyAccessExpression {
			if receiver := callee.Expression(); receiver.Kind == ast.KindIdentifier {
				return receiver.Text() + "." + callee.Name().Text()
			}
			return "call to ." + callee.Name().Text()
		}
		if callee.Kind == ast.KindIdentifier {
			return "argument to " + callee.Text()
		}
	case ast.KindBinaryExpression:
		if node.AsBinaryExpression().OperatorToken.Kind == ast.KindInKeyword {
			return "in"
		}
	case ast.KindForInStatement:
		return "for...in"
	case ast.KindSpreadAssignment, ast.KindSpreadElement:
		return "spread"
	}
	return node.Kind.String()
}
