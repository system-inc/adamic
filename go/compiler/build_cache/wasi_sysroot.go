package build_cache

import (
	"os"
	"slices"
	"strings"
	"sync"
)

const (
	// wasiSysroot is the setting that names the WASI SDK's sysroot, whose headers and libraries a WebAssembly program
	// is compiled against and linked with.
	wasiSysroot = "WASI_SYSROOT"
	// wasiTarget is how a recipe says it builds for WebAssembly: a flag it compiles with, or the arguments its clang's
	// report is read with, which names the target its config files are picked by (Tool).
	wasiTarget = "--target=wasm32-wasi"
)

// buildsForWasi is whether inputs say their product is built for WebAssembly, by its target in a flag or a tool's
// report. A recipe that builds for it and says so in neither is one TestEveryRecipeThatBuildsForWasiNamesItsTarget
// finds.
func buildsForWasi(inputs Inputs) bool {
	return slices.ContainsFunc(slices.Concat(inputs.Flags, inputs.Toolchain), func(said string) bool {
		return strings.Contains(said, wasiTarget)
	})
}

// A heldSysroot is what one sysroot's files hold, or why they can't be read, read once.
type heldSysroot struct {
	once      sync.Once
	value     string
	readError error
}

// heldSysroots are the sysroots this process has read, by path. One is 11,856 files and 246 MB, read in 0.2 s and in
// 1.8 s when none of it is in memory, so a process reads it once and not for every key.
var heldSysroots sync.Map

// sysrootValue is what the files of the sysroot at directory hold (directoryValue), as this process first read them.
func sysrootValue(directory string) (string, error) {
	entry, _ := heldSysroots.LoadOrStore(directory, &heldSysroot{})
	held, isHeld := entry.(*heldSysroot)
	if !isHeld {
		// Invariant: sysrootValue is heldSysroots' only writer, and it stores a *heldSysroot.
		panic("heldSysroots holds something other than a sysroot for " + directory)
	}
	held.once.Do(func() { held.value, held.readError = directoryValue(directory) })
	return held.value, held.readError
}

// sysrootField hands field what the WASI sysroot's files hold when inputs' product is built for WebAssembly. Every
// other product is built without it, so its key says nothing of it, and a run that names no sysroot finds it. Its error
// is a sysroot that can't be read, as settings' is.
func sysrootField(inputs Inputs, field func(kind, value string)) error {
	directory := os.Getenv(wasiSysroot)
	if directory == "" || !buildsForWasi(inputs) {
		return nil
	}
	files, sysrootError := sysrootValue(directory)
	if sysrootError != nil {
		return unreadFolder(wasiSysroot, directory, sysrootError)
	}
	field("sysroot's files", files)
	return nil
}
