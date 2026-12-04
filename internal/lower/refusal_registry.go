package lower

import (
	"fmt"
	"reflect"
	"slices"
	"sort"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// refusalRegistry holds the rules in ordinal order.
type refusalRegistry struct {
	rules []refusalRule
}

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
