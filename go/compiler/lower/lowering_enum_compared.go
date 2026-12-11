package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// enumComparedMember is whether the program's own comparison proves node, a read of a const local whose
// declared type is the whole open numeric enum identity, one of the members slot takes, where it's
// written (Adamic's ruling of Nov 19 on #snypn8c, c3). tsc's parser writes token() into a slot of a few
// members after a case chain or an === test (parser.ts:4754, 8417, 8701). Only a const local is taken,
// so nothing writes it between the comparison and the write. The checker's narrowed type at the read is
// never trusted: over an open enum it can't tell `!==` exclusion, which leaves any other number in, from
// a comparison, which names the member. So the proof is read off the program's own syntax: the
// comparisons that guard the read (comparedMembers), each member they name fitting the slot.
func (lowering *lowering) enumComparedMember(node *ast.Node, identity *ast.Symbol, slot *checker.Type) bool {
	unwrapped := ast.SkipParentheses(node)
	if !ast.IsIdentifier(unwrapped) {
		return false
	}
	// A shorthand's name is the property to the checker; the proof belongs to the local it reads.
	symbol := lowering.valueSymbol(unwrapped)
	if symbol == nil || symbol.ValueDeclaration() == nil {
		return false
	}
	if symbol.ValueDeclaration().Kind != ast.KindVariableDeclaration ||
		symbol.ValueDeclaration().Parent.Flags&ast.NodeFlagsConst == 0 {
		return false
	}
	members := lowering.comparedMembers(unwrapped, symbol, identity)
	if members == nil {
		return false
	}
	for _, member := range members {
		if !lowering.checker.IsTypeAssignableTo(member, slot) {
			return false
		}
	}
	return true
}

// comparedMembers is the members of identity the innermost comparison guarding node proves symbol holds
// there, or nil for none. The walk goes up from the read and takes the first proof it meets: an if's
// then-branch, a conditional's true arm or an && right operand whose test proves a set, or a case clause
// of a switch over symbol itself. A branch reached where its test failed (an else, a false arm, an &&
// left operand, an || operand) proves nothing, and the walk stops there. So does a function boundary: a
// function made in a branch runs when it's called, not where it's written, and this proof reads only the
// straight path from the test to the write. A class body is such a boundary too, since its field
// initializers run in its constructor. Proofs from several levels are never combined.
func (lowering *lowering) comparedMembers(node *ast.Node, symbol, identity *ast.Symbol) []*checker.Type {
	for child, parent := node, node.Parent; parent != nil; child, parent = parent, parent.Parent {
		if ast.IsFunctionLikeOrClassStaticBlockDeclaration(parent) || ast.IsClassLike(parent) {
			return nil
		}
		switch parent.Kind {
		case ast.KindIfStatement:
			statement := parent.AsIfStatement()
			if child == statement.ElseStatement {
				return nil
			}
			if child == statement.ThenStatement {
				if members := lowering.provedMembers(statement.Expression, symbol, identity); members != nil {
					return members
				}
			}
		case ast.KindConditionalExpression:
			conditional := parent.AsConditionalExpression()
			if child == conditional.WhenFalse {
				return nil
			}
			if child == conditional.WhenTrue {
				if members := lowering.provedMembers(conditional.Condition, symbol, identity); members != nil {
					return members
				}
			}
		case ast.KindBinaryExpression:
			binary := parent.AsBinaryExpression()
			switch binary.OperatorToken.Kind {
			case ast.KindBarBarToken:
				return nil
			case ast.KindAmpersandAmpersandToken:
				if child == binary.Left {
					return nil
				}
				if members := lowering.provedMembers(binary.Left, symbol, identity); members != nil {
					return members
				}
			}
		case ast.KindCaseClause, ast.KindDefaultClause:
			switchStatement := parent.Parent.Parent
			read := ast.SkipParentheses(switchStatement.AsSwitchStatement().Expression)
			if ast.IsIdentifier(read) && lowering.valueSymbol(read) == symbol {
				return lowering.caseMembers(child, parent, identity)
			}
		}
	}
	return nil
}

// caseMembers is the members a switch over the value proves where child sits in clause: that clause's
// member and those of the clauses with no statements of their own right before it, which reach it only by
// falling through with nothing between. A default proves nothing over an open enum, which holds any
// number, and a clause before with statements may fall through with another value still in hand, so
// either one ends the proof with nil, as does a read in the case's own expression or a case that isn't
// one of identity's members.
func (lowering *lowering) caseMembers(child, clause *ast.Node, identity *ast.Symbol) []*checker.Type {
	if clause.Kind == ast.KindDefaultClause || child == clause.AsCaseClause().Expression {
		return nil
	}
	clauses := clause.Parent.AsCaseBlock().Clauses.Nodes
	position := slices.Index(clauses, clause)
	var members []*checker.Type
	for index := position; index >= 0; index-- {
		if clauses[index].Kind == ast.KindDefaultClause {
			return nil
		}
		if index < position && len(clauses[index].CaseOrDefaultClauseData().Statements.Nodes) != 0 {
			return nil
		}
		member := lowering.identityMember(clauses[index].AsCaseClause().Expression, identity)
		if member == nil {
			return nil
		}
		members = append(members, member)
	}
	return members
}

// provedMembers is the set of identity's members a condition proves symbol holds where it's true, or nil
// where it proves nothing. `x === M` and `x == M`, either way round, prove M. `a || b` proves the union of
// both, and nothing when either side proves nothing. `a && b` proves what either side proves, both
// intersected where both do. Anything else proves nothing: `!==` and `!=` leave every other number in, and
// a call, a predicate and `!` are held for a later ruling.
func (lowering *lowering) provedMembers(condition *ast.Node, symbol, identity *ast.Symbol) []*checker.Type {
	unwrapped := ast.SkipParentheses(condition)
	if unwrapped.Kind != ast.KindBinaryExpression {
		return nil
	}
	binary := unwrapped.AsBinaryExpression()
	switch binary.OperatorToken.Kind {
	case ast.KindEqualsEqualsEqualsToken, ast.KindEqualsEqualsToken:
		if member := lowering.comparedMember(binary.Left, binary.Right, symbol, identity); member != nil {
			return []*checker.Type{member}
		}
		if member := lowering.comparedMember(binary.Right, binary.Left, symbol, identity); member != nil {
			return []*checker.Type{member}
		}
	case ast.KindBarBarToken:
		left := lowering.provedMembers(binary.Left, symbol, identity)
		right := lowering.provedMembers(binary.Right, symbol, identity)
		if left != nil && right != nil {
			return slices.Concat(left, right)
		}
	case ast.KindAmpersandAmpersandToken:
		left := lowering.provedMembers(binary.Left, symbol, identity)
		right := lowering.provedMembers(binary.Right, symbol, identity)
		if left == nil {
			return right
		}
		if right == nil {
			return left
		}
		// Both sides hold at once, so only a member both name can be there. An empty intersection proves
		// nothing, never "a branch that never runs": over an open enum two members can share a value, as A
		// and B do in `enum K { A = 1, B = 1, C = 2 }`, where `t === K.A && t === K.B` holds for 1. The
		// checker gives such members one type (getEnumLiteralType keys it by enum and value), so they
		// intersect here, but an empty set would fit any slot, K.C's included, so it's refused, not trusted.
		var both []*checker.Type
		for _, member := range left {
			if slices.Contains(right, member) {
				both = append(both, member)
			}
		}
		return both
	}
	return nil
}

// comparedMember is the member a comparison's member side names, when its other side reads symbol and the
// member is one of identity's.
func (lowering *lowering) comparedMember(read, member *ast.Node, symbol, identity *ast.Symbol) *checker.Type {
	unwrapped := ast.SkipParentheses(read)
	if !ast.IsIdentifier(unwrapped) || lowering.valueSymbol(unwrapped) != symbol {
		return nil
	}
	return lowering.identityMember(member, identity)
}

// identityMember is the type of the member node reads, when it's one of identity's, as enumMemberOrigin
// asks it.
func (lowering *lowering) identityMember(node *ast.Node, identity *ast.Symbol) *checker.Type {
	if node == nil {
		return nil
	}
	declaration := lowering.enumMember(node)
	if declaration == nil || lowering.symbol(declaration.Parent.Name()) != identity {
		return nil
	}
	return lowering.checker.GetTypeAtLocation(ast.SkipParentheses(node))
}
