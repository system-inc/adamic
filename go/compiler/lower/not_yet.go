package lower

import "fmt"

// NotYet is a construct stage 0 can't lower yet, with where it is.
type NotYet struct {
	Where string
	What  string
}

func (yet *NotYet) Error() string {
	return fmt.Sprintf("%s: stage 0 can't lower %s yet", yet.Where, yet.What)
}
