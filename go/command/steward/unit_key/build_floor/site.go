package build_floor

import "fmt"

// A Site is one site that keys a unit wide, or that the baseline shadows: where it is and why.
type Site struct {
	Package  string `json:"package"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Function string `json:"function"`
	Call     string `json:"call"`
	Why      string `json:"why"`
	// CallHash is the site's call's hash, which the baseline names it by.
	CallHash string `json:"callHash"`
}

// String is the site as a line says it.
func (site Site) String() string {
	return fmt.Sprintf("%s:%d (%s in %s) %s", site.File, site.Line, site.Call, site.Function, site.Why)
}
