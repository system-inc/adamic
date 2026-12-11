package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// looseEntry gathers H at one node (the comment above names the sites). A Program region's discovery
// lowering gathers nothing (looseSlotStop).
func (finder *cycleFinder) looseEntry(node *ast.Node) {
	lowering := finder.lowering
	if lowering.programDiscovery {
		return
	}
	finder.looseCaughtRoad(node)
	switch node.Kind {
	case ast.KindShorthandPropertyAssignment:
		symbol := lowering.checker.GetShorthandAssignmentValueSymbol(node)
		if symbol == nil || node.Name() == nil {
			return
		}
		source := lowering.checker.GetTypeOfSymbol(symbol)
		object := lowering.slotType(node.Parent)
		if object == nil {
			object = lowering.checker.GetTypeAtLocation(node.Parent)
		}
		target := lowering.checker.GetTypeOfPropertyOfType(object, node.Name().Text())
		if target == nil {
			target = source
		}
		finder.looseEnter(source, target)
		return
	case ast.KindSpreadElement:
		source := lowering.checker.GetTypeAtLocation(node.AsSpreadElement().Expression)
		parent := node.Parent
		switch parent.Kind {
		case ast.KindArrayLiteralExpression:
			target := lowering.slotType(parent)
			if target == nil {
				target = lowering.checker.GetTypeAtLocation(parent)
			}
			finder.looseEnter(source, target)
		case ast.KindCallExpression, ast.KindNewExpression:
			// Which parameters a spread fills isn't known here, so it enters if any of them is loose.
			if signature := lowering.checker.GetResolvedSignature(parent); signature != nil {
				for _, parameter := range signature.Parameters() {
					if finder.holdsLoose(lowering.checker.GetTypeOfSymbol(parameter)) {
						finder.looseHold(source)
						finder.looseKeep(looseReceiver(node), source)
						break
					}
				}
			}
		}
		return
	case ast.KindSpreadAssignment:
		object := lowering.slotType(node.Parent)
		if object == nil {
			object = lowering.checker.GetTypeAtLocation(node.Parent)
		}
		if finder.looseFields(object) {
			finder.looseHold(lowering.checker.GetTypeAtLocation(node.AsSpreadAssignment().Expression))
		}
		return
	case ast.KindThrowStatement:
		if thrown := node.AsThrowStatement().Expression; thrown != nil {
			finder.looseCatch(lowering.checker.GetTypeAtLocation(thrown))
		}
		return
	case ast.KindForOfStatement, ast.KindForInStatement:
		loop := node.AsForInOrOfStatement()
		if loop.Initializer != nil && loop.Initializer.Kind != ast.KindVariableDeclarationList {
			finder.looseEnter(
				lowering.checker.GetTypeAtLocation(loop.Expression),
				lowering.checker.GetTypeAtLocation(loop.Initializer),
			)
		}
		return
	case ast.KindParameter:
		// A parameter property's store is the parameter's value, written at the class's name
		// (lowering_parameter_properties.go); its arguments entered H at their calls.
		if parameterProperty(node) &&
			node.Parent != nil &&
			node.Parent.Parent != nil &&
			node.Parent.Parent.Name() != nil {
			if declared := lowering.checker.GetTypeAtLocation(node.Name()); finder.holdsLoose(declared) {
				finder.looseKeep(node.Parent.Parent.Name(), declared)
			}
		}
		return
	}
	if node.Kind == ast.KindParenthesizedExpression || !lowering.isExpression(node) {
		return
	}
	_, source, target := lowering.relationSite(node)
	if source == nil {
		return
	}
	if target == nil {
		if !viewSite(node) {
			return
		}
		target = source
	}
	if !finder.looseEnter(source, target) {
		return
	}
	finder.looseKeep(looseReceiver(node), source)
	finder.looseKeep(finder.looseVariable(node), source)
}

// looseCaughtRoad reads a road into a catch at one node, other than a throw (the comment at the top of this
// file). A member of looseCaughtNames is matched by name alone, a user method's too: its arguments joining
// what's caught only widens it.
//
// The narrowing is sound today because no road loads a program's reference into a caught value: seven
// older stops hold every such road shut (Language on #kaz4pk8 at 03:21Z, J-4dyvf5x, J-212xdwk and
// J-n1gttw4). They are an Error subclass ("a base that isn't a declared class", or "a computed class base"
// for a base written as an expression), new Error with options, a write to an Error's cause ("writing a
// possibly absent optional own field"), a non-Error throw, a non-Error rejection ("Promise rejection with
// a non-Error"), AggregateError (stopped as a non-Error throw), and a host error whose fields hold program
// values. Each of those stops points back here. A head that lifts any
// one reruns Language's u01 to u05 and v01 to v02, this narrowing's stop pins, by the counted build before
// it submits.
func (finder *cycleFinder) looseCaughtRoad(node *ast.Node) {
	lowering := finder.lowering
	switch node.Kind {
	case ast.KindNewExpression:
		if lowering.isLibraryType(lowering.checker.GetTypeAtLocation(node), "Promise") {
			finder.loose.caughtEvery = true
		}
	case ast.KindCallExpression:
		// node:assert throws a handed Error message as it is: by its declaration where Node's types name it,
		// and by the name assert where nothing resolves.
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		if strings.HasPrefix(lowering.nodeLibraryMember(node), "node:assert") ||
			(lowering.symbol(callee) == nil && looseAssertCallee(callee)) {
			finder.loose.caughtEvery = true
		}
		// A plain name in looseCaughtNames called directly, reject(x) through an executor's or a then's
		// parameter, is read as the member form is.
		if ast.IsIdentifier(callee) {
			if forwards, named := looseCaughtNames[callee.Text()]; named {
				if !forwards {
					finder.loose.caughtEvery = true
					return
				}
				for _, argument := range node.AsCallExpression().Arguments.Nodes {
					finder.looseCatch(lowering.checker.GetTypeAtLocation(argument))
				}
			}
		}
	case ast.KindIdentifier:
		// A plain name in looseCaughtNames read other than as a direct call's callee (taken as a value or
		// passed on) can be called later with anything. A declaration's own name, a member's name after a
		// dot (the property form, read above) and a direct call (read at the call) aren't such reads.
		if _, named := looseCaughtNames[node.Text()]; !named || ast.IsDeclarationName(node) {
			return
		}
		site, parent := looseSite(node)
		if parent != nil &&
			parent.Kind == ast.KindPropertyAccessExpression &&
			parent.AsPropertyAccessExpression().Name() == site {
			return
		}
		if parent != nil && parent.Kind == ast.KindCallExpression && parent.AsCallExpression().Expression == site {
			return
		}
		finder.loose.caughtEvery = true
	case ast.KindMethodDeclaration, ast.KindPropertyAssignment, ast.KindPropertyDeclaration,
		ast.KindShorthandPropertyAssignment:
		// A then the program declares makes a thenable: awaiting it hands then a reject that can be called
		// with anything, under any name, so it's a road the walk can't follow.
		if name := node.Name(); name != nil &&
			(ast.IsIdentifier(name) || ast.IsStringLiteralLike(name)) &&
			name.Text() == "then" {
			finder.loose.caughtEvery = true
		}
		// A shorthand field { reject } passes the name on as a value, which its declaration-name reading
		// above can't see.
		if node.Kind == ast.KindShorthandPropertyAssignment && node.Name() != nil {
			if _, named := looseCaughtNames[node.Name().Text()]; named {
				finder.loose.caughtEvery = true
			}
		}
	case ast.KindPropertyAccessExpression:
		name := node.AsPropertyAccessExpression().Name()
		if name == nil {
			return
		}
		site, parent := looseSite(node)
		called := parent != nil && parent.Kind == ast.KindCallExpression && parent.AsCallExpression().Expression == site
		if name.Text() == "emit" {
			// An EventEmitter throws an 'error' event's argument when no listener is set, so an emit whose
			// event can be 'error', or one taken as a value, is a road the walk can't follow.
			if !called {
				finder.loose.caughtEvery = true
				return
			}
			arguments := parent.AsCallExpression().Arguments.Nodes
			if len(arguments) == 0 || !ast.IsStringLiteralLike(arguments[0]) || arguments[0].Text() == "error" {
				finder.loose.caughtEvery = true
			}
			return
		}
		forwards, named := looseCaughtNames[name.Text()]
		if !named {
			return
		}
		if forwards && called {
			for _, argument := range parent.AsCallExpression().Arguments.Nodes {
				finder.looseCatch(lowering.checker.GetTypeAtLocation(argument))
			}
			return
		}
		finder.loose.caughtEvery = true
	case ast.KindElementAccessExpression:
		if argument := node.AsElementAccessExpression().ArgumentExpression; argument != nil &&
			ast.IsStringLiteralLike(argument) {
			if _, named := looseCaughtNames[argument.Text()]; named || argument.Text() == "emit" {
				finder.loose.caughtEvery = true
			}
		}
	case ast.KindBindingElement:
		name := node.PropertyNameOrName()
		if name != nil && (ast.IsIdentifier(name) || ast.IsStringLiteralLike(name)) {
			if _, named := looseCaughtNames[name.Text()]; named || name.Text() == "emit" {
				finder.loose.caughtEvery = true
			}
		}
	}
}

// looseCatch adds a value that can reach a catch to what's caught, and to H, since a catch binding is a
// loose slot; a value that is itself loose makes both every shape.
func (finder *cycleFinder) looseCatch(source *checker.Type) {
	if source == nil {
		return
	}
	if looseSource(source) {
		finder.loose.caughtEvery = true
	}
	finder.loose.caught = append(finder.loose.caught, source)
	finder.looseHold(source)
}

// looseCaught is what a catch binding can hold: every operand looseCatch read, and lib's Error for what the
// runtime and the library throw (a TypeError, a RangeError, a coded host error), whose fields are strings
// beside cause, a loose slot. With no Error to read, what's caught is every shape.
func (finder *cycleFinder) looseCaught() []*checker.Type {
	if !finder.loose.caughtLibrary {
		finder.loose.caughtLibrary = true
		if symbol := finder.lowering.checker.GetGlobalSymbol("Error", ast.SymbolFlagsInterface, nil); symbol != nil {
			finder.loose.caught = append(finder.loose.caught, finder.lowering.checker.GetDeclaredTypeOfSymbol(symbol))
		} else {
			finder.loose.caughtEvery = true
		}
	}
	return finder.loose.caught
}

// looseCaughtCell is whether a captured variable is a catch binding judged by what's caught (looseCaught)
// rather than as every shape, which it is whenever every road into a catch is one the walk reads.
func (finder *cycleFinder) looseCaughtCell(local int) bool {
	node := finder.lowering.localNodes[local]
	return node != nil &&
		node.Parent != nil &&
		node.Parent.Kind == ast.KindVariableDeclaration &&
		node.Parent.Parent != nil &&
		node.Parent.Parent.Kind == ast.KindCatchClause &&
		!finder.loose.caughtEvery
}

// looseEnter adds source to H when target holds a loose slot, and says whether it did.
func (finder *cycleFinder) looseEnter(source, target *checker.Type) bool {
	if source == nil || !finder.holdsLoose(target) {
		return false
	}
	finder.looseHold(source)
	return true
}

// looseHold adds source to H: every shape when it's loose itself.
func (finder *cycleFinder) looseHold(source *checker.Type) {
	if source == nil {
		return
	}
	if looseSource(source) {
		finder.loose.every = true
		return
	}
	if finder.loose.entered[source] {
		return
	}
	if finder.loose.entered == nil {
		finder.loose.entered = map[*checker.Type]bool{}
	}
	finder.loose.entered[source] = true
	finder.loose.entries = append(finder.loose.entries, source)
}

// looseKeep keeps source as what's written at key, a write's site node or a variable's name.
func (finder *cycleFinder) looseKeep(key *ast.Node, source *checker.Type) {
	if key == nil || source == nil {
		return
	}
	if finder.loose.sources == nil {
		finder.loose.sources = map[*ast.Node][]*checker.Type{}
	}
	finder.loose.sources[key] = append(finder.loose.sources[key], source)
}

// looseVariable is the declared name of the variable node is written into, a declaration's initializer,
// a parameter's default or an assignment's right, as lowering keeps a local's node (noteLocal), or nil.
func (finder *cycleFinder) looseVariable(node *ast.Node) *ast.Node {
	site, parent := looseSite(node)
	if parent == nil {
		return nil
	}
	switch parent.Kind {
	case ast.KindVariableDeclaration:
		if parent.AsVariableDeclaration().Initializer == site {
			return parent.Name()
		}
	case ast.KindParameter:
		if parent.AsParameterDeclaration().Initializer == site {
			return parent.Name()
		}
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		left := ast.SkipParentheses(binary.Left)
		if binary.Right != site ||
			!ast.IsIdentifier(left) ||
			(binary.OperatorToken.Kind != ast.KindEqualsToken && !logicalAssignment(binary.OperatorToken.Kind)) {
			return nil
		}
		if symbol := finder.lowering.checker.GetSymbolAtLocation(left); symbol != nil &&
			symbol.ValueDeclaration() != nil {
			return symbol.ValueDeclaration().Name()
		}
	}
	return nil
}

// holdsLoose is whether a value seen as the type lands in a loose slot: unknown or object, through unions
// and intersections, and through what a container holds (the comment at the top of this file). An
// object's own fields are slots of their own, judged where they're written or initialized, so they
// aren't looked through.
func (finder *cycleFinder) holdsLoose(proven *checker.Type) bool {
	if proven == nil {
		return false
	}
	if value, ok := finder.loose.targets[proven]; ok {
		return value
	}
	if finder.loose.targets == nil {
		finder.loose.targets = map[*checker.Type]bool{}
	}
	// A type met again while it's judged adds nothing on that road; another road decides.
	finder.loose.targets[proven] = false
	value := finder.deriveHoldsLoose(proven)
	finder.loose.targets[proven] = value
	return value
}

func (finder *cycleFinder) deriveHoldsLoose(proven *checker.Type) bool {
	flags := proven.Flags()
	if looseNode(proven) {
		return true
	}
	if flags&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range proven.Types() {
			if finder.holdsLoose(member) {
				return true
			}
		}
		return false
	}
	if flags&checker.TypeFlagsObject == 0 {
		return false
	}
	if element := finder.lowering.recordElement(proven); element != nil && finder.holdsLoose(element) {
		return true
	}
	if proven.ObjectFlags()&checker.ObjectFlagsReference != 0 {
		arguments := finder.lowering.checker.GetTypeArguments(proven)
		if len(arguments) > 1 && finder.lowering.isLibraryType(proven, looseIterators...) {
			arguments = arguments[:1]
		}
		for _, argument := range arguments {
			if finder.holdsLoose(argument) {
				return true
			}
		}
	}
	for _, info := range finder.lowering.checker.GetIndexInfosOfType(proven) {
		if finder.holdsLoose(info.ValueType()) {
			return true
		}
	}
	return false
}

// looseFields is whether an object spread into a value seen as the type can land in a loose slot: the
// type holds one, or a field of it does.
func (finder *cycleFinder) looseFields(proven *checker.Type) bool {
	if proven == nil {
		return false
	}
	if finder.holdsLoose(proven) {
		return true
	}
	members := []*checker.Type{proven}
	if proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		members = proven.Types()
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsObject == 0 {
			continue
		}
		for _, property := range finder.lowering.checker.GetPropertiesOfType(member) {
			if finder.holdsLoose(finder.lowering.checker.GetTypeOfSymbol(property)) {
				return true
			}
		}
	}
	return false
}

// looseCellEvery is whether a captured variable typed loose can hold values no site looseEntry reads put
// there: anything but a variable a declaration statement declares (a parameter's argument may come from a
// callback's caller, a loop or destructured binding's from what it reads), so it holds every shape. A
// catch binding is judged by what's caught instead (looseCaughtCell), unless that's every shape.
func (finder *cycleFinder) looseCellEvery(local int) bool {
	proven := finder.lowering.localTypes[local]
	if proven == nil || !finder.holdsLoose(proven) || finder.looseCaughtCell(local) {
		return false
	}
	node := finder.lowering.localNodes[local]
	if node == nil || node.Parent == nil || node.Parent.Kind != ast.KindVariableDeclaration {
		return true
	}
	list := node.Parent.Parent
	return list == nil ||
		list.Kind != ast.KindVariableDeclarationList ||
		list.Parent == nil ||
		list.Parent.Kind != ast.KindVariableStatement
}

// looseLinks is what a loose type on a path links to: every type in H, or every shape when H is.
func (finder *cycleFinder) looseLinks() []cycleNode {
	if finder.loose.every {
		return finder.looseAll()
	}
	links := []cycleNode{}
	for _, entered := range finder.loose.entries {
		links = append(links, cycleNode{proven: entered})
	}
	return links
}

// looseAll is every type a value can be: each type the program uses, each shape, each function value's
// type (which links to the cells it captured) and each type in H.
func (finder *cycleFinder) looseAll() []cycleNode {
	if finder.loose.everything != nil && finder.loose.everythingShapes == len(finder.shapes) {
		return finder.loose.everything
	}
	all := []cycleNode{}
	included := map[*checker.Type]bool{}
	add := func(proven *checker.Type) {
		if proven != nil && !included[proven] {
			included[proven] = true
			all = append(all, cycleNode{proven: proven})
		}
	}
	for _, proven := range finder.seen {
		add(proven)
	}
	for _, shape := range finder.shapes {
		add(shape)
	}
	for _, closure := range finder.lowering.closureRecords {
		add(closure.proven)
	}
	for _, entered := range finder.loose.entries {
		add(entered)
	}
	finder.loose.everything, finder.loose.everythingShapes = all, len(finder.shapes)
	return all
}

// looseLinksOf is where reaching goes from a node with H linked in.
func (finder *cycleFinder) looseLinksOf(node cycleNode) []cycleNode {
	if node.proven != nil && !finder.weak(node.proven) && looseNode(node.proven) {
		return finder.looseLinks()
	}
	if finder.loose.edges == nil || finder.loose.edgeShapes != len(finder.shapes) {
		finder.loose.edges = map[cycleNode][]cycleNode{}
		finder.loose.edgeShapes = len(finder.shapes)
	}
	links, ok := finder.loose.edges[node]
	if !ok {
		links = finder.reachLinks(node)
		finder.loose.edges[node] = links
	}
	if node.cell != 0 && finder.looseCellEvery(node.cell-1) {
		return append(append([]cycleNode{}, links...), finder.looseAll()...)
	}
	if node.cell != 0 && finder.looseCaughtCell(node.cell-1) {
		// A catch binding's cell holds what's caught, lib's Error included, beside H.
		caught := append([]cycleNode{}, links...)
		for _, each := range finder.looseCaught() {
			caught = append(caught, cycleNode{proven: each})
		}
		return caught
	}
	return links
}

// looseArrived is whether reaching has come to target, as reaches judges it: the cell itself, or a type
// one value could be seen as both.
func (finder *cycleFinder) looseArrived(node, target cycleNode) bool {
	if node.proven != nil {
		node.proven = finder.literalType(node.proven)
	}
	return (node.cell != 0 && node == target) || (node.proven != nil &&
		!finder.weak(node.proven) &&
		!finder.template(node.proven) &&
		node.proven.Flags()&checker.TypeFlagsObject != 0 &&
		target.proven != nil &&
		finder.related(node.proven, target.proven))
}

// looseReaches reports whether a value of the type, every shape when it's loose itself, can reach target
// with H linked in.
func (finder *cycleFinder) looseReaches(value *checker.Type, target cycleNode) bool {
	start := []cycleNode{{proven: value}}
	if looseSource(value) {
		// Every shape includes the holder itself, so a value that can be anything reaches it at once.
		if target.proven != nil {
			return true
		}
		start = finder.looseAll()
	}
	// A start that is the target already, as a holder among every shape is, needs no search.
	for _, node := range start {
		if finder.looseArrived(node, target) {
			return true
		}
	}
	visited := map[cycleNode]bool{}
	queue := append([]cycleNode{}, start...)
	for len(queue) != 0 {
		node := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if node.proven != nil {
			node.proven = finder.literalType(node.proven)
		}
		if visited[node] {
			continue
		}
		visited[node] = true
		if finder.looseArrived(node, target) {
			return true
		}
		queue = append(queue, finder.looseLinksOf(node)...)
	}
	return false
}

// looseSlotStop judges the program's loose slots (the comment at the top of this file): H is gathered first,
// from looseEntry's sites and every literal's loose initialization, then each entry is judged against it.
// A Program region's discovery lowering neither gathers nor judges: the lowering after it judges every
// write, and H's checker queries in discovery changed what that lowering made (PlainReceivers' validity,
// J-x0szpve), since both share one checker.
func (finder *cycleFinder) looseSlotStop() error {
	if finder.lowering.programDiscovery {
		return nil
	}
	inits := []looseInit{}
	for _, made := range finder.lowering.looseInits {
		if made.slot != nil && !finder.holdsLoose(made.slot) {
			continue
		}
		if made.slot == nil && !finder.looseFields(made.holder) && !finder.holdsLoose(made.holder) {
			continue
		}
		finder.looseHold(made.value)
		inits = append(inits, made)
	}
	// H is whole now: each value entering a loose slot is judged against it.
	return finder.looseEntryStop(inits)
}

// looseEntryStop judges every value entering a loose slot against H: each write, each captured variable
// and each literal's initialization, and the first that can reach back stops. A first-link lowering's run
// gathers each stop and judges the next entry (cycleFinder.stop).
func (finder *cycleFinder) looseEntryStop(inits []looseInit) error {
	lowering := finder.lowering
	// What's caught is read whole, lib's Error included, before anything is judged by it, in a program with
	// a captured catch binding typed loose, the only one that asks.
	for local, declared := range lowering.result.Locals {
		if declared.Captured &&
			!declared.Global &&
			lowering.localTypes[local] != nil &&
			finder.holdsLoose(lowering.localTypes[local]) &&
			finder.looseCaughtCell(local) {
			finder.looseCaught()
			break
		}
	}
	// The writes are walked from the IR as it stands, where a trapped unit's code is its stub, so no write a
	// trapped unit made is met here, and none is passed over: one whose site lies in a trapped unit is live code,
	// a helper kept for its live owners among them, and a pass-over would drop a live unit's judgment (#nxb3xh1).
	writes := finder.looseWrites()
	for _, write := range writes {
		if write.value != nil && looseScalar(write.value) {
			continue
		}
		sources := write.sources
		if len(sources) == 0 {
			// No site this walk read names the value (a library loop's own write): the slot's own type stands
			// in, which reaches whatever H holds.
			sources = []*checker.Type{write.slot}
		}
		target := cycleNode{proven: write.holder}
		if write.cell != 0 {
			target = cycleNode{cell: write.cell}
		}
		for _, source := range sources {
			if source == nil || viewPairScalar(source) || !finder.looseReaches(source, target) {
				continue
			}
			if write.cell != 0 && lowering.closedFrameInput(write.cell-1) {
				// A closed frame input is proven not to close a cycle, as the seeds take it (graph_types.go).
				continue
			}
			if stop := write.stop(write.what +
				", written a value of type " +
				lowering.checker.TypeToString(source) +
				" that can reach back to " +
				looseBack(lowering, write) +
				" through what a value held as unknown or object can be: " +
				looseStopWords); finder.stop(stop, true) {
				return stop
			}
			// A write stops once, at its first source that reaches back.
			break
		}
	}
	for local, declared := range lowering.result.Locals {
		if !declared.Captured ||
			declared.Global ||
			lowering.localTypes[local] == nil ||
			!finder.holdsLoose(lowering.localTypes[local]) ||
			!finder.looseCaughtCell(local) ||
			lowering.closedFrameInput(local) {
			continue
		}
		for _, caught := range finder.looseCaught() {
			if !finder.looseReaches(caught, cycleNode{cell: local + 1}) {
				continue
			}
			what := "'" +
				declared.Name +
				"', a catch binding a function value captures, of type " +
				lowering.checker.TypeToString(lowering.localTypes[local]) +
				", which can hold a caught value of type " +
				lowering.checker.TypeToString(caught) +
				" that can reach its own cell back through what a value held as unknown or object can be: " +
				looseStopWords
			var stop error = &NotYet{Where: lowering.result.Source, What: what}
			if node := lowering.localNodes[local]; node != nil {
				stop = lowering.notYet(node, what)
			}
			if finder.stop(stop, true) {
				return stop
			}
			// A catch binding stops once, at the first caught value that reaches it back.
			break
		}
	}
	for local, declared := range lowering.result.Locals {
		if !declared.Captured ||
			declared.Global ||
			!finder.looseCellEvery(local) ||
			!finder.looseReaches(lowering.localTypes[local], cycleNode{cell: local + 1}) ||
			lowering.closedFrameInput(local) {
			continue
		}
		// The table holds a trapped unit's locals too, whose cells its stub never makes, so a first-link lowering
		// passes over a variable declared inside one (isJsonEqual's b on tsc, an Echo, #nxb3xh1). A live unit's
		// variable is judged whatever a trapped unit's code did with it.
		if lowering.firstLinkSkips(lowering.localNodes[local]) {
			continue
		}
		what := "'" +
			declared.Name +
			"', a variable a function value captures, of type " +
			lowering.checker.TypeToString(lowering.localTypes[local]) +
			", bound to whatever its callers or what it reads hand it, which can reach its own cell back through " +
			"what a value held as unknown or object can be: " +
			looseStopWords
		var stop error = &NotYet{Where: lowering.result.Source, What: what}
		if node := lowering.localNodes[local]; node != nil {
			stop = lowering.notYet(node, what)
		}
		if finder.stop(stop, true) {
			return stop
		}
	}
	for _, made := range inits {
		// The initializations are noted while lowering (l.looseInits), a trapped unit's literals among them, whose
		// code its stub replaced, so a first-link lowering passes over one made inside a trapped unit: on tsc,
		// checkAccessorSpreads trapped executeCommandLineWorker at its spread into ParsedCommandLine
		// (executeCommandLine.ts:730:19), and this loop met the same spread, an Echo that abandoned the judgment
		// (#nxb3xh1). Its value still entered H (looseSlotStop), left wide on purpose: more of H only refuses more,
		// so it fails closed. A live unit's literal is judged whatever a trapped unit hands it.
		if lowering.firstLinkSkips(made.node) {
			continue
		}
		if made.value == nil ||
			viewPairScalar(made.value) ||
			!finder.looseReaches(made.value, cycleNode{proven: made.holder}) {
			continue
		}
		slot := "a slot typed unknown or object"
		if made.slot != nil {
			slot = lowering.checker.TypeToString(made.slot)
		}
		if stop := lowering.notYet(made.node, looseInitWhat(lowering, made)+
			", of type "+
			slot+
			", initialized with a value of type "+
			lowering.checker.TypeToString(made.value)+
			" that can reach back to the "+
			lowering.checker.TypeToString(made.holder)+
			" holding it through what a value held as unknown or object can be: "+
			looseStopWords); finder.stop(stop, true) {
			return stop
		}
	}
	return nil
}

// looseWrites is every value an IR node writes into a loose slot, by its Site, and every value a
// captured variable typed loose is declared or assigned: the same nodes lowering_fresh.go judges writes by, a
// field (SetProperty), an element (SetIndex, ArrayPush, ArrayFill, ArraySplice), a Map's key and value
// (MapSet), a Set's element (SetAdd) and a record's value (RecordCall's set and defineHidden,
// RecordCoalesce).
func (finder *cycleFinder) looseWrites() []looseWrite {
	lowering := finder.lowering
	writes := []looseWrite{}
	add := func(site int, value ir.Expression, slot func(*checker.Type) (*checker.Type, string)) {
		if site <= 0 || site > len(lowering.writeSites) {
			return
		}
		written := lowering.writeSites[site-1]
		holder := written.holder
		if holder == nil {
			// The three writes lowering made with no holder (libraryArraySyntheticWriteSite,
			// libraryIteratorArray, libraryOptionalNumbers) write into what their call makes.
			holder = lowering.concrete(lowering.checker.GetTypeAtLocation(written.node))
		}
		if holder == nil || finder.template(holder) {
			return
		}
		proven, what := slot(holder)
		if proven == nil || finder.weak(proven) || !finder.holdsLoose(proven) {
			return
		}
		node := written.node
		writes = append(writes, looseWrite{
			holder:  holder,
			slot:    proven,
			value:   value,
			sources: finder.loose.sources[node],
			what:    what,
			stop: func(what string) error {
				return lowering.notYet(node, what)
			},
		})
	}
	field := func(name string) func(*checker.Type) (*checker.Type, string) {
		return func(holder *checker.Type) (*checker.Type, string) {
			for _, declared := range finder.fields(holder) {
				if lowering.cycleFieldMatches(holder, declared.Name(), name) {
					return lowering.checker.GetTypeOfSymbol(declared), lowering.checker.TypeToString(holder) +
						"." +
						lowering.cycleFieldName(declared) +
						", a field of type " +
						lowering.checker.TypeToString(lowering.checker.GetTypeOfSymbol(declared))
				}
			}
			if element := lowering.recordElement(holder); element != nil {
				return element, "the values of " + lowering.checker.TypeToString(holder)
			}
			return nil, ""
		}
	}
	argument := func(index int, kind string) func(*checker.Type) (*checker.Type, string) {
		return func(holder *checker.Type) (*checker.Type, string) {
			if element := lowering.recordElement(holder); element != nil {
				return element, "the values of " + lowering.checker.TypeToString(holder)
			}
			arguments := finder.graphArguments(holder)
			if index >= len(arguments) {
				return nil, ""
			}
			if checker.IsTupleType(holder) && kind == "the elements" {
				// A tuple's positions are judged as one: whichever holds a loose slot.
				for _, each := range arguments[index:] {
					if finder.holdsLoose(each) {
						return each, kind + " of " + lowering.checker.TypeToString(holder)
					}
				}
			}
			// Any other reference's argument is its own slot alone. A holderless write into what an iteration
			// collects takes the iterable's type (iterationArrayWriteSite), whose first argument is the yield
			// type, the element written; a Generator's TReturn and TNext are no slot.
			return arguments[index], kind + " of " + lowering.checker.TypeToString(holder)
		}
	}
	visit := func(node any) bool {
		switch write := node.(type) {
		case ir.SetProperty:
			add(write.Site, write.Value, field(write.Name))
		case ir.SetIndex:
			add(write.Site, write.Value, argument(0, "the elements"))
		case ir.ArrayPush:
			add(write.Site, write.Value, argument(0, "the elements"))
		case ir.ArrayFill:
			add(write.Site, write.Value, argument(0, "the elements"))
		case ir.ArraySplice:
			for _, item := range write.Items {
				add(write.Site, item, argument(0, "the elements"))
			}
		case ir.MapSet:
			add(write.Site, write.Key, argument(0, "the keys"))
			add(write.Site, write.Value, argument(1, "the values"))
		case ir.SetAdd:
			add(write.Site, write.Value, argument(0, "the elements"))
		case ir.RecordCall:
			if (write.Method == "set" || write.Method == "defineHidden") && len(write.Arguments) == 3 {
				add(write.Site, write.Arguments[2], argument(0, "the values"))
			}
		case ir.RecordCoalesce:
			add(write.Site, write.Value, argument(0, "the values"))
		case ir.Declare:
			if write.Value != nil {
				finder.looseCellWrite(&writes, write.Local, write.Value)
			}
		case ir.Assign:
			finder.looseCellWrite(&writes, write.Local, write.Value)
		}
		return true
	}
	walk(lowering.result.Main, visit)
	for _, function := range lowering.result.Functions {
		walk(function.Body, visit)
	}
	return writes
}

// looseCellWrite adds a value written into a captured variable typed loose that a declaration statement
// declares; any other such variable is judged whole (looseCellEvery).
// Mutates: writes is the caller's list of loose writes, which this adds the variable's write to.
func (finder *cycleFinder) looseCellWrite(writes *[]looseWrite, local int, value ir.Expression) {
	lowering := finder.lowering
	if local < 0 || local >= len(lowering.result.Locals) {
		return
	}
	declared := lowering.result.Locals[local]
	proven := lowering.localTypes[local]
	if !declared.Captured ||
		declared.Global ||
		proven == nil ||
		finder.weak(proven) ||
		!finder.holdsLoose(proven) ||
		finder.looseCellEvery(local) {
		return
	}
	node := lowering.localNodes[local]
	*writes = append(*writes, looseWrite{
		slot:    proven,
		value:   value,
		sources: finder.loose.sources[node],
		cell:    local + 1,
		what: "'" +
			declared.Name +
			"', a variable a function value captures, of type " +
			lowering.checker.TypeToString(proven),
		stop: func(what string) error {
			if node != nil {
				return lowering.notYet(node, what)
			}
			return &NotYet{Where: lowering.result.Source, What: what}
		},
	})
}
