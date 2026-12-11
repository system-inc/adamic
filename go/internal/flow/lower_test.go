package flow_test

import (
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/internal/flow"
)

// The graph's tests lower every program they build graphs of, and lower depends on this package, so
// lowering reaches them from here.
func init() {
	flow.Lower = lower.Lower
}
