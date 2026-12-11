package ir

// JoinLeave pops the array the innermost JoinEnter pushed, however its join ends, a throw included.
type JoinLeave struct{}

func (JoinLeave) Type() Type { return 0 }

func (JoinLeave) node() {}
