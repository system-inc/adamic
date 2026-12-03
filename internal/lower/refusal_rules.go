package lower

import (
	"fmt"
	"reflect"
	"slices"
	"sort"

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

// refusalRegistry holds the rules in ordinal order.
type refusalRegistry struct {
	rules []refusalRule
}

// refusalRules is every per-node rule refuse runs, registered by each rule's file.
var refusalRules refusalRegistry

// register adds a rule that refuses a node or lets the walk go on.
func (registry *refusalRegistry) register(ordinal int, name string, check func(*lowering, *ast.Node) error) {
	registry.insert(refusalRule{
		ordinal:  ordinal,
		name:     name,
		function: reflect.ValueOf(check),
		check: func(lowering *lowering, node *ast.Node) (bool, error) {
			return false, check(lowering, node)
		},
	})
}

// registerPruning adds a rule that can also stop the walk at a node without refusing it.
func (registry *refusalRegistry) registerPruning(
	ordinal int,
	name string,
	check func(*lowering, *ast.Node) (bool, error),
) {
	registry.insert(refusalRule{ordinal: ordinal, name: name, function: reflect.ValueOf(check), check: check})
}

// insert keeps the rules sorted by ordinal, so their order never depends on which file's init ran
// first, and refuses a second rule at an ordinal already taken.
func (registry *refusalRegistry) insert(rule refusalRule) {
	position := sort.Search(
		len(registry.rules),
		func(index int) bool { return registry.rules[index].ordinal >= rule.ordinal },
	)
	if position < len(registry.rules) && registry.rules[position].ordinal == rule.ordinal {
		// Invariant: each rule registers from its own file's init at an ordinal no other rule takes, so two at
		// one ordinal is a rule written wrong, which would leave the first stop to the order files' inits run in.
		panic(fmt.Sprintf(
			"refusal rules %s and %s both take ordinal %d",
			registry.rules[position].name,
			rule.name,
			rule.ordinal,
		))
	}
	registry.rules = slices.Insert(registry.rules, position, rule)
}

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
