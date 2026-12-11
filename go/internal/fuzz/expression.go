package fuzz

import "strings"

// Expression is one node of an expression tree. Its text is Parts in order, each either literal text
// or a child expression, so a child can be replaced and the whole printed again.
type Expression struct {
	Type  Type
	Parts []Part
}

func (*Expression) isStatementChild() {
	// Only the type matters: it makes an expression something a statement's @e can take.
}

func (expression *Expression) write(builder *strings.Builder) {
	for _, part := range expression.Parts {
		if part.Expression != nil {
			part.Expression.write(builder)
		} else {
			builder.WriteString(part.Text)
		}
	}
}

// String prints one expression.
func (expression *Expression) String() string {
	var builder strings.Builder
	expression.write(&builder)
	return builder.String()
}

func (expression *Expression) clone() *Expression {
	result := &Expression{Type: expression.Type, Parts: make([]Part, len(expression.Parts))}
	for index, part := range expression.Parts {
		result.Parts[index] = Part{Text: part.Text}
		if part.Expression != nil {
			result.Parts[index].Expression = part.Expression.clone()
		}
	}
	return result
}
