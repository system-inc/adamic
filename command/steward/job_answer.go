package main

// jobAnswer is what Zach's Jobs answers an ask (ahra's modules/loom/LoomJobsApi.ts): the job's id, its state and its
// place in line once queued, a 202; or, refused, why, as its error.
type jobAnswer struct {
	Identifier string `json:"id"`
	State      string `json:"state"`
	Place      *struct {
		Position int `json:"position"`
		Ahead    int `json:"ahead"`
	} `json:"place"`
	Error string `json:"error"`
}
