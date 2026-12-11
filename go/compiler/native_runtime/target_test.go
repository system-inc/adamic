package native_runtime

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Not parallel: test.Setenv changes the process environment variable WASI_SYSROOT.
func TestWasiTargetFlags(test *testing.T) {
	test.Setenv("WASI_SYSROOT", test.TempDir())
	flags := strings.Join(Flags(Options{Target: "wasm32-wasi"}), " ")
	for _, flag := range []string{
		"--target=wasm32-wasi",
		"--sysroot=" + os.Getenv("WASI_SYSROOT"),
		"-DADAMIC_TARGET_WASI=1",
		"-Oz",
		"-mno-atomics",
		"-ffp-contract=off",
	} {
		if !strings.Contains(flags, flag) {
			test.Errorf("missing %s in %s", flag, flags)
		}
	}
	if strings.Contains(strings.Join(Flags(Options{}), " "), "WASI") {
		test.Fatal("native flags select WASI")
	}
}

// Not parallel: test.Setenv changes the process environment variable WASI_SYSROOT.
func TestWasiRefusesUnsupportedOptions(test *testing.T) {
	test.Setenv("WASI_SYSROOT", test.TempDir())
	// Each refusal by its own words: past them a `WASI` build fails anyway on the empty sysroot's missing SDK clang, so
	// an error alone can't tell a dropped refusal from a kept one.
	for _, refusal := range []struct {
		options Options
		want    string
	}{
		{Options{Request: true}, "request exports require wasm32-wasi"},
		{Options{Target: "unknown"}, `unsupported target "unknown"`},
		{Options{Target: "wasm32-wasi", Sanitize: true}, "sanitizers are not supported for wasm32-wasi"},
		{Options{Target: "wasm32-wasi", Debug: true}, "debug builds are not supported for wasm32-wasi"},
		{Options{Target: "wasm32-wasi", Cpu: "native"}, "native CPU selection is not supported for wasm32-wasi"},
	} {
		if validateOptionsError := ValidateOptions(
			refusal.options,
		); validateOptionsError == nil || !strings.Contains(validateOptionsError.Error(), refusal.want) {
			test.Fatalf("%+v: got %v, want %q", refusal.options, validateOptionsError, refusal.want)
		}
	}
	test.Setenv("WASI_SYSROOT", "")
	if validateOptionsError := ValidateOptions(
		Options{Target: "wasm32-wasi"},
	); validateOptionsError == nil || !strings.Contains(validateOptionsError.Error(), "requires WASI_SYSROOT") {
		test.Fatalf("missing sysroot: %v", validateOptionsError)
	}
	test.Setenv("WASI_SYSROOT", filepath.Join(test.TempDir(), "absent"))
	if validateOptionsError := ValidateOptions(Options{Target: "wasm32-wasi"}); validateOptionsError == nil {
		test.Fatal("accepted nonexistent sysroot")
	}
}

// ValidateOptions takes the table's triple for this host alone (toolchain's TestTheTripleTable holds its rows), refuses
// a darwin triple for another platform as a cross build no SDK is pinned for, a linux one as a cross build whose
// sysroot isn't pinned yet, and a triple the table doesn't hold. Mutants: the darwin refusal dropped; the linux one.
func TestValidateOptionsTakesTheTable(test *testing.T) {
	test.Parallel()
	want := map[[2]string]string{
		{"linux", "amd64"}:  "x86_64-linux-gnu",
		{"linux", "arm64"}:  "aarch64-linux-gnu",
		{"darwin", "arm64"}: "arm64-apple-macosx",
		{"darwin", "amd64"}: "x86_64-apple-macosx",
	}
	for platform, triple := range want {
		validateOptionsError := ValidateOptions(Options{Target: triple})
		host := platform[0] == goruntime.GOOS && platform[1] == goruntime.GOARCH
		switch {
		case host:
			if validateOptionsError != nil {
				test.Errorf(
					"ValidateOptions refuses %s on %s/%s: %v",
					triple,
					goruntime.GOOS,
					goruntime.GOARCH,
					validateOptionsError,
				)
			}
		case platform[0] == "linux":
			if validateOptionsError == nil ||
				!strings.Contains(
					validateOptionsError.Error(),
					triple+": a linux cross build needs its pinned sysroot (#5xsd2ha)",
				) {
				test.Errorf(
					"ValidateOptions on %s/%s took %s: %v, want it refused as a linux cross build",
					goruntime.GOOS,
					goruntime.GOARCH,
					triple,
					validateOptionsError,
				)
			}
		case validateOptionsError == nil ||
			!strings.Contains(validateOptionsError.Error(), triple+": a darwin cross build has no pinned SDK"):
			test.Errorf(
				"ValidateOptions on %s/%s took %s: %v, want it refused as a darwin cross build",
				goruntime.GOOS,
				goruntime.GOARCH,
				triple,
				validateOptionsError,
			)
		}
	}
	if validateOptionsError := ValidateOptions(
		Options{Target: "riscv64-linux-gnu"},
	); validateOptionsError == nil ||
		!strings.Contains(validateOptionsError.Error(), `unsupported target "riscv64-linux-gnu"`) {
		test.Errorf("ValidateOptions took a triple the table doesn't hold: %v", validateOptionsError)
	}
}

// An empty target is the build's own triple, read from `GOOS` and `GOARCH`, and this process's platform only where
// they're unset; a build for a darwin platform not the host's is refused by name, and one for a platform the table has
// no row for names it. Mutants: BuildPlatform reading `runtime.GOOS` and `runtime.GOARCH` alone; the darwin refusal
// dropped.
// Not parallel: test.Setenv changes the process environment variables `GOOS` and `GOARCH`.
func TestAnEmptyTargetIsTheBuildsTriple(test *testing.T) {
	test.Setenv("GOOS", "")
	test.Setenv("GOARCH", "")
	host, tripleError := toolchain.Triple(goruntime.GOOS, goruntime.GOARCH)
	if tripleError != nil {
		test.Skipf("this host has no native target: %v", tripleError)
	}
	if resolved, resolveTargetError := ResolveTarget(Options{}); resolveTargetError != nil || resolved.Target != host {
		test.Errorf(
			"unset, the target resolves to %q, %v; want the host's own %s",
			resolved.Target,
			resolveTargetError,
			host,
		)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		test.Setenv("GOOS", "linux")
		test.Setenv("GOARCH", arch)
		triple, tripleError := toolchain.Triple("linux", arch)
		if tripleError != nil {
			test.Fatal(tripleError)
		}
		if resolved, resolveTargetError := ResolveTarget(
			Options{},
		); resolveTargetError != nil || resolved.Target != triple {
			test.Errorf(
				"for linux/%s the target resolves to %q, %v; want %s",
				arch,
				resolved.Target,
				resolveTargetError,
				triple,
			)
		}
		if resolved, resolveTargetError := ResolveTarget(
			Options{Target: "wasm32-wasi"},
		); resolveTargetError != nil || resolved.Target != "wasm32-wasi" {
			test.Errorf(
				"for linux/%s wasm32-wasi resolves to %q, %v; want it kept",
				arch,
				resolved.Target,
				resolveTargetError,
			)
		}
		test.Setenv("GOOS", "darwin")
		if arch == goruntime.GOARCH && goruntime.GOOS == "darwin" {
			continue
		}
		if validateOptionsError := ValidateOptions(
			Options{},
		); validateOptionsError == nil ||
			!strings.Contains(validateOptionsError.Error(), "a darwin cross build has no pinned SDK") {
			test.Errorf(
				"a darwin/%s build on %s/%s: %v, want it refused as a darwin cross build",
				arch,
				goruntime.GOOS,
				goruntime.GOARCH,
				validateOptionsError,
			)
		}
	}
	test.Setenv("GOOS", "windows")
	test.Setenv("GOARCH", "amd64")
	if validateOptionsError := ValidateOptions(
		Options{},
	); validateOptionsError == nil ||
		!strings.Contains(validateOptionsError.Error(), "no native target for windows/amd64") {
		test.Errorf("a windows/amd64 build: %v, want it refused by its platform's name", validateOptionsError)
	}
}

// A build with `GOARCH` set to the arch this linux host isn't is refused by name, before clang runs: no sysroot for
// that arch is pinned yet, and without one clang would compile against this host's C library and headers (#5xsd2ha).
// TestACrossBuildKeysTheBuildsArch holds such a build's flags and keys; this holds that it never builds. Mutant: the
// linux branch of NativeTargetRefusal dropped, and the build is taken.
// Not parallel: test.Setenv changes the process environment variables `GOOS` and `GOARCH`.
func TestALinuxCrossBuildIsRefusedUntilItsSysrootIsPinned(test *testing.T) {
	other := map[string]string{"amd64": "arm64", "arm64": "amd64"}[goruntime.GOARCH]
	if goruntime.GOOS != "linux" || other == "" {
		test.Skipf(
			"a linux cross build is one from a linux/amd64 or linux/arm64 host, and this is %s/%s",
			goruntime.GOOS,
			goruntime.GOARCH,
		)
	}
	test.Setenv("GOOS", "linux")
	test.Setenv("GOARCH", other)
	triple, tripleError := toolchain.Triple("linux", other)
	if tripleError != nil {
		test.Fatal(tripleError)
	}
	want := "native: " +
		triple +
		": a linux cross build needs its pinned sysroot (#5xsd2ha), and this host is linux/" +
		goruntime.GOARCH
	for _, options := range []Options{{}, {Sanitize: true}, {Release: true}} {
		if validateOptionsError := ValidateOptions(
			options,
		); validateOptionsError == nil || validateOptionsError.Error() != want {
			test.Errorf(
				"a linux/%s build %+v on this linux/%s host: %v, want %q",
				other,
				options,
				goruntime.GOARCH,
				validateOptionsError,
				want,
			)
		}
	}
	test.Setenv("GOARCH", goruntime.GOARCH)
	if validateOptionsError := ValidateOptions(Options{}); validateOptionsError != nil {
		test.Errorf("this host's own linux/%s build is refused: %v", goruntime.GOARCH, validateOptionsError)
	}
}

// native's build platform is toolchain.Platform's, the one reader cgo's compilers read, so their triples can't drift:
// the two agree with `GOOS` and `GOARCH` set, unset and empty, and for a list of settings holding two of `GOARCH`,
// which buildPlatformOf is handed since the process's own environment holds only one, the last one wins in both. Mutant
// C: buildPlatformOf reading os.Getenv rather than its list, which keeps every case but the list's, where it reads this
// process's.
// Not parallel: test.Setenv changes the process environment variables `GOOS` and `GOARCH`.
func TestATargetsPlatformIsToolchainsPlatform(test *testing.T) {
	for _, setting := range []struct{ goos, goarch string }{{"linux", "arm64"}, {"darwin", "amd64"}, {"", ""}} {
		test.Setenv("GOOS", setting.goos)
		test.Setenv("GOARCH", setting.goarch)
		goos, goarch := BuildPlatform()
		wantGoos, wantGoarch := toolchain.Platform(os.Environ())
		if goos != wantGoos || goarch != wantGoarch {
			test.Errorf(
				"GOOS=%q GOARCH=%q: native's platform is %s/%s, toolchain's %s/%s",
				setting.goos,
				setting.goarch,
				goos,
				goarch,
				wantGoos,
				wantGoarch,
			)
		}
	}
	for _, name := range []string{"GOOS", "GOARCH"} {
		if unsetError := os.Unsetenv(name); unsetError != nil {
			test.Fatal(unsetError)
		}
	}
	if goos, goarch := BuildPlatform(); goos != goruntime.GOOS || goarch != goruntime.GOARCH {
		test.Errorf(
			"unset, native's platform is %s/%s, want this process's %s/%s",
			goos,
			goarch,
			goruntime.GOOS,
			goruntime.GOARCH,
		)
	}
	other := map[string]string{"amd64": "arm64", "arm64": "amd64"}[goruntime.GOARCH]
	if other == "" {
		test.Skipf("no other arch is a native target beside %s", goruntime.GOARCH)
	}
	settings := []string{"GOOS=linux", "GOARCH=" + goruntime.GOARCH, "PATH=/bin", "GOARCH=" + other}
	goos, goarch := buildPlatformOf(settings)
	if wantGoos, wantGoarch := toolchain.Platform(
		settings,
	); goos != wantGoos || goarch != wantGoarch || goarch != other {
		test.Errorf(
			"%q: native's platform is %s/%s, toolchain's %s/%s, want linux/%s",
			settings,
			goos,
			goarch,
			wantGoos,
			wantGoarch,
			other,
		)
	}
}

// One C product keyed for linux/amd64 and for linux/arm64 in one process keys apart: keyed as the products that build a
// native program key one, by Flags and the compiler's report, with no platform part of their own, so the triple
// Flags passes as --target is the only thing that tells the two arches apart. Mutant A: Flags without the --target, and
// the two keys collide here.
// Not parallel: test.Setenv changes the process environment variables `GOOS` and `GOARCH`.
func TestAProductKeysEachArchApart(test *testing.T) {
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	keys := map[string]string{}
	for _, arch := range []string{"amd64", "arm64"} {
		test.Setenv("GOOS", "linux")
		test.Setenv("GOARCH", arch)
		inputs := build_cache.Inputs{
			Name:      "native triple probe",
			Flags:     Flags(Options{Sanitize: true}),
			Toolchain: []string{"clang version 20.1.8"},
		}
		keys[arch] = build_cache.NameKey(repository, inputs)
	}
	if keys["amd64"] == keys["arm64"] {
		test.Fatalf(
			"one product keyed for linux/amd64 and for linux/arm64 holds one key, %s: its flags name no target",
			keys["amd64"],
		)
	}
}

// A native build cross-compiled for the arch this host isn't, `GOARCH` set to it, names that arch's triple in its flags
// and keys it in the runtime archive's key, as this machine and as every machine spell it, with that arch as the key's
// platform: an arm64 build on an amd64 box holds aarch64-linux-gnu and arm64, never x86_64-linux-gnu or amd64. The
// archive's key is read from its parts, with no clang run, since this host has no headers for the other arch. Mutant B:
// BuildPlatform returning `runtime.GOARCH` always, so the cross build keys as this host's arch, and this goes red.
// Not parallel: test.Setenv changes the process environment variables `GOOS` and `GOARCH`.
func TestACrossBuildKeysTheBuildsArch(test *testing.T) {
	other := map[string]string{"amd64": "arm64", "arm64": "amd64"}[goruntime.GOARCH]
	if other == "" {
		test.Skipf("no other arch is a native target beside %s", goruntime.GOARCH)
	}
	test.Setenv("GOOS", "linux")
	test.Setenv("GOARCH", other)
	triple, tripleError := toolchain.Triple("linux", other)
	if tripleError != nil {
		test.Fatal(tripleError)
	}
	hostTriple, tripleError := toolchain.Triple("linux", goruntime.GOARCH)
	if tripleError != nil {
		test.Fatal(tripleError)
	}
	flags := Flags(Options{})
	if !slices.Contains(flags, "--target="+triple) || slices.Contains(flags, "--target="+hostTriple) {
		test.Errorf(
			"a linux/%s build on a %s host compiles with %q, want --target=%s alone",
			other,
			goruntime.GOARCH,
			flags,
			triple,
		)
	}
	files := []RuntimeFile{{"probe.c", []byte("int probe;\n")}}
	for name, parts := range map[string][]string{
		"this machine's":  runtimeKeyParts(files, flags, "clang", "clang version 20.1.8", ""),
		"every machine's": PortableKeyParts(files, flags, "clang", ""),
	} {
		for _, part := range []string{"arch " + other, "flag --target=" + triple} {
			if !slices.Contains(parts, part) {
				test.Errorf("the archive's key as %s spelling holds no %q: %q", name, part, parts)
			}
		}
		for _, part := range []string{"arch " + goruntime.GOARCH, "flag --target=" + hostTriple} {
			if slices.Contains(parts, part) {
				test.Errorf(
					"the archive's key as %s spelling holds the host's %q: a linux/%s build keyed as %s",
					name,
					part,
					other,
					goruntime.GOARCH,
				)
			}
		}
	}
}
