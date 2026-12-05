package fuzz

import "strings"

// Statement is one statement: literal text, child expressions and nested blocks, in order.
type Statement struct {
	Parts []StatementPart
}

func (statement *Statement) write(builder *strings.Builder, depth int) {
	builder.WriteString(strings.Repeat("\t", depth))
	for _, part := range statement.Parts {
		switch {
		case part.Expression != nil:
			part.Expression.write(builder)
		case part.Block != nil:
			builder.WriteString("{\n")
			for _, inner := range part.Block.Statements {
				inner.write(builder, depth+1)
			}
			builder.WriteString(strings.Repeat("\t", depth))
			builder.WriteString("}")
		default:
			builder.WriteString(part.Text)
		}
	}
	builder.WriteString("\n")
}

func (statement *Statement) clone() *Statement {
	result := &Statement{Parts: make([]StatementPart, len(statement.Parts))}
	for index, part := range statement.Parts {
		result.Parts[index] = StatementPart{Text: part.Text}
		if part.Expression != nil {
			result.Parts[index].Expression = part.Expression.clone()
		}
		if part.Block != nil {
			result.Parts[index].Block = part.Block.clone()
		}
	}
	return result
}
