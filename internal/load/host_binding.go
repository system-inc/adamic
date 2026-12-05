package load

// HostBinding is one row of the table.
type HostBinding struct {
	Name        string                 `json:"name"`
	Declaration HostBindingDeclaration `json:"declaration"`
	Node        HostBindingNode        `json:"node"`
	Native      HostBindingColumn      `json:"native"`
	JavaScript  HostBindingColumn      `json:"javascript"`
	Wasm32      HostBindingColumn      `json:"wasm32"`
	Model       HostBindingModel       `json:"model"`
	// Divergence names a ruled backend divergence (internal/oracle's ruledBackendDivergences) under
	// which a column may differ from Node; it is empty for every row today.
	Divergence string `json:"divergence"`
	Ruling     string `json:"ruling"`
}

// Targets are the row's three columns, in the table's order: native, javascript and wasm32.
func (binding HostBinding) Targets() []HostBindingTarget {
	return []HostBindingTarget{
		{"native", binding.Native},
		{"javascript", binding.JavaScript},
		{"wasm32", binding.Wasm32},
	}
}
