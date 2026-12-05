package generate

type nativeType struct {
	tag, adamic, cType, header string
	reference                  *definition
	nullable                   bool
	// A block's parameters, what Apple hands the closure; their types are imports too.
	members []nativeType
	// hidden is a target whose action argument carries it: the two are one closure.
	hidden bool
}

// references are the bound types a native type names, its own and a block's members'.
func (nativeType nativeType) references() []*definition {
	references := []*definition{}
	if nativeType.reference != nil {
		references = append(references, nativeType.reference)
	}
	for _, member := range nativeType.members {
		references = append(references, member.references()...)
	}
	return references
}
