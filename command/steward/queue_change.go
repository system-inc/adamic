package main

// queueChange is the body of a mind's `POST /changes`, as the Queue's door reads one (loom source/Changes.ts
// checkChangeRequest): the landing, its base, main's tip as fetched and the landing's one parent, and the paths it
// changes against that base, with the change it stacks on, the one it supersedes and why a large change is one change
// when the mind gives them. It names no owner: the owner is the token's, read from its signed claim, never a word a
// mind could change.
type queueChange struct {
	Commit     string   `json:"sha"`
	Base       string   `json:"base"`
	Paths      []string `json:"paths"`
	Parent     string   `json:"parent,omitempty"`
	Supersedes string   `json:"supersedes,omitempty"`
	Large      string   `json:"large,omitempty"`
}
