package lower

import (
	"sort"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// The measurement accepts checker programs that cannot be lowered as a whole.
// Project the receiver's allocation and binding edges into a private IR program.
// As with the copied IR used by lowering's reach checks, numbering it cannot
// affect lowering. Unsupported producers are reads with no tracked source.
type tagScanReach struct {
	objectUses    map[*ast.Symbol][]*ast.Node
	usesArguments map[*ast.Node]bool
	scan          *tagWriteScanner
	writes        map[*ast.Symbol][]tagScanWrite
	calls         map[*ast.Node][]*ast.Node
	returns       map[*ast.Node][]*ast.Node
	escaped       map[*ast.Node]bool
	dynamic       []*ast.Node
}

type tagScanWrite struct {
	site, source *ast.Node
}

func newTagScanReach(scan *tagWriteScanner) *tagScanReach {
	reach := &tagScanReach{
		scan:          scan,
		objectUses:    map[*ast.Symbol][]*ast.Node{},
		writes:        map[*ast.Symbol][]tagScanWrite{},
		calls:         map[*ast.Node][]*ast.Node{},
		returns:       map[*ast.Node][]*ast.Node{},
		escaped:       map[*ast.Node]bool{},
		usesArguments: map[*ast.Node]bool{},
	}
	for file := range scan.files {
		if !file.IsDeclarationFile {
			tagScanWalk(file.AsNode(), reach.index)
		}
	}
	return reach
}

func tagScanUnwrap(node *ast.Node) *ast.Node {
	unwrapped := node
	for unwrapped != nil {
		switch unwrapped.Kind {
		case ast.KindParenthesizedExpression,
			ast.KindAsExpression,
			ast.KindTypeAssertionExpression,
			ast.KindNonNullExpression,
			ast.KindSatisfiesExpression:
			unwrapped = unwrapped.Expression()
		default:
			return unwrapped
		}
	}
	return nil
}

func (reach *tagScanReach) valueSymbol(node *ast.Node) *ast.Symbol {
	symbol := reach.scan.valueSymbol(node)
	if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
		symbol = reach.scan.checker.GetAliasedSymbol(symbol)
	}
	return symbol
}

func (reach *tagScanReach) function(callee *ast.Node) *ast.Node {
	return tagScanFunctionDeclaration(reach.valueSymbol(callee))
}

func tagScanFunctionDeclaration(symbol *ast.Symbol) *ast.Node {
	if symbol != nil {
		if declaration := symbol.ValueDeclaration(); declaration != nil &&
			declaration.Kind == ast.KindFunctionDeclaration &&
			declaration.Body() != nil {
			return declaration
		}
		for _, declaration := range symbol.Declarations() {
			if declaration.Kind == ast.KindFunctionDeclaration && declaration.Body() != nil {
				return declaration
			}
		}
	}
	return nil
}

func (reach *tagScanReach) index(node *ast.Node) {
	switch node.Kind {
	case ast.KindWithStatement:
		reach.dynamic = append(reach.dynamic, node)
	case ast.KindExportSpecifier:
		target := reach.scan.checker.GetExportSpecifierLocalTargetSymbol(node)
		if owner := tagScanFunctionDeclaration(target); owner != nil {
			reach.escaped[owner] = true
		}
	case ast.KindCallExpression:
		callee := tagScanUnwrap(node.Expression())
		if callee.Kind == ast.KindIdentifier && callee.Text() == "eval" {
			reach.dynamic = append(reach.dynamic, node)
		}
		if owner := reach.function(callee); owner != nil {
			reach.calls[owner] = append(reach.calls[owner], node)
		}
	case ast.KindReturnStatement:
		for owner := node.Parent; owner != nil; owner = owner.Parent {
			if ast.IsFunctionLike(owner) {
				reach.returns[owner] = append(reach.returns[owner], node.Expression())
				break
			}
		}
	case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
		if target := ast.GetAssignmentTarget(node); target != nil {
			if symbol := reach.valueSymbol(node); tagScanFunctionDeclaration(symbol) != nil {
				reach.writes[symbol] = append(reach.writes[symbol], tagScanWrite{site: target})
			}
		}
	case ast.KindIdentifier:
		if node.Text() == "arguments" {
			// A non-strict function can rebind a parameter through arguments.
			for owner := node.Parent; owner != nil; owner = owner.Parent {
				if ast.IsFunctionLike(owner) && owner.Kind != ast.KindArrowFunction {
					reach.escaped[owner] = true
					reach.usesArguments[owner] = true
					break
				}
			}
		}
		if target := ast.GetAssignmentTarget(node); target != nil {
			if symbol := reach.valueSymbol(node); symbol != nil {
				var source *ast.Node
				if target.Kind == ast.KindBinaryExpression {
					binary := target.AsBinaryExpression()
					if tagScanUnwrap(binary.Left) == node && (binary.OperatorToken.Kind == ast.KindEqualsToken ||
						ast.IsLogicalOrCoalescingAssignmentOperator(binary.OperatorToken.Kind)) {
						source = binary.Right
					}
				}
				reach.writes[symbol] = append(reach.writes[symbol], tagScanWrite{site: target, source: source})
			}
		}
		// An import introduces a binding. Its references, including a
		// direct call through the alias, are scanned independently. Counting
		// the declaration as a value use hides internal callers across modules.
		switch node.Parent.Kind {
		case ast.KindImportSpecifier, ast.KindImportClause, ast.KindImportEqualsDeclaration:
			return
		}
		if ast.IsPartOfTypeNode(node) || node.Parent.Kind == ast.KindTypeQuery {
			return
		}
		symbol := reach.valueSymbol(node)
		if symbol != nil && symbol.ValueDeclaration() != nil && symbol.ValueDeclaration().Name() != node &&
			tagScanConstObject(symbol.ValueDeclaration()) != nil {
			reach.objectUses[symbol] = append(reach.objectUses[symbol], node)
		}
		if owner := tagScanFunctionDeclaration(symbol); owner != nil {
			parent := node.Parent
			if parent.Kind == ast.KindFunctionDeclaration && parent.Name() == node {
				return
			}
			reference := node
			if parent.Kind == ast.KindPropertyAccessExpression && parent.Name() == node {
				reference = parent
			}
			for reference.Parent != nil && reference.Parent.Kind == ast.KindParenthesizedExpression {
				reference = reference.Parent
			}
			if reference.Parent == nil || reference.Parent.Kind != ast.KindCallExpression ||
				reference.Parent.Expression() != reference {
				reach.escaped[owner] = true
			}
		}
	}
}

// Only a local binding, initialized once to an object literal, is eligible
// for the field step. Exported objects can have uses outside the scan.
func tagScanConstObject(declaration *ast.Node) *ast.Node {
	if declaration.Kind != ast.KindVariableDeclaration ||
		declaration.Parent.Kind != ast.KindVariableDeclarationList ||
		declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
		return nil
	}
	initializer := tagScanUnwrap(declaration.Initializer())
	if initializer == nil || initializer.Kind != ast.KindObjectLiteralExpression {
		return nil
	}
	for owner := declaration.Parent; owner != nil; owner = owner.Parent {
		if ast.IsFunctionLike(owner) {
			return initializer
		}
	}
	return nil
}

// A spread is transparent for this field only when every possible literal
// source is known to omit it. A computed property can name it, regardless
// of which names the checker gives the spread's type.
func tagScanSpreadOmits(expression *ast.Node, name string) bool {
	unwrapped := tagScanUnwrap(expression)
	if unwrapped == nil {
		return false
	}
	switch unwrapped.Kind {
	case ast.KindObjectLiteralExpression:
		for _, property := range unwrapped.AsObjectLiteralExpression().Properties.Nodes {
			key := property.Name()
			if key == nil || !ast.IsPropertyNameLiteral(key) || key.Text() == name {
				return false
			}
		}
		return true
	case ast.KindConditionalExpression:
		branch := unwrapped.AsConditionalExpression()
		return tagScanSpreadOmits(branch.WhenTrue, name) && tagScanSpreadOmits(branch.WhenFalse, name)
	case ast.KindBinaryExpression:
		binary := unwrapped.AsBinaryExpression()
		return ast.IsLogicalOrCoalescingBinaryOperator(binary.OperatorToken.Kind) &&
			tagScanSpreadOmits(binary.Left, name) && tagScanSpreadOmits(binary.Right, name)
	}
	return false
}

func tagScanContainingFunction(node *ast.Node) *ast.Node {
	for owner := node.Parent; owner != nil; owner = owner.Parent {
		if ast.IsFunctionLike(owner) {
			return owner
		}
	}
	return nil
}

// A use after this read cannot affect it unless execution can come around to
// the read again. A closure's source position does not order its execution.
func tagScanUseAfterRead(declaration, read, use *ast.Node) bool {
	owner := tagScanContainingFunction(read)
	if owner == nil || tagScanContainingFunction(declaration) != owner ||
		tagScanContainingFunction(use) != owner || use.Pos() < read.End() {
		return false
	}
	for parent := read.Parent; parent != owner; parent = parent.Parent {
		switch parent.Kind {
		case ast.KindForStatement,
			ast.KindForInStatement,
			ast.KindForOfStatement,
			ast.KindWhileStatement,
			ast.KindDoStatement:
			// Check a loop shared with the use as well: when the binding
			// is outside that loop, later iterations still see it.
			if parent.Pos() <= declaration.Pos() && declaration.End() <= parent.End() ||
				parent.Pos() <= use.Pos() && use.End() <= parent.End() {
				return false
			}
		}
	}
	return true
}

func tagScanOwnField(literal *ast.Node, name string) *ast.Node {
	var initializer *ast.Node
	for _, property := range literal.AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind == ast.KindSpreadAssignment {
			if !tagScanSpreadOmits(property.Expression(), name) {
				return nil
			}
			continue
		}
		key := property.Name()
		if key == nil ||
			(key.Kind != ast.KindIdentifier &&
				key.Kind != ast.KindStringLiteral &&
				key.Kind != ast.KindNumericLiteral) ||
			key.Text() == "__proto__" {
			return nil
		}
		if key.Text() != name {
			continue
		}
		if initializer != nil {
			return nil
		}
		switch property.Kind {
		case ast.KindPropertyAssignment:
			initializer = property.Initializer()
		case ast.KindShorthandPropertyAssignment:
			if property.AsShorthandPropertyAssignment().ObjectAssignmentInitializer != nil {
				return nil
			}
			initializer = key
		default:
			return nil
		}
	}
	return initializer
}

func (reach *tagScanReach) localField(read *ast.Node) *ast.Node {
	receiver := tagScanUnwrap(read.Expression())
	if receiver == nil || receiver.Kind != ast.KindIdentifier {
		return nil
	}
	symbol := reach.valueSymbol(receiver)
	if symbol == nil || symbol.ValueDeclaration() == nil || len(symbol.Declarations()) != 1 ||
		len(reach.writes[symbol]) != 0 {
		return nil
	}
	literal := tagScanConstObject(symbol.ValueDeclaration())
	if literal == nil {
		return nil
	}
	for _, use := range reach.objectUses[symbol] {
		if tagScanUseAfterRead(symbol.ValueDeclaration(), read, use) {
			continue
		}
		reference := use
		for reference.Parent != nil && isTagScanCalleeWrapper(reference.Parent, reference) {
			reference = reference.Parent
		}
		member := reference.Parent
		if member == nil {
			return nil
		}
		name := tagScanAccessName(member)
		if name == nil || member.Expression() != reference || tagScanOwnField(literal, name.Text()) == nil {
			// A bare value, dynamic key or non-data member could expose the object.
			return nil
		}
		for member.Parent != nil && isTagScanCalleeWrapper(member.Parent, member) {
			member = member.Parent
		}
		if ast.IsAssignmentTarget(member) {
			return nil
		}
		switch parent := member.Parent; parent.Kind {
		case ast.KindDeleteExpression, ast.KindCallExpression:
			if parent.Expression() == member {
				// A method call passes the object as its implicit receiver.
				return nil
			}
		case ast.KindTaggedTemplateExpression:
			if parent.AsTaggedTemplateExpression().Tag == member {
				return nil
			}
		}
	}
	return tagScanOwnField(literal, read.Name().Text())
}

// reason says whether a tagged allocation can reach node: that one does, that none does, or that reach is unknown,
// with the producers it couldn't follow.
func (reach *tagScanReach) reason(node *ast.Node) (string, []tagScanProducer) {
	projection := &tagScanProjection{
		reach:     reach,
		locals:    map[*ast.Symbol]ir.Read{},
		results:   map[*ast.Node]ir.Read{},
		producers: map[tagScanProducer]bool{},
	}
	projection.local() // Local zero has no producer and represents an unknown source.
	query := projection.local()
	projection.assign(query, projection.value(node))
	assignAllocationSites(&projection.program)
	graph := newAllocationFlowGraph(&projection.program)
	// The graph normally omits nullish values from its sites. A private
	// marker distinguishes a known nullish origin from an unseeded cycle.
	const noAllocation = 1
	graph.entry = func(value ir.Expression) int {
		_, isUndefined := value.(ir.Undefined)
		_, isNull := value.(ir.Null)
		if isUndefined || isNull {
			return noAllocation
		}
		return 0
	}
	reached := graph.ReachingAllocations(query)
	records := graph.projectionIndex().records
	unknown := len(reach.dynamic) != 0 || reached.Unknown
	for _, site := range reached.Sites {
		if site == noAllocation {
			continue
		}
		literal, found := records[site]
		if !found {
			unknown = true
		} else if len(literal.Fields) != 0 && literal.Fields[0].Name == tagScanAllocationMarker {
			return "tagged allocation reaches receiver", nil
		}
	}
	if unknown {
		for _, site := range reach.dynamic {
			projection.unknown(site, "dynamic scope")
		}
		if len(projection.producers) == 0 {
			projection.unknown(node, "allocation graph has no tracked producer")
		}
		producers := make([]tagScanProducer, 0, len(projection.producers))
		for producer := range projection.producers {
			producers = append(producers, producer)
		}
		sort.Slice(producers, func(first, second int) bool {
			left, right := producers[first], producers[second]
			leftFile, rightFile := ast.GetSourceFileOfNode(left.node), ast.GetSourceFileOfNode(right.node)
			if leftFile != rightFile {
				return leftFile.FileName().AsString() < rightFile.FileName().AsString()
			}
			if left.node.Pos() != right.node.Pos() {
				return left.node.Pos() < right.node.Pos()
			}
			return left.why < right.why
		})
		return "reach unknown", producers[:min(len(producers), 20)]
	}
	return "no tagged allocation reaches", nil
}

func (reach *tagScanReach) tagged(node *ast.Node) bool {
	if node.Kind == ast.KindNewExpression {
		callee := tagScanUnwrap(node.Expression())
		if owner := reach.function(callee); owner != nil && owner.Name() != nil && closedKindDeclaresThis(owner) {
			switch owner.Name().Text() {
			case "Node", "Token", "Identifier":
				thisType := reach.scan.checker.GetTypeAtLocation(owner.Parameters()[0].Name())
				if property := reach.scan.checker.GetPropertyOfType(thisType, reach.scan.tag); property != nil &&
					reach.scan.tagBelongs(reach.scan.checker.GetTypeOfSymbol(property)) {
					return true
				}
			}
		}
	}
	allocated := reach.scan.checker.GetTypeAtLocation(node)
	members := []*checker.Type{allocated}
	if allocated.Flags()&checker.TypeFlagsUnion != 0 {
		members = allocated.Types()
	}
	for _, member := range members {
		if property := reach.scan.checker.GetPropertyOfType(member, reach.scan.tag); property != nil &&
			reach.scan.tagBelongs(reach.scan.checker.GetTypeOfSymbol(property)) {
			return true
		}
	}
	return false
}

func (reach *tagScanReach) untrackedReturn(owner *ast.Node) string {
	if ast.HasSyntacticModifier(owner, ast.ModifierFlagsAsync) || generatorDeclaration(owner) {
		return "async or generator result"
	}
	body := owner.Body().AsBlock().Statements.Nodes
	if len(body) == 0 || body[len(body)-1].Kind != ast.KindReturnStatement {
		return "function body does not end in a return"
	}
	return ""
}

// When all returns forward the same unchanged parameter, use this call's
// argument. Other callers of an exported helper such as assign cannot change it.
func (reach *tagScanReach) returnedParameter(owner, callee *ast.Node) (int, bool) {
	if reach.untrackedReturn(owner) != "" || len(reach.dynamic) != 0 ||
		len(reach.writes[reach.valueSymbol(callee)]) != 0 || reach.usesArguments[owner] {
		return 0, false
	}
	returns := reach.returns[owner]
	if len(returns) == 0 {
		return 0, false
	}
	first := tagScanUnwrap(returns[0])
	if first == nil || first.Kind != ast.KindIdentifier {
		return 0, false
	}
	symbol := reach.valueSymbol(first)
	if symbol == nil || len(reach.writes[symbol]) != 0 {
		return 0, false
	}
	for _, returned := range returns[1:] {
		value := tagScanUnwrap(returned)
		if value == nil || value.Kind != ast.KindIdentifier || reach.valueSymbol(value) != symbol {
			return 0, false
		}
	}
	index := 0
	for _, parameter := range owner.Parameters() {
		if ast.IsThisParameter(parameter) {
			continue
		}
		if parameter.AsParameterDeclaration().DotDotDotToken != nil {
			return 0, false
		}
		if parameter == symbol.ValueDeclaration() {
			return index, parameter.Initializer() == nil
		}
		index++
	}
	return 0, false
}
