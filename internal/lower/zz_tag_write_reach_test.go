package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// The measurement accepts checker programs that cannot be lowered as a whole.
// Project the receiver's allocation and binding edges into a private IR program.
// As with the copied IR used by lowering's reach checks, numbering it cannot
// affect lowering. Unsupported producers are reads with no tracked source.
type tagScanReach struct {
	s       *tagWriteScanner
	writes  map[*ast.Symbol][]*ast.Node
	calls   map[*ast.Node][]*ast.Node
	returns map[*ast.Node][]*ast.Node
	escaped map[*ast.Node]bool
	dynamic bool
}

func newTagScanReach(s *tagWriteScanner) *tagScanReach {
	r := &tagScanReach{
		s: s, writes: map[*ast.Symbol][]*ast.Node{}, calls: map[*ast.Node][]*ast.Node{},
		returns: map[*ast.Node][]*ast.Node{}, escaped: map[*ast.Node]bool{},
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
		r.dynamic = true
	case ast.KindExportSpecifier:
		if owner := tagScanFunctionDeclaration(r.s.checker.GetExportSpecifierLocalTargetSymbol(node)); owner != nil {
			r.escaped[owner] = true
		}
	case ast.KindCallExpression:
		callee := tagScanUnwrap(node.Expression())
		if callee.Kind == ast.KindIdentifier && callee.Text() == "eval" {
			r.dynamic = true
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
	case ast.KindIdentifier:
		if node.Text() == "arguments" {
			// A non-strict function can rebind a parameter through arguments.
			for owner := node.Parent; owner != nil; owner = owner.Parent {
				if ast.IsFunctionLike(owner) && owner.Kind != ast.KindArrowFunction {
					r.escaped[owner] = true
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
				r.writes[symbol] = append(r.writes[symbol], source)
			}
		}
		if ast.IsPartOfTypeNode(node) || node.Parent.Kind == ast.KindTypeQuery {
			return
		}
		if owner := r.function(node); owner != nil {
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

type tagScanProjection struct {
	reach   *tagScanReach
	program ir.Program
	locals  map[*ast.Symbol]ir.Read
	results map[*ast.Node]ir.Read
}

const tagScanAllocationMarker = "tagged allocation"

func (r *tagScanReach) reason(node *ast.Node) string {
	p := &tagScanProjection{reach: r, locals: map[*ast.Symbol]ir.Read{}, results: map[*ast.Node]ir.Read{}}
	p.local() // Local zero has no producer and represents an unknown source.
	query := p.local()
	p.assign(query, p.value(node))
	assignAllocationSites(&p.program)
	graph := newAllocationFlowGraph(&p.program)
	got := graph.ReachingAllocations(query)
	records := graph.projectionIndex().records
	unknown := r.dynamic || got.Unknown
	for _, site := range got.Sites {
		literal, found := records[site]
		if !found {
			unknown = true
		} else if len(literal.Fields) != 0 && literal.Fields[0].Name == tagScanAllocationMarker {
			return "tagged allocation reaches receiver"
		}
	}
	if unknown {
		return "reach unknown"
	}
	return "no tagged allocation reaches"
}

func (p *tagScanProjection) local() ir.Read {
	local := ir.Read{Local: len(p.program.Locals), Of: ir.Object}
	p.program.Locals = append(p.program.Locals, ir.Local{Type: ir.Object})
	return local
}

func (p *tagScanProjection) assign(local ir.Read, value ir.Expression) {
	p.program.Main = append(p.program.Main, ir.Assign{Local: local.Local, Value: value})
}

func (p *tagScanProjection) value(node *ast.Node) ir.Expression {
	node = tagScanUnwrap(node)
	if node == nil {
		return ir.Read{}
	}
	switch node.Kind {
	case ast.KindIdentifier:
		return p.binding(p.reach.symbol(node))
	case ast.KindObjectLiteralExpression, ast.KindNewExpression:
		if p.reach.tagged(node) {
			return ir.ObjectLiteral{Fields: []ir.Field{{Name: tagScanAllocationMarker, Value: ir.Null{}}}}
		}
		if node.Kind == ast.KindObjectLiteralExpression {
			for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
				if property.Kind == ast.KindSpreadAssignment || property.Name() != nil && property.Name().Kind == ast.KindComputedPropertyName {
					return ir.Read{}
				}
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
		case ast.KindBarBarToken, ast.KindAmpersandAmpersandToken, ast.KindQuestionQuestionToken:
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
			return p.result(owner)
		}
	}
	return ir.Read{}
}

func (r *tagScanReach) tagged(node *ast.Node) bool {
	if node.Kind == ast.KindNewExpression {
		callee := tagScanUnwrap(node.Expression())
		if owner := r.function(callee); owner != nil && owner.Name() != nil && closedKindDeclaresThis(owner) {
			switch owner.Name().Text() {
			case "Node", "Token", "Identifier":
				return true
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
			tagScanLiteralType(r.s.checker.GetTypeOfSymbol(property)) {
			return true
		}
	}
	return false
}

func (p *tagScanProjection) binding(symbol *ast.Symbol) ir.Expression {
	if symbol == nil || symbol.ValueDeclaration == nil {
		return ir.Read{}
	}
	if local, exists := p.locals[symbol]; exists {
		return local
	}
	local := p.local()
	p.locals[symbol] = local
	for _, write := range p.reach.writes[symbol] {
		p.assign(local, p.value(write))
	}
	decl := symbol.ValueDeclaration
	switch decl.Kind {
	case ast.KindVariableDeclaration:
		p.assign(local, p.value(decl.Initializer()))
		list := decl.Parent
		statement := list.Parent
		if tagScanAmbient(decl) || len(symbol.Declarations) != 1 ||
			statement.Kind == ast.KindForInStatement || statement.Kind == ast.KindForOfStatement ||
			statement.Kind == ast.KindVariableStatement && list.Flags&ast.NodeFlagsConst == 0 &&
				(statement.Parent.Kind == ast.KindSourceFile && !ast.IsExternalModule(ast.GetSourceFileOfNode(decl)) ||
					ast.HasSyntacticModifier(statement, ast.ModifierFlagsExport)) {
			p.assign(local, ir.Read{})
		}
	case ast.KindParameter:
		p.parameter(local, decl)
	default:
		p.assign(local, ir.Read{})
	}
	return local
}

func (p *tagScanProjection) parameter(local ir.Read, decl *ast.Node) {
	owner := decl.Parent
	if owner.Kind != ast.KindFunctionDeclaration || owner.Body() == nil {
		p.assign(local, ir.Read{})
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
	if p.reach.escaped[owner] || ast.HasSyntacticModifier(owner, ast.ModifierFlagsExport|ast.ModifierFlagsDefault) ||
		(owner.Parent.Kind == ast.KindSourceFile && !ast.IsExternalModule(ast.GetSourceFileOfNode(owner))) ||
		decl.Name().Text() == "this" || decl.AsParameterDeclaration().DotDotDotToken != nil {
		p.assign(local, ir.Read{})
	}
	if init := decl.Initializer(); init != nil {
		p.assign(local, p.value(init))
	}
	for _, call := range p.reach.calls[owner] {
		args := call.Arguments()
		if i >= len(args) {
			p.assign(local, ir.Read{})
			continue
		}
		var value *ast.Node
		for j, arg := range args[:i+1] {
			if arg.Kind == ast.KindSpreadElement {
				break
			}
			if j == i {
				value = arg
			}
		}
		p.assign(local, p.value(value))
	}
}

func (p *tagScanProjection) result(owner *ast.Node) ir.Expression {
	if local, exists := p.results[owner]; exists {
		return local
	}
	local := p.local()
	p.results[owner] = local
	for _, result := range p.reach.returns[owner] {
		p.assign(local, p.value(result))
	}
	body := owner.Body().AsBlock().Statements.Nodes
	if len(body) == 0 || body[len(body)-1].Kind != ast.KindReturnStatement ||
		p.reach.escaped[owner] || ast.HasSyntacticModifier(owner, ast.ModifierFlagsAsync) || generatorDeclaration(owner) {
		p.assign(local, ir.Read{})
	}
	return local
}
