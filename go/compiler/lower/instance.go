package lower

import (
	"sort"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// instance is one instantiation of a class, lowered: its constructor, and its methods by name.
//
// Each instantiation has one nominal identity and one prefix layout. A virtual call keeps its
// static signature while selecting the implementation from the object's dynamic table.
type instance struct {
	static         bool
	constructor    int
	methods        map[string]int
	slots          map[string]int
	class          int
	base           *instance
	initializer    int
	superReady     int
	unreadyThis    map[*ast.Node]bool
	superStates    map[*ast.Node]uint8
	constructing   bool
	hasDescendants bool
	// staticMethods are the methods declared static, which no object of the class has.
	staticMethods map[string]bool

	// thisLocals are the this of its constructor and methods, which every instantiation sharing it
	// records at its call sites, for the cycle finder.
	thisLocals []int

	// templates are the instance's locals and function values with their types as the source writes
	// them, so an instantiation that shares the instance notes each as its own type makes it.
	templates []template
}

// methodList is this side's methods by name in order, so its named dispatch map is stable.
// Static instances keep a separate map; methods on the other side never enter it.
func (lowered *instance) methodList() []ir.Method {
	names := []string{}
	for name := range lowered.methods {
		if !lowered.staticMethods[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	methods := []ir.Method{}
	for _, name := range names {
		methods = append(methods, ir.Method{Name: name, Function: lowered.methods[name]})
	}
	return methods
}

// template is a local, or a function value (closure set), and its type with type parameters left in.
type template struct {
	local, closure int
	proven         *checker.Type
	isClosure      bool
}
