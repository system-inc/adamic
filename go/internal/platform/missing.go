package platform

import "fmt"

// Missing says a program needs a platform the build cannot provide.
// Requirement names the SDK or tool that platform needs. It is not a program refusal.
type Missing struct {
	Platform    string
	Requirement string
}

func (missing *Missing) Error() string {
	return fmt.Sprintf("%s platform missing: %s", missing.Platform, missing.Requirement)
}
