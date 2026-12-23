package ir

// ProgramArguments is programArguments() from 'adamic:process/Arguments': a new array of the arguments after the
// program, as process.argv.slice(2) is.
type ProgramArguments struct{}

func (ProgramArguments) Type() Type { return Array }

func (ProgramArguments) node() {}
