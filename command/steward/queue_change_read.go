package main

// queueChangeRead is what the Queue answers a read of one change, `GET /changes/<id>` (loom source/Queue.ts, as ahra's
// LoomWireChangeSchema reads it): the change's record as it was submitted, its state, its place in line, the candidate
// it is built in, and that candidate's unit counts, none before it is planned.
type queueChangeRead struct {
	Record struct {
		Change      string   `json:"change"`
		Commit      string   `json:"sha"`
		Base        string   `json:"base"`
		Owner       string   `json:"owner"`
		Paths       []string `json:"paths"`
		Parent      *string  `json:"parent"`
		Supersedes  string   `json:"supersedes"`
		SubmittedAt string   `json:"submittedAt"`
	} `json:"record"`
	State     string  `json:"state"`
	Position  int     `json:"position"`
	Candidate *string `json:"future"`
	Units     *struct {
		Planned int `json:"planned"`
		Passed  int `json:"passed"`
		Failed  int `json:"failed"`
		Void    int `json:"void"`
	} `json:"units"`
}
