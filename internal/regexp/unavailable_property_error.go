package regexp

import "fmt"

// UnavailablePropertyError refuses a valid property whose data is not installed.
// It is separate from syntax errors and a completed match returning nil.
type UnavailablePropertyError struct{ Property, Version string }

func (propertyError *UnavailablePropertyError) Error() string {
	return fmt.Sprintf(
		"regexp: Unicode property %q unavailable in Go stand-in (%s)",
		propertyError.Property,
		propertyError.Version,
	)
}
