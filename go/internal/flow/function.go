package flow

import (
	"fmt"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Function is one IR function (or the program's top level) as a control-flow graph.
type Function struct {
	// Name is the IR function's name, or "main" for the top level, for reading only.
	Name string

	// Program is the IR program the function is from: its locals' types, and the statements its
	// instructions point back at.
	Program *ir.Program

	// Parameters are the parameters the graph tracks, in order, defined on entry.
	Parameters []Place

	// Entry is the block control begins at.
	Entry BlockId

	// Blocks are the basic blocks, in reverse postorder after Finalize.
	Blocks []*BasicBlock

	// Instructions is the flat instruction table. Blocks hold indices into it.
	Instructions []*Instruction

	// Identifiers names every value. Indexed by IdentifierId.
	Identifiers []*Identifier

	blocksById map[BlockId]*BasicBlock
	nextBlock  BlockId
}

// NewBlock appends a block and returns it.
func (function *Function) NewBlock() *BasicBlock {
	block := &BasicBlock{Id: function.nextBlock}
	function.nextBlock++
	function.Blocks = append(function.Blocks, block)
	function.blocksById[block.Id] = block
	return block
}

// Block returns the block with the given id, and false for one that isn't there (InvalidBlock, or
// one Finalize removed as unreachable).
func (function *Function) Block(id BlockId) (*BasicBlock, bool) {
	block, ok := function.blocksById[id]
	return block, ok
}

// NewIdentifier mints a new value of a variable.
func (function *Function) NewIdentifier(name string, declaration DeclarationId) *Identifier {
	identifier := &Identifier{Id: IdentifierId(len(function.Identifiers)), Declaration: declaration, Name: name}
	function.Identifiers = append(function.Identifiers, identifier)
	return identifier
}

// AddInstruction appends an instruction to the table, with its Id set to where it stands there, and to
// the end of the function's block with blockId, and returns the instruction as the table holds it.
func (function *Function) AddInstruction(blockId BlockId, instruction Instruction) *Instruction {
	block, ok := function.blocksById[blockId]
	if !ok {
		// Invariant: a builder adds only to a block NewBlock made, and nothing removes one until Finalize.
		panic(fmt.Sprintf("flow: adding an instruction to bb%d, which isn't a block of %s", blockId, function.Name))
	}
	added := instruction
	added.Id = InstructionId(len(function.Instructions))
	function.Instructions = append(function.Instructions, &added)
	block.Instructions = append(block.Instructions, added.Id)
	return &added
}

// PlaceString renders a place as its variable's name and its value's id.
func (function *Function) PlaceString(place Place) string {
	identifier := function.Identifiers[place.Identifier]
	return fmt.Sprintf("%s$%d", identifier.Name, identifier.Id)
}
