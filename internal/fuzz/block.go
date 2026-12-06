package fuzz

// Block is a list of statements.
type Block struct {
	Statements []*Statement
}

func (*Block) isStatementChild() {
	// Only the type matters: it makes a block something a statement's @b can take.
}

func (block *Block) clone() *Block {
	result := &Block{Statements: make([]*Statement, len(block.Statements))}
	for index, statement := range block.Statements {
		result.Statements[index] = statement.clone()
	}
	return result
}
