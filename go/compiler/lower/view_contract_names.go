package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// viewContractNames is every field name each contract of a program checks, through its fields and
// members, so a view's lie takes a field's names in one look, not a walk (viewLie). What a contract
// reaches is a function of its id alone while checkViewWidenedReads weighs the views, as nothing
// adds a contract then, and on tsc the graph through Node's fields reaches most contracts, which a
// walk for every property of every view crossed again each time (#3znvza1). So the names are kept
// once for each strongly connected component of the graph the fields' contracts and the members
// make: every contract in one reaches every other, so they share their names, every field name of
// each and every name of each component they reach.
type viewContractNames struct {
	// component is each contract's component, by its id less one.
	component []int
	// names is each component's names, by its number.
	names [][]string
}

// take adds the component of contract id to components, unless id names none: 0, or past the
// contracts, which add no name.
//
// Mutates: components is the caller's set of components, which this adds the contract's to.
func (contractNames *viewContractNames) take(id ir.ViewContractId, components map[int]bool) {
	if id == 0 || int(id) > len(contractNames.component) {
		return
	}
	components[contractNames.component[id-1]] = true
}

// add adds every name of each of components to names.
//
// Mutates: names is the caller's set of names, which this adds each component's to.
func (contractNames *viewContractNames) add(components map[int]bool, names map[string]bool) {
	steps := int64(len(components))
	for component := range components {
		for _, name := range contractNames.names[component] {
			names[name] = true
		}
		steps += int64(len(contractNames.names[component]))
	}
	countViewContractNameSteps(steps)
}
