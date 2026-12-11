package native_runtime

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// BuildPlatform is the goos and goarch a build is for: the environment's `GOOS` and `GOARCH`, read by
// toolchain.Platform (buildPlatformOf), the one reader cgo's compilers read too, so a build cross-compiled for arm64 on
// an amd64 box names, keys and links arm64 (#5xsd2ha). Either one unset or empty is this process's own, `runtime.GOOS`
// or `runtime.GOARCH`, which is what go itself builds for then. That fallback is a person's road, running adamic or go
// test by hand, never Loom's: every unit environment Loom builds carries both. The two are read by name, so
// runtime_products' census sees which variables a build reads; the process's environment holds one setting of each, as
// the list does.
func BuildPlatform() (goos string, goarch string) {
	return buildPlatformOf([]string{"GOOS=" + os.Getenv("GOOS"), "GOARCH=" + os.Getenv("GOARCH")})
}

// buildPlatformOf is the build platform environment, a list of settings, names: toolchain.Platform of it, the last
// setting of each name winning.
func buildPlatformOf(environment []string) (goos string, goarch string) {
	return toolchain.Platform(environment)
}

// DarwinBuild says whether the build is for macOS (BuildPlatform): its link is ld64's, which loads an archive whole
// with -force_load and records each object it links in a debug map, where an `ELF` link takes --whole-archive and lld.
func DarwinBuild() bool {
	goos, _ := BuildPlatform()
	return goos == "darwin"
}

// ResolveTarget is options with an empty Target made the build's own triple (toolchain.Triple of BuildPlatform, the one
// table cgo's compilers read too), so every flag and key reads a named target, never "" for native. Any other Target is
// kept as it is, for ValidateOptions to accept or refuse. It fails only when the build's platform has no row. Flags,
// ValidateOptions and every key resolve through it.
func ResolveTarget(options Options) (Options, error) {
	if options.Target != "" {
		return options, nil
	}
	triple, tripleError := toolchain.Triple(BuildPlatform())
	if tripleError != nil {
		return options, fmt.Errorf("native: %w", tripleError)
	}
	options.Target = triple
	return options, nil
}

// NativeTargetRefusal says why a native triple can't be built here, or nil when it can: one the table doesn't hold, or
// a triple for another platform than this host's. A darwin cross build would need an SDK for that arch, and none is
// pinned. A linux cross build (`GOARCH=arm64` on an amd64 box) would need that arch's C library and headers, and with
// none pinned clang would compile against this host's, so it's refused by name until #5xsd2ha's second half pins its
// sysroot.
func NativeTargetRefusal(triple string) error {
	goos, goarch, found := toolchain.TriplePlatform(triple)
	if !found {
		return fmt.Errorf("native: unsupported target %q", triple)
	}
	if goos == "darwin" && (goos != goruntime.GOOS || goarch != goruntime.GOARCH) {
		return fmt.Errorf(
			"native: %s: a darwin cross build has no pinned SDK, and this host is %s/%s",
			triple,
			goruntime.GOOS,
			goruntime.GOARCH,
		)
	}
	if goos == "linux" && (goos != goruntime.GOOS || goarch != goruntime.GOARCH) {
		return fmt.Errorf(
			"native: %s: a linux cross build needs its pinned sysroot (#5xsd2ha), and this host is %s/%s",
			triple,
			goruntime.GOOS,
			goruntime.GOARCH,
		)
	}
	return nil
}

// ValidateOptions refuses unsupported combinations before invoking clang.
func ValidateOptions(options Options) error {
	resolved, resolveTargetError := ResolveTarget(options)
	if resolveTargetError != nil {
		return resolveTargetError
	}
	if (resolved.ProgramRegion || os.Getenv("ADAMIC_PROGRAM_REGION") == "1") &&
		(resolved.Request || resolved.Target == "wasm32-wasi") {
		return fmt.Errorf("native: Program regions require a one-shot native CLI")
	}
	if resolved.Request && resolved.Target != "wasm32-wasi" {
		return fmt.Errorf("native: request exports require wasm32-wasi")
	}
	if resolved.Target != "wasm32-wasi" {
		return NativeTargetRefusal(resolved.Target)
	}
	if resolved.Sanitize {
		return fmt.Errorf("native: sanitizers are not supported for wasm32-wasi")
	}
	// The `WASI` emitter writes no #line directives and WasiLinkFlags strips debug sections, so a debug
	// module would be the release one, built slower, and say nothing.
	if resolved.Debug {
		return fmt.Errorf("native: debug builds are not supported for wasm32-wasi")
	}
	if resolved.Cpu != "" {
		return fmt.Errorf("native: native CPU selection is not supported for wasm32-wasi")
	}
	sysroot := os.Getenv("WASI_SYSROOT")
	if sysroot == "" {
		return fmt.Errorf("native: wasm32-wasi requires WASI_SYSROOT")
	}
	if info, statError := os.Stat(sysroot); statError != nil || !info.IsDir() {
		return fmt.Errorf("native: WASI_SYSROOT is not a directory: %s", sysroot)
	}
	_, wasiClangError := WasiClang()
	return wasiClangError
}

// WasiSdkVersion is the one wasi-sdk release every wasm32 build and test uses (bash go/setup/setup.sh
// --wasi-sdk installs it). Another clang can emit different Wasm for the same sha, and then two boxes
// give two verdicts, so any other clang is refused by name.
const WasiSdkVersion = "27"

// wasiClangVersion is how that release's clang begins its --version output.
const wasiClangVersion = "clang version 20.1.8-wasi-sdk"

type wasiClangCheck struct{ checkError error }

// Each clang path is checked once per process; the oracle builds hundreds of modules.
var wasiClangChecks sync.Map

// WasiClang is the pinned wasi-sdk clang beside WASI_SYSROOT, or an error naming what it found instead.
func WasiClang() (string, error) {
	candidate := filepath.Join(filepath.Dir(filepath.Dir(os.Getenv("WASI_SYSROOT"))), "bin", "clang")
	if checked, ok := wasiClangChecks.Load(candidate); ok {
		check, isCheck := checked.(wasiClangCheck)
		if !isCheck {
			// Invariant: wasiClangChecks is this file's, and the Store below is the one place it is stored to, always
			// with a wasiClangCheck.
			panic(fmt.Sprintf("native: wasiClangChecks holds a %T", checked))
		}
		return candidate, check.checkError
	}
	checkWasiClangError := checkWasiClang(candidate)
	wasiClangChecks.Store(candidate, wasiClangCheck{checkWasiClangError})
	return candidate, checkWasiClangError
}

func checkWasiClang(path string) error {
	info, statError := os.Stat(path)
	if statError != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf(
			"native: wasm32-wasi is pinned to wasi-sdk %s, whose clang belongs at %s beside WASI_SYSROOT, and none is there; run bash go/setup/setup.sh --wasi-sdk",
			WasiSdkVersion,
			path,
		)
	}
	output, outputError := exec.Command(path, "--version").Output()
	// A clang that couldn't be run says why, rather than reading as one that printed nothing (#b548dw1).
	if outputError != nil {
		return fmt.Errorf(
			"native: wasm32-wasi is pinned to wasi-sdk %s (%s); %s --version failed: %w",
			WasiSdkVersion,
			wasiClangVersion,
			path,
			outputError,
		)
	}
	first, _, _ := strings.Cut(string(output), "\n")
	if !strings.HasPrefix(first, wasiClangVersion) {
		return fmt.Errorf(
			"native: wasm32-wasi is pinned to wasi-sdk %s (%s); %s is %q",
			WasiSdkVersion,
			wasiClangVersion,
			path,
			strings.TrimSpace(first),
		)
	}
	return nil
}

// CompilerName is the pinned SDK compiler for wasm32, and the native compiler otherwise. ValidateOptions has refused
// any other wasm32 clang before this is reached.
func CompilerName(options Options) string {
	if options.Target == "wasm32-wasi" {
		return filepath.Join(filepath.Dir(filepath.Dir(os.Getenv("WASI_SYSROOT"))), "bin", "clang")
	}
	return "clang"
}

// ArchiverName is the archiver beside compiler, llvm-ar where it sits there, and ar, found as toolchain finds a bare
// name, otherwise.
func ArchiverName(compiler string) string {
	candidate := filepath.Join(filepath.Dir(compiler), "llvm-ar")
	if info, statError := os.Stat(
		candidate,
	); statError == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
		return candidate
	}
	return "ar"
}

// WasiLinkFlags selects commands unless the driver emitted a request handler.
func WasiLinkFlags(options Options) []string {
	// The stack goes first, below the data, so a frame that runs past its 128 KiB reaches address 0 and traps out of
	// bounds rather than writing over static data, malloc's state among it. Emitted code still panics before that,
	// through ADAMIC_CHECK_STACK; this stops the runtime C that recurses without the check
	// (TestWasiStackOverflowTraps).
	flags := []string{"-Wl,-z,stack-size=131072", "-Wl,--stack-first", "-Wl,--strip-debug"}
	if !options.Request {
		return append(flags, "-mexec-model=command")
	}
	flags = append(flags, "-mexec-model=reactor", "-Wl,--export-memory")
	for _, name := range []string{
		"adamic_request",
		"adamic_response_bytes",
		"adamic_response_length",
		"malloc",
		"free",
		"adamic_release",
	} {
		flags = append(flags, "-Wl,--export-if-defined="+name)
	}
	if options.Count {
		flags = append(flags, "-Wl,--export=adamic_live", "-Wl,--export=adamic_regions")
	}
	return flags
}
