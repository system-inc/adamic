package lower

import (
	"sort"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// FactoryCompletion is a bounded source proof, not an instruction or a runtime
// type certificate. Lowering must retain checks until layout and provenance are
// available. Unknown control flow deliberately clears every proof.
type FactoryCompletion struct {
	Required     []string
	BeforeEscape map[string]bool
	Escapes      []FactoryEscape
	Reads        []FactoryRead
	Unknown      bool
}

type FactoryEscape struct {
	Node    *ast.Node
	Missing []string
}

func (completion FactoryCompletion) Proven(field string) bool {
	return !completion.Unknown && len(completion.Escapes) > 0 && completion.BeforeEscape[field]
}

// FactoryRead preserves the state at the read, independently of a later completed return.
type FactoryRead struct {
	Node    *ast.Node
	Field   string
	Checked bool
}

type factoryState struct {
	aliases           map[*ast.Symbol]bool
	written           map[string]bool
	allocated, active bool
	escaped           bool
}

// AnalyzeFactory follows one local literal allocation, typed writes, symbol
// aliases, straight-line blocks and if joins. Opaque calls can expose captured
// aliases even without an explicit argument. Helpers, loops, multiple allocations,
// closures and computed writes remain Unknown. No asserted type proves a write.
func AnalyzeFactory(factory *ast.Node, target *checker.Type, typeChecker *checker.Checker) FactoryCompletion {
	analysis := factoryAnalysis{
		checker: typeChecker,
		fields:  map[string]*checker.Type{},
		result:  FactoryCompletion{BeforeEscape: map[string]bool{}},
	}
	for _, field := range typeChecker.GetPropertiesOfType(target) {
		if field.Flags()&ast.SymbolFlagsOptional == 0 {
			analysis.fields[field.Name()] = typeChecker.GetTypeOfSymbol(field)
			analysis.result.Required = append(analysis.result.Required, field.Name())
			analysis.result.BeforeEscape[field.Name()] = true
		}
	}
	sort.Strings(analysis.result.Required)
	if factory.Body() == nil || factory.Body().Kind != ast.KindBlock {
		analysis.result.Unknown = true
		return analysis.result
	}
	state := factoryState{aliases: map[*ast.Symbol]bool{}, written: map[string]bool{}, active: true}
	analysis.statement(factory.Body(), &state)
	if state.active || !state.allocated || len(analysis.result.Escapes) == 0 {
		analysis.result.Unknown = true
	}
	return analysis.result
}

func cloneFactoryState(state factoryState) factoryState {
	clone := factoryState{
		aliases:   map[*ast.Symbol]bool{},
		written:   map[string]bool{},
		allocated: state.allocated,
		active:    state.active,
		escaped:   state.escaped,
	}
	for key, value := range state.aliases {
		clone.aliases[key] = value
	}
	for key, value := range state.written {
		clone.written[key] = value
	}
	return clone
}

// Look at initializer types, never an asserted/contextual interface as evidence of payload.
func interfaceLiteralFields(node *ast.Node) (map[string]*ast.Node, bool) {
	fields := map[string]*ast.Node{}
	for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind != ast.KindPropertyAssignment && property.Kind != ast.KindShorthandPropertyAssignment {
			return nil, false
		}
		name := property.Name()
		if name == nil || (name.Kind != ast.KindIdentifier && name.Kind != ast.KindStringLiteral) {
			return nil, false
		}
		value := name
		if property.Kind == ast.KindPropertyAssignment {
			value = property.AsPropertyAssignment().Initializer
		}
		fields[name.Text()] = value
	}
	return fields, true
}
