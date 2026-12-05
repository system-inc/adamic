package fork_answers

// entry is one line of a recording's file: the case it answers, the key of what that case asked, and the answer.
type entry struct {
	Case   string  `json:"case"`
	Key    string  `json:"key"`
	Output *string `json:"output,omitempty"`
	Error  *string `json:"error,omitempty"`
}

// answer is the answer the entry holds.
func (line entry) answer() Answer {
	return Answer{Output: line.Output, Error: line.Error}
}
