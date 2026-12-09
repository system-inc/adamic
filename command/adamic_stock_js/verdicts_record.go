package main

// verdictsRecord is what --json prints: the typescript the emits were made with, how many sources were transpiled,
// and each adapter's verdict, in order.
type verdictsRecord struct {
	TypeScript string          `json:"typescript"`
	Transpiled int             `json:"transpiled"`
	Adapters   []verdictRecord `json:"adapters"`
}
