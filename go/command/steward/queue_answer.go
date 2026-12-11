package main

// queueAnswer is what the Queue answers a `POST /changes` (loom source/QueueAdmission.ts submitChecked): the change's
// id, its state and its place in line once it took the change; why it refused one, as reason, or as error at its door,
// and the law that refused it.
type queueAnswer struct {
	Change   string `json:"change"`
	State    string `json:"state"`
	Position int    `json:"position"`
	Reason   string `json:"reason"`
	Error    string `json:"error"`
	Law      string `json:"law"`
}
