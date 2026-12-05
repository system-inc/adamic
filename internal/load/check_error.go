package load

import "strings"

// CheckError is a program the checker rejected, with every diagnostic it gave.
type CheckError struct {
	Diagnostics []string
}

func (checkError *CheckError) Error() string {
	return strings.Join(checkError.Diagnostics, "\n")
}
