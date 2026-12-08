package gate

// Inputs are what a step reads, declared for a listing to key the step on, so a unit is run again only when one of
// them moves. They are run.py's phaseInputs in the words its listing prints: packages and paths at the candidate, and
// whether the base's tree is read beside them, since a step that reads the base can't be vouched for by a witness of
// the candidate alone.
type Inputs struct {
	// Packages are the packages whose go list -deps closure the step reads, as go list names them: import paths, or a
	// pattern such as `./...`, which the listing's reader expands with its own go list at the checkout it keys.
	Packages []string `json:"packages"`
	// Paths are globs of the tree's paths the step reads, "." for the whole tree.
	Paths []string `json:"paths"`
	// ReadsBase says the step reads the base's tree beside the candidate's.
	ReadsBase bool `json:"readsBase"`
	// Note says in words what the step reads, where Paths are wider than that.
	Note string `json:"note,omitempty"`
}
