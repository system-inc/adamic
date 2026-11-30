package lower

import (
	"sort"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// The measurement accepts checker programs that cannot be lowered as a whole.
// Project the receiver's allocation and binding edges into a private IR program.
// As with the copied IR used by lowering's reach checks, numbering it cannot
// affect lowering. Unsupported producers are reads with no tracked source.
type tagScanReach struct {
	objectUses    map[*ast.Symbol][]*ast.Node
	usesArguments map[*ast.Node]bool
	s             *tagWriteScanner
	writes        map[*ast.Symbol][]tagScanWrite
	calls         map[*ast.Node][]*ast.Node
	returns       map[*ast.Node][]*ast.Node
	escaped       map[*ast.Node]bool
	dynamic       []*ast.Node
}

func newTagScanReach(s *tagWriteScanner) *tagScanReach {
	r := &tagScanReach{
		s: s, objectUses: map[*ast.Symbol][]*ast.Node{}, writes: map[*ast.Symbol][]tagScanWrite{}, calls: map[*ast.Node][]*ast.Node{},
		returns: map[*ast.Node][]*ast.Node{}, escaped: map[*ast.Node]bool{}, usesArguments: map[*ast.Node]bool{},
	}
	for file := range s.files {
		if !file.IsDeclarationFile {
			tagScanWalk(file.AsNode(), r.index)
		}
	}
	return r
}

func tagScanUnwrap(node *ast.Node) *ast.Node {
	for node != nil {
		switch node.Kind {
		case ast.KindParenthesizedExpression, ast.KindAsExpression, ast.KindTypeAssertionExpression,
			ast.KindNonNullExpression, ast.KindSatisfiesExpression:
			node = node.Expression()
		default:
			return node
		}
	}
	return nil
}

func (r *tagScanReach) symbol(node *ast.Node) *ast.Symbol {
	s := r.s.checker.GetSymbolAtLocation(node)
	if node.Parent != nil && node.Parent.Kind == ast.KindShorthandPropertyAssignment && node.Parent.Name() == node {
		s = r.s.checker.GetShorthandAssignmentValueSymbol(node.Parent)
	}
	if s != nil && s.Flags&ast.SymbolFlagsAlias != 0 {
		s = r.s.checker.GetAliasedSymbol(s)
	}
	return s
}

func (r *tagScanReach) function(callee *ast.Node) *ast.Node {
	return tagScanFunctionDeclaration(r.symbol(callee))
}

func tagScanFunctionDeclaration(symbol *ast.Symbol) *ast.Node {
	if symbol != nil {
		if decl := symbol.ValueDeclaration; decl != nil && decl.Kind == ast.KindFunctionDeclaration && decl.Body() != nil {
			return decl
		}
		for _, decl := range symbol.Declarations {
			if decl.Kind == ast.KindFunctionDeclaration && decl.Body() != nil {
				return decl
			}
		}
	}
	return nil
}

func (r *tagScanReach) index(node *ast.Node) {
	switch node.Kind {
	case ast.KindWithStatement:
		r.dynamic = append(r.dynamic, node)
	case ast.KindExportSpecifier:
		if owner := tagScanFunctionDeclaration(r.s.checker.GetExportSpecifierLocalTargetSymbol(node)); owner != nil {
			r.escaped[owner] = true
		}
	case ast.KindCallExpression:
		callee := tagScanUnwrap(node.Expression())
		if callee.Kind == ast.KindIdentifier && callee.Text() == "eval" {
			r.dynamic = append(r.dynamic, node)
		}
		if owner := r.function(callee); owner != nil {
			r.calls[owner] = append(r.calls[owner], node)
		}
	case ast.KindReturnStatement:
		for owner := node.Parent; owner != nil; owner = owner.Parent {
			if ast.IsFunctionLike(owner) {
				r.returns[owner] = append(r.returns[owner], node.Expression())
				break
			}
		}
	case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
		if target := ast.GetAssignmentTarget(node); target != nil {
			if symbol := r.symbol(node); tagScanFunctionDeclaration(symbol) != nil {
				r.writes[symbol] = append(r.writes[symbol], tagScanWrite{site: target})
			}
		}
	case ast.KindIdentifier:
		if node.Text() == "arguments" {
			// A non-strict function can rebind a parameter through arguments.
			for owner := node.Parent; owner != nil; owner = owner.Parent {
				if ast.IsFunctionLike(owner) && owner.Kind != ast.KindArrowFunction {
					r.escaped[owner] = true
					r.usesArguments[owner] = true
					break
				}
			}
		}
		if target := ast.GetAssignmentTarget(node); target != nil {
			if symbol := r.symbol(node); symbol != nil {
				var source *ast.Node
				if target.Kind == ast.KindBinaryExpression {
					binary := target.AsBinaryExpression()
					if tagScanUnwrap(binary.Left) == node && (binary.OperatorToken.Kind == ast.KindEqualsToken ||
						ast.IsLogicalOrCoalescingAssignmentOperator(binary.OperatorToken.Kind)) {
						source = binary.Right
					}
				}
				r.writes[symbol] = append(r.writes[symbol], tagScanWrite{target, source})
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
		symbol := r.symbol(node)
		if symbol != nil && symbol.ValueDeclaration != nil && symbol.ValueDeclaration.Name() != node &&
			tagScanConstObject(symbol.ValueDeclaration) != nil {
			r.objectUses[symbol] = append(r.objectUses[symbol], node)
		}
		if owner := tagScanFunctionDeclaration(symbol); owner != nil {
			parent := node.Parent
			if parent.Kind == ast.KindFunctionDeclaration && parent.Name() == node {
				return
			}
			ref := node
			if parent.Kind == ast.KindPropertyAccessExpression && parent.Name() == node {
				ref = parent
			}
			for ref.Parent != nil && ref.Parent.Kind == ast.KindParenthesizedExpression {
				ref = ref.Parent
			}
			if ref.Parent == nil || ref.Parent.Kind != ast.KindCallExpression || ref.Parent.Expression() != ref {
				r.escaped[owner] = true
			}
		}
	}
}

// Only a local binding, initialized once to an object literal, is eligible
// for the field step. Exported objects can have uses outside the scan.
func tagScanConstObject(decl *ast.Node) *ast.Node {
	if decl.Kind != ast.KindVariableDeclaration || decl.Parent.Kind != ast.KindVariableDeclarationList ||
		decl.Parent.Flags&ast.NodeFlagsConst == 0 {
		return nil
	}
	init := tagScanUnwrap(decl.Initializer())
	if init == nil || init.Kind != ast.KindObjectLiteralExpression {
		return nil
	}
	for owner := decl.Parent; owner != nil; owner = owner.Parent {
		if ast.IsFunctionLike(owner) {
			return init
		}
	}
	return nil
}

// A spread is transparent for this field only when every possible literal
// source is known to omit it. A computed property can name it, regardless
// of which names the checker gives the spread's type.
func tagScanSpreadOmits(expr *ast.Node, name string) bool {
	expr = tagScanUnwrap(expr)
	if expr == nil {
		return false
	}
	switch expr.Kind {
	case ast.KindObjectLiteralExpression:
		for _, property := range expr.AsObjectLiteralExpression().Properties.Nodes {
			key := property.Name()
			if key == nil || !ast.IsPropertyNameLiteral(key) || key.Text() == name {
				return false
			}
		}
		return true
	case ast.KindConditionalExpression:
		branch := expr.AsConditionalExpression()
		return tagScanSpreadOmits(branch.WhenTrue, name) && tagScanSpreadOmits(branch.WhenFalse, name)
	case ast.KindBinaryExpression:
		binary := expr.AsBinaryExpression()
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
func tagScanUseAfterRead(decl, read, use *ast.Node) bool {
	owner := tagScanContainingFunction(read)
	if owner == nil || tagScanContainingFunction(decl) != owner ||
		tagScanContainingFunction(use) != owner || use.Pos() < read.End() {
		return false
	}
	for parent := read.Parent; parent != owner; parent = parent.Parent {
		switch parent.Kind {
		case ast.KindForStatement, ast.KindForInStatement, ast.KindForOfStatement, ast.KindWhileStatement, ast.KindDoStatement:
			// Check a loop shared with the use as well: when the binding
			// is outside that loop, later iterations still see it.
			if parent.Pos() <= decl.Pos() && decl.End() <= parent.End() ||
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
		if key == nil || (key.Kind != ast.KindIdentifier && key.Kind != ast.KindStringLiteral && key.Kind != ast.KindNumericLiteral) ||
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

func (r *tagScanReach) localField(read *ast.Node) *ast.Node {
	receiver := tagScanUnwrap(read.Expression())
	if receiver == nil || receiver.Kind != ast.KindIdentifier {
		return nil
	}
	symbol := r.symbol(receiver)
	if symbol == nil || symbol.ValueDeclaration == nil || len(symbol.Declarations) != 1 || len(r.writes[symbol]) != 0 {
		return nil
	}
	literal := tagScanConstObject(symbol.ValueDeclaration)
	if literal == nil {
		return nil
	}
	for _, use := range r.objectUses[symbol] {
		if tagScanUseAfterRead(symbol.ValueDeclaration, read, use) {
			continue
		}
		ref := use
		for ref.Parent != nil && isTagScanCalleeWrapper(ref.Parent, ref) {
			ref = ref.Parent
		}
		member := ref.Parent
		if member == nil {
			return nil
		}
		name := tagScanAccessName(member)
		if name == nil || member.Expression() != ref || tagScanOwnField(literal, name.Text()) == nil {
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

type tagScanWrite struct {
	site, source *ast.Node
}

type tagScanProducer struct {
	node *ast.Node
	why  string
}

type tagScanProjection struct {
	producers map[tagScanProducer]bool
	reach     *tagScanReach
	program   ir.Program
	locals    map[*ast.Symbol]ir.Read
	results   map[*ast.Node]ir.Read
}

const tagScanAllocationMarker = "tagged allocation"

func (r *tagScanReach) reason(node *ast.Node) (string, []tagScanProducer) {
	p := &tagScanProjection{reach: r, locals: map[*ast.Symbol]ir.Read{}, results: map[*ast.Node]ir.Read{}, producers: map[tagScanProducer]bool{}}
	p.local() // Local zero has no producer and represents an unknown source.
	query := p.local()
	p.assign(query, p.value(node))
	assignAllocationSites(&p.program)
	graph := newAllocationFlowGraph(&p.program)
	// The graph normally omits nullish values from its sites. A private
	// marker distinguishes a known nullish origin from an unseeded cycle.
	const noAllocation = 1
	graph.entry = func(value ir.Expression) int {
		switch value.(type) {
		case ir.Undefined, ir.Null:
			return noAllocation
		}
		return 0
	}
	got := graph.ReachingAllocations(query)
	records := graph.projectionIndex().records
	unknown := len(r.dynamic) != 0 || got.Unknown
	for _, site := range got.Sites {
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
		for _, site := range r.dynamic {
			p.unknown(site, "dynamic scope")
		}
		if len(p.producers) == 0 {
			p.unknown(node, "allocation graph has no tracked producer")
		}
		producers := make([]tagScanProducer, 0, len(p.producers))
		for producer := range p.producers {
			producers = append(producers, producer)
		}
		sort.Slice(producers, func(i, j int) bool {
			left, right := producers[i], producers[j]
			lf, rf := ast.GetSourceFileOfNode(left.node), ast.GetSourceFileOfNode(right.node)
			if lf != rf {
				return lf.FileName().AsString() < rf.FileName().AsString()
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

func (p *tagScanProjection) local() ir.Read {
	local := ir.Read{Local: len(p.program.Locals), Of: ir.Object}
	p.program.Locals = append(p.program.Locals, ir.Local{Type: ir.Object})
	return local
}

func (p *tagScanProjection) assign(local ir.Read, value ir.Expression) {
	p.program.Main = append(p.program.Main, ir.Assign{Local: local.Local, Value: value})
}

// Record the frontier without changing its representation in the graph.
func (p *tagScanProjection) unknown(node *ast.Node, why string) ir.Expression {
	if node != nil {
		p.producers[tagScanProducer{node, why}] = true
	}
	return ir.Read{}
}

func (p *tagScanProjection) value(node *ast.Node) ir.Expression {
	node = tagScanUnwrap(node)
	if node == nil {
		return ir.Read{}
	}
	switch node.Kind {
	case ast.KindNullKeyword:
		return ir.Null{}
	case ast.KindIdentifier:
		symbol := p.reach.symbol(node)
		if node.Text() == "undefined" && (symbol == nil || symbol == p.reach.s.checker.GetUndefinedSymbol() ||
			symbol.ValueDeclaration != nil && load.IsLibrary(ast.GetSourceFileOfNode(symbol.ValueDeclaration))) {
			return ir.Undefined{}
		}
		return p.binding(node, symbol)
	case ast.KindPropertyAccessExpression:
		if init := p.reach.localField(node); init != nil {
			return p.value(init)
		}
	case ast.KindObjectLiteralExpression, ast.KindNewExpression:
		if p.reach.tagged(node) {
			return ir.ObjectLiteral{Fields: []ir.Field{{Name: tagScanAllocationMarker, Value: ir.Null{}}}}
		}
		if node.Kind == ast.KindObjectLiteralExpression {
			typ := p.reach.s.checker.GetTypeAtLocation(node)
			if property := p.reach.s.checker.GetPropertyOfType(typ, p.reach.s.tag); property != nil &&
				!tagScanLiteralType(p.reach.s.checker.GetTypeOfSymbol(property)) {
				return p.unknown(node, "allocation tag is not a known literal")
			}
			unsupported := false
			for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
				if property.Kind == ast.KindSpreadAssignment || property.Name() != nil && property.Name().Kind == ast.KindComputedPropertyName {
					p.unknown(property, property.Kind.String())
					unsupported = true
				}
			}
			if unsupported {
				return ir.Read{}
			}
			return ir.ObjectLiteral{}
		}
	case ast.KindArrayLiteralExpression:
		return ir.ObjectLiteral{}
	case ast.KindConditionalExpression:
		branch := node.AsConditionalExpression()
		return ir.Conditional{WhenTrue: p.value(branch.WhenTrue), WhenNot: p.value(branch.WhenFalse)}
	case ast.KindBinaryExpression:
		binary := node.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindEqualsToken, ast.KindCommaToken:
			return p.value(binary.Right)
		case ast.KindBarBarToken, ast.KindAmpersandAmpersandToken, ast.KindQuestionQuestionToken,
			ast.KindBarBarEqualsToken, ast.KindAmpersandAmpersandEqualsToken, ast.KindQuestionQuestionEqualsToken:
			return ir.Conditional{WhenTrue: p.value(binary.Left), WhenNot: p.value(binary.Right)}
		}
	case ast.KindCallExpression:
		callee := tagScanUnwrap(node.Expression())
		args := node.Arguments()
		if name := tagScanAccessName(callee); name != nil && name.Text() == "create" &&
			len(args) == 1 && tagScanUnwrap(args[0]).Kind == ast.KindNullKeyword &&
			p.reach.s.builtinMember(callee, name) == "Object.create" {
			return ir.ObjectLiteral{}
		}
		if owner := p.reach.function(callee); owner != nil {
			if len(p.reach.writes[p.reach.symbol(callee)]) != 0 {
				return p.unknown(node, "callee binding is reassigned")
			}
			if reason := p.reach.untrackedReturn(owner); reason != "" {
				return p.unknown(node, reason)
			}
			if index, ok := p.reach.returnedParameter(owner, callee); ok && index < len(args) {
				// Spreads before or at the parameter can shift its argument.
				for _, arg := range args[:index+1] {
					if arg.Kind == ast.KindSpreadElement {
						return p.unknown(arg, "spread in call returning a parameter")
					}
				}
				return p.value(args[index])
			}
			return p.result(owner)
		}
	}
	return p.unknown(node, node.Kind.String())
}

func (r *tagScanReach) tagged(node *ast.Node) bool {
	if node.Kind == ast.KindNewExpression {
		callee := tagScanUnwrap(node.Expression())
		if owner := r.function(callee); owner != nil && owner.Name() != nil && closedKindDeclaresThis(owner) {
			switch owner.Name().Text() {
			case "Node", "Token", "Identifier":
				thisType := r.s.checker.GetTypeAtLocation(owner.Parameters()[0].Name())
				if prop := r.s.checker.GetPropertyOfType(thisType, r.s.tag); prop != nil &&
					r.s.tagBelongs(r.s.checker.GetTypeOfSymbol(prop)) {
					return true
				}
			}
		}
	}
	typ := r.s.checker.GetTypeAtLocation(node)
	members := []*checker.Type{typ}
	if typ.Flags()&checker.TypeFlagsUnion != 0 {
		members = typ.Types()
	}
	for _, member := range members {
		if property := r.s.checker.GetPropertyOfType(member, r.s.tag); property != nil &&
			r.s.tagBelongs(r.s.checker.GetTypeOfSymbol(property)) {
			return true
		}
	}
	return false
}

func (p *tagScanProjection) binding(reference *ast.Node, symbol *ast.Symbol) ir.Expression {
	if symbol == nil || symbol.ValueDeclaration == nil {
		return p.unknown(reference, "identifier without a resolved declaration")
	}
	if local, exists := p.locals[symbol]; exists {
		return local
	}
	local := p.local()
	p.locals[symbol] = local
	for _, write := range p.reach.writes[symbol] {
		if write.source == nil {
			p.assign(local, p.unknown(write.site, write.site.Kind.String()+" assignment target"))
		} else {
			p.assign(local, p.value(write.source))
		}
	}
	decl := symbol.ValueDeclaration
	switch decl.Kind {
	case ast.KindVariableDeclaration:
		list := decl.Parent
		statement := list.Parent
		switch {
		case decl.Initializer() != nil:
			p.assign(local, p.value(decl.Initializer()))
		case tagScanAmbient(decl):
			p.assign(local, p.unknown(decl, "ambient variable"))
		case list.Kind == ast.KindVariableDeclarationList && list.Flags&ast.NodeFlagsConst == 0:
			p.assign(local, ir.Undefined{})
		default:
			p.assign(local, p.unknown(decl, "variable without initializer"))
		}
		if (tagScanAmbient(decl) && decl.Initializer() != nil) || len(symbol.Declarations) != 1 ||
			statement.Kind == ast.KindForInStatement || statement.Kind == ast.KindForOfStatement ||
			statement.Kind == ast.KindVariableStatement && list.Flags&ast.NodeFlagsConst == 0 &&
				(statement.Parent.Kind == ast.KindSourceFile && !ast.IsExternalModule(ast.GetSourceFileOfNode(decl)) ||
					ast.HasSyntacticModifier(statement, ast.ModifierFlagsExport)) {
			p.assign(local, p.unknown(decl, "variable binding with untracked writes"))
		}
	case ast.KindParameter:
		p.parameter(local, decl)
	default:
		p.assign(local, p.unknown(decl, decl.Kind.String()))
	}
	return local
}

func (p *tagScanProjection) parameter(local ir.Read, decl *ast.Node) {
	owner := decl.Parent
	if owner.Kind != ast.KindFunctionDeclaration || owner.Body() == nil {
		p.assign(local, p.unknown(decl, "parameter of an unprojected callable"))
		return
	}
	i := 0
	for _, param := range owner.Parameters() {
		if param == decl {
			break
		}
		if param.Name() != nil && param.Name().Text() != "this" {
			i++
		}
	}
	if p.reach.escaped[owner] || tagFixedHasOutsideCallers(owner) ||
		decl.Name().Text() == "this" || decl.AsParameterDeclaration().DotDotDotToken != nil {
		p.assign(local, p.unknown(decl, "parameter with untracked callers or arguments"))
	}
	if len(p.reach.calls[owner]) == 0 && decl.Initializer() == nil {
		p.unknown(decl, "parameter without tracked arguments")
	}
	if init := decl.Initializer(); init != nil {
		p.assign(local, p.value(init))
	}
	for _, call := range p.reach.calls[owner] {
		args := call.Arguments()
		if i >= len(args) {
			p.assign(local, p.unknown(call, "call omits the projected argument"))
			continue
		}
		var value *ast.Node
		for j, arg := range args[:i+1] {
			if arg.Kind == ast.KindSpreadElement {
				p.unknown(arg, "spread argument")
				break
			}
			if j == i {
				value = arg
			}
		}
		p.assign(local, p.value(value))
	}
}

func (r *tagScanReach) untrackedReturn(owner *ast.Node) string {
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
func (r *tagScanReach) returnedParameter(owner, callee *ast.Node) (int, bool) {
	if r.untrackedReturn(owner) != "" || len(r.dynamic) != 0 ||
		len(r.writes[r.symbol(callee)]) != 0 || r.usesArguments[owner] {
		return 0, false
	}
	returns := r.returns[owner]
	if len(returns) == 0 {
		return 0, false
	}
	value := tagScanUnwrap(returns[0])
	if value == nil || value.Kind != ast.KindIdentifier {
		return 0, false
	}
	symbol := r.symbol(value)
	if symbol == nil || len(r.writes[symbol]) != 0 {
		return 0, false
	}
	for _, value := range returns[1:] {
		value = tagScanUnwrap(value)
		if value == nil || value.Kind != ast.KindIdentifier || r.symbol(value) != symbol {
			return 0, false
		}
	}
	index := 0
	for _, param := range owner.Parameters() {
		if param.Name().Text() == "this" {
			continue
		}
		if param.AsParameterDeclaration().DotDotDotToken != nil {
			return 0, false
		}
		if param == symbol.ValueDeclaration {
			return index, param.Initializer() == nil
		}
		index++
	}
	return 0, false
}

// Escapes affect parameter sources. A direct call to this body still has
// exactly the return expressions below as result producers.
func (p *tagScanProjection) result(owner *ast.Node) ir.Expression {
	if local, exists := p.results[owner]; exists {
		return local
	}
	local := p.local()
	p.results[owner] = local
	for _, result := range p.reach.returns[owner] {
		if result == nil {
			p.assign(local, p.unknown(owner.Name(), "function can return without a value"))
		} else {
			p.assign(local, p.value(result))
		}
	}
	return local
}
