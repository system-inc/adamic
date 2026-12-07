//go:build !linux && !darwin

package native_runtime

import "io"

// lockRuntime takes no lock off Linux and macOS (a wasm32-wasi host, whose syscall has no flock): runtimeBuilds' mutex
// alone serializes a key's builders, within one process, as it did before runtime_lock.go's lock, and processes asking
// for one key at once may each build it, the first rename published. It takes notes as runtime_lock.go's does, and
// has nothing to say to them.
func lockRuntime(directory string, notes io.Writer) func() {
	return func() {}
}
