package fuzz

// programTree is a generated program as the shrinker sees it: the lists are its blocks, the
// compounds the statements that hold blocks, and the expressions every one but a literal or a value
// of a type the generator doesn't substitute.
type programTree struct {
	program *Program
}

func (tree *programTree) Source() string { return tree.program.Source() }

func (tree *programTree) Lists() int { return len(blocksOf(tree.program)) }

func (tree *programTree) Items(list int) int { return len(blocksOf(tree.program)[list].Statements) }

func (tree *programTree) Without(list, start, end int) Reducible {
	copied := tree.program.Clone()
	block := blocksOf(copied)[list]
	block.Statements = append(append([]*Statement{}, block.Statements[:start]...), block.Statements[end:]...)
	return &programTree{program: copied}
}

func (tree *programTree) Compounds() int { return len(compoundsOf(tree.program)) }

func (tree *programTree) Inlined(index int) []Reducible {
	where := compoundsOf(tree.program)[index]
	var candidates []Reducible
	for part := range blocksOf(tree.program)[where.block].Statements[where.statement].Parts {
		copied := tree.program.Clone()
		block := blocksOf(copied)[where.block]
		statement := block.Statements[where.statement]
		if statement.Parts[part].Block == nil {
			continue
		}
		block.Statements = append(append(
			append([]*Statement{}, block.Statements[:where.statement]...),
			statement.Parts[part].Block.Statements...,
		), block.Statements[where.statement+1:]...)
		candidates = append(candidates, &programTree{program: copied})
	}
	return candidates
}

func (tree *programTree) Expressions() int { return len(slotsOf(tree.program)) }

func (tree *programTree) Simpler(index int) []Reducible {
	original := *slotsOf(tree.program)[index]
	if original.Type == Other || isLiteral(original) {
		return nil
	}
	replacements := []*Expression{simplest(original.Type)}
	for _, part := range original.Parts {
		if part.Expression != nil && part.Expression.Type == original.Type {
			replacements = append(replacements, part.Expression)
		}
	}
	var candidates []Reducible
	for which, replacement := range replacements {
		if replacement == nil {
			continue
		}
		copied := tree.program.Clone()
		slot := slotsOf(copied)[index]
		if which == 0 {
			*slot = replacement
		} else {
			// The same child, in the copy.
			for _, part := range (*slot).Parts {
				if part.Expression != nil && part.Expression.Type == original.Type {
					which--
					if which == 0 {
						*slot = part.Expression
						break
					}
				}
			}
		}
		candidates = append(candidates, &programTree{program: copied})
	}
	return candidates
}
