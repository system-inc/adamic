// Package fuzz generates random valid Adamic 0.1 programs, runs each the three ways the oracle does
// (its source on Node, native under ASan and UBSan, the JavaScript backend on Node), and shrinks any
// disagreement or sanitizer finding to a minimal program by delta debugging.
//
// Programs are trees rather than text, so the shrinker can remove a statement or replace an
// expression with a simpler one of the same type and print the result again.
package fuzz

import "strings"

// Type is what an expression evaluates to, as far as the generator needs to know: enough to put a
// value only where the checker will accept it, and to swap one expression for another in shrinking.
type Type string

const (
	Number       Type = "number"
	String       Type = "string"
	Boolean      Type = "boolean"
	NumberArray  Type = "number[]"
	StringArray  Type = "string[]"
	NumberMap    Type = "Map<string, number>"
	NumberKeyMap Type = "Map<number, number>"
	NumberSet    Type = "Set<number>"
	// Other is any type the shrinker never substitutes: a closure, a class instance, a holder object.
	Other Type = ""
)

// Part is literal text or a child expression.
type Part struct {
	Text       string
	Expression *Expression
}

// StatementPart is literal text, an expression, or a block printed indented between braces.
type StatementPart struct {
	Text       string
	Expression *Expression
	Block      *Block
}

// Program is a whole generated program: the order of its statements is the order it runs in.
// Refusal names an expected failure of shareability, purity or task ownership.
// Part 1 matches a substring; moves match the complete message and RefusalFix.
type Program struct {
	Block   Block
	Refusal string
	// RefusalFix makes a move refusal exact; ordinary parallel refusals remain substrings.
	RefusalFix string
	// Feature records a focused family for reproducing a shrunk finding.
	Feature string
}

// text makes an expression of literal text alone.
func text(valueType Type, value string) *Expression {
	return &Expression{Type: valueType, Parts: []Part{{Text: value}}}
}

// compose makes an expression from a format where each @e takes the next child in order.
func compose(valueType Type, format string, children ...*Expression) *Expression {
	expression := &Expression{Type: valueType}
	pieces := strings.Split(format, "@e")
	if len(pieces) != len(children)+1 {
		// Invariant: every format is a constant in this package's generator, written with one @e per child it is
		// handed.
		panic("fuzz: format " + format + " doesn't take as many children as it was given")
	}
	for index, piece := range pieces {
		if piece != "" {
			expression.Parts = append(expression.Parts, Part{Text: piece})
		}
		if index < len(children) {
			expression.Parts = append(expression.Parts, Part{Expression: children[index]})
		}
	}
	return expression
}

// statementChild is what a statement format's @e or @b takes: an *Expression or a *Block.
type statementChild interface {
	isStatementChild()
}

// statement makes a statement from a format where @e takes the next expression and @b the next
// block, each in order.
func statement(format string, children ...statementChild) *Statement {
	result := &Statement{}
	rest := format
	next := 0
	for {
		index := strings.IndexByte(rest, '@')
		if index < 0 || index+1 >= len(rest) {
			break
		}
		if rest[index+1] != 'e' && rest[index+1] != 'b' {
			// Invariant: every format is a constant in this package's generator, which writes @ only as @e or @b.
			panic("fuzz: format " + format + " has an @ that isn't @e or @b")
		}
		if index > 0 {
			result.Parts = append(result.Parts, StatementPart{Text: rest[:index]})
		}
		switch child := children[next].(type) {
		case *Expression:
			result.Parts = append(result.Parts, StatementPart{Expression: child})
		case *Block:
			result.Parts = append(result.Parts, StatementPart{Block: child})
		default:
			// Invariant: only *Expression and *Block are statement children, and the generator never hands a nil.
			panic("fuzz: a statement's child must be an expression or a block")
		}
		next++
		rest = rest[index+2:]
	}
	if next != len(children) {
		// Invariant: every format is a constant in this package's generator, written with one @e or @b per child
		// it is handed.
		panic("fuzz: format " + format + " doesn't take as many children as it was given")
	}
	if rest != "" {
		result.Parts = append(result.Parts, StatementPart{Text: rest})
	}
	return result
}

// Source prints the program as Adamic source.
func (program *Program) Source() string {
	var builder strings.Builder
	for _, statement := range program.Block.Statements {
		statement.write(&builder, 0)
	}
	return builder.String()
}

// Clone copies a program deeply, so the shrinker can change a candidate without touching the original.
func (program *Program) Clone() *Program {
	return &Program{
		Block:      *program.Block.clone(),
		Refusal:    program.Refusal,
		RefusalFix: program.RefusalFix,
		Feature:    program.Feature,
	}
}
