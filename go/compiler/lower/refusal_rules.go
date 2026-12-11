package lower

import (
	"reflect"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// refusalRule is one check refuse's walk runs on every node it visits. Rules run in ordinal order and
// the first that refuses a node is the one a program hears, so the ordinal is the first-stop reason.
// A rule registers from its own file with a free ordinal and never edits refusals.go.
type refusalRule struct {
	ordinal int
	name    string
	// check refuses node, or prunes it: no later rule sees node and the walk doesn't enter it.
	check func(lowering *lowering, node *ast.Node) (prune bool, refusal error)
	// function is the rule's own function as it registered, so a test can find its source and walk
	// what it reaches (TestRefusalRulesReadTheirSlotThroughSlotType).
	function reflect.Value
}

// refusalRules is every per-node rule refuse runs, registered by each rule's file.
var refusalRules refusalRegistry

// refusalPass is what one rule of refuse's walk leaves for a later rule at the same node.
type refusalPass struct {
	// checkedCasts are the as expressions whose cast is checked at runtime (castRefusal, 1900), which
	// stringWideningRefusal (3100) lets through.
	checkedCasts map[*ast.Node]bool
	// viewCasts are the as expressions whose cast is an overlap or a structural view (castRefusal, 1900): a
	// checked view of the target with no test at the cast, which stringWideningRefusal (3100) judges by
	// viewCastRefusal's walk.
	viewCasts map[*ast.Node]bool
	// deferred is the lowest-priority stop, refuseAnyRelation's (3270): it lets the walk go on, so any
	// other refusal in the module is the one a program hears, and refuse returns it only when none did.
	deferred error
}
