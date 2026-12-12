// Package test_tools locates setup.sh's `wasi-sdk` for Worker integration tests.
package test_tools

import (
	"os"
	"path/filepath"
)

// ConfigureWasi runs before testing starts, never in a parallel test. It only
// selects tools, and builds nothing. An explicit sysroot always wins; otherwise
// use setup.sh's layout under ADAMIC_TOOLS or next to a tools directory on `PATH`.
// This also works under env -i, where setup's `PATH` survives but env.sh does not.
func ConfigureWasi() {
	if os.Getenv("WASI_SYSROOT") != "" {
		return
	}
	var roots []string
	if tools := os.Getenv("ADAMIC_TOOLS"); tools != "" {
		roots = append(roots, filepath.Join(tools, "wasi-sdk/share/wasi-sysroot"))
	} else {
		for _, directory := range filepath.SplitList(os.Getenv("PATH")) {
			roots = append(
				roots,
				filepath.Join(directory, "../wasi-sdk/share/wasi-sysroot"),
				filepath.Join(directory, "../share/wasi-sysroot"),
			)
		}
	}
	for _, root := range roots {
		root = filepath.Clean(root)
		if info, statError := os.Stat(root); statError == nil && info.IsDir() {
			if setenvError := os.Setenv("WASI_SYSROOT", root); setenvError != nil {
				// Invariant: Setenv refuses only a key that is empty or holds = or NUL, or a value that holds NUL, and
				// the key is a constant while root is built from environment values, which never hold NUL.
				panic(setenvError)
			}
			return
		}
	}
}
