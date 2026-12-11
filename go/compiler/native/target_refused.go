package native

import "fmt"

// TargetRefused distinguishes an unsupported host member from a broken `WASI` build.
// Lowering is target independent; the build boundary knows the selected target.
type TargetRefused struct{ Member, Reason string }

func (refused *TargetRefused) Error() string {
	return fmt.Sprintf("wasm32-wasi refuses %s: %s; use a native Node host target", refused.Member, refused.Reason)
}
