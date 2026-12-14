package main

import (
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// A native build runs tools adamic doesn't ship (--help's toolchain): clang, the archiver beside it or ar, and on Linux
// lld through clang's -fuse-ld=lld. An adamic installed from npm runs on machines that may have none of them, where
// the lookup's own error, `exec: "clang": executable file not found in $PATH`, says what failed and not what to do.
// So a native build asks for each before it compiles, and a missing one is named with how to install it, exit 1.

// installClang says how to get clang and the archiver beside it on each platform Adamic ships for.
const installClang = "on macOS, install the Xcode Command Line Tools with xcode-select --install; on Linux, " +
	"install your distribution's clang package, such as apt install clang"

// installArchiver says how to get an archiver where clang came without one.
const installArchiver = "on macOS, install the Xcode Command Line Tools with xcode-select --install; on Linux, " +
	"install binutils for ar, or llvm for llvm-ar, such as apt install binutils"

// installLinker says how to get lld on Linux, the only platform a build links with it.
const installLinker = "install your distribution's lld package, such as apt install lld"

// missingToolError is a tool a native build runs that this machine doesn't have, and how to install it.
type missingToolError struct {
	// needs says what the build needs, as a person would look for it.
	needs string
	// install says how to get it.
	install string
}

func (missing *missingToolError) Error() string {
	return "build needs " + missing.needs + ", and this machine has none: " + missing.install
}

// toolSearch is how missingTool looks a tool up and reads the machine: lookup resolves a name as toolchain.Path does,
// executable says whether a path is a file that runs, sandboxed is ADAMIC_SANDBOX=1, and darwin whether the build is
// for macOS, which links with its own ld.
type toolSearch struct {
	lookup     func(name string) (string, error)
	executable func(path string) bool
	sandboxed  bool
	darwin     bool
}

// machineToolSearch is toolSearch for this process: toolchain's lookup and the build's own platform.
func machineToolSearch() toolSearch {
	return toolSearch{
		lookup:     toolchain.Path,
		executable: isExecutableFile,
		sandboxed:  toolchain.Sandboxed(),
		darwin:     native_runtime.DarwinBuild(),
	}
}

// missingTool is the first tool a native build with options would run that search can't find, nil when it finds
// every one, or for a wasm32-wasi build, whose clang is the WASI SDK's and is refused by ValidateOptions instead. In a
// sandbox a tool must sit under ADAMIC_TOOLS, so the lookup's own error, which says so, is the one returned.
func missingTool(options native_runtime.Options, search toolSearch) error {
	if options.Target == "wasm32-wasi" {
		return nil
	}
	compiler, compilerError := search.lookup(native_runtime.CompilerName(options))
	if compilerError != nil {
		if search.sandboxed {
			return compilerError
		}
		return &missingToolError{needs: "clang, the C compiler", install: installClang}
	}
	archiver := native_runtime.ArchiverName(compiler)
	if _, archiverError := search.lookup(archiver); archiverError != nil {
		if search.sandboxed {
			return archiverError
		}
		return &missingToolError{needs: "an archiver, llvm-ar beside clang or ar", install: installArchiver}
	}
	if !native_runtime.ShippedRelease(options) || search.darwin {
		return nil
	}
	// clang finds ld.lld beside itself, then on `PATH`. Beside it is read through the link too, since a distribution's
	// /usr/bin/clang is a link into the directory its own lld sits in.
	besides := []string{filepath.Join(filepath.Dir(compiler), "ld.lld")}
	if resolved, resolveError := filepath.EvalSymlinks(compiler); resolveError == nil {
		besides = append(besides, filepath.Join(filepath.Dir(resolved), "ld.lld"))
	}
	for _, beside := range besides {
		if search.executable(beside) {
			return nil
		}
	}
	if _, linkerError := search.lookup("ld.lld"); linkerError != nil {
		if search.sandboxed {
			return linkerError
		}
		return &missingToolError{needs: "lld, which links every build on Linux", install: installLinker}
	}
	return nil
}

// isExecutableFile is whether path is a regular file some user may run.
func isExecutableFile(path string) bool {
	information, statError := os.Stat(path)
	return statError == nil && information.Mode().IsRegular() && information.Mode().Perm()&0o111 != 0
}
