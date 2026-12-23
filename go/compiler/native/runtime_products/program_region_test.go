package runtime_products

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// ADAMIC_PROGRAM_REGION only ever refuses an archive's request and never changes its bytes: set, every variant's
// request is refused as one a program region can't take (a wasm target, a request reactor), or is the request it is
// unset, every part of its key, its portable parts, compiler, archiver and options alike, and what the request's build
// compiles is its Parts' files and flags with that compiler, so its bytes are the same. The wasm variants ask a
// stand-in installation (fakeWasiSdk), so they're asked where no wasi-sdk is installed. Mutants that each fail it:
// Flags adding -DADAMIC_PROGRAM_REGION when the variable is set; ValidateOptions refusing no variant for it.
// Not parallel: it sets ADAMIC_PROGRAM_REGION and WASI_SYSROOT, which are process-wide.
func TestAProgramRegionOnlyRefusesARequest(test *testing.T) {
	test.Setenv("WASI_SYSROOT", filepath.Join(fakeWasiSdk(test), "share", "wasi-sysroot"))
	refused := 0
	for _, variant := range Variants {
		test.Setenv("ADAMIC_PROGRAM_REGION", "")
		unset, runtimeRequestForError := native_runtime.RuntimeRequestFor(variant.Options)
		if runtimeRequestForError != nil {
			test.Fatalf("%s, the variable unset: %v", variant.Name, runtimeRequestForError)
		}
		test.Setenv("ADAMIC_PROGRAM_REGION", "1")
		set, runtimeRequestForError := native_runtime.RuntimeRequestFor(variant.Options)
		if runtimeRequestForError != nil {
			if !strings.Contains(runtimeRequestForError.Error(), "Program regions require a one-shot native CLI") {
				test.Errorf(
					"%s, the variable set, failed for another reason than a program region's refusal: %v",
					variant.Name,
					runtimeRequestForError,
				)
			}
			refused++
			continue
		}
		if !slices.Equal(set.Parts, unset.Parts) ||
			!slices.Equal(set.Portable, unset.Portable) ||
			set.Compiler != unset.Compiler ||
			set.Archiver != unset.Archiver ||
			set.Options != unset.Options {
			var moved []string
			for _, part := range unset.Parts {
				if !slices.Contains(set.Parts, part) {
					moved = append(moved, "unset alone: "+part)
				}
			}
			for _, part := range set.Parts {
				if !slices.Contains(unset.Parts, part) {
					moved = append(moved, "set alone: "+part)
				}
			}
			test.Errorf(
				"%s: the variable set moved the request (compiler %s, then %s; options %+v, then %+v):\n%s",
				variant.Name,
				unset.Compiler,
				set.Compiler,
				unset.Options,
				set.Options,
				strings.Join(moved, "\n"),
			)
		}
	}
	if refused == 0 {
		test.Error(
			"the variable set refused no variant; want the wasm variants refused, as a program region can't take them",
		)
	}
}

// Each setting an archive says can't reach it (unreachedSettings) leaves every archive's request as it is unset, its
// parts, compiler, archiver and options, and both its keys, set to another value and to nothing alike, or refuses the
// request, as a program region does alone. Without its word the setting would move both keys, so each is one every
// other product holds. Mutants: Inputs saying nothing; native_runtime's flags taking a line from a split.
// Not parallel: it sets the settings and WASI_SYSROOT, which are process-wide.
func TestNoSettingAnArchiveSaysMissesReaches(test *testing.T) {
	test.Setenv("WASI_SYSROOT", filepath.Join(fakeWasiSdk(test), "share", "wasi-sysroot"))
	root := repositoryRoot(test)
	for _, name := range slices.Sorted(maps.Keys(unreachedSettings)) {
		test.Setenv(name, "")
		if unsetError := os.Unsetenv(name); unsetError != nil {
			test.Fatal(unsetError)
		}
	}
	keysOf := func(inputs build_cache.Inputs) [2]string {
		key, keyError := build_cache.Key(root, inputs)
		if keyError != nil {
			test.Fatal(keyError)
		}
		return [2]string{key, build_cache.NameKey(root, inputs)}
	}
	for _, variant := range slices.Concat(Variants, ProgramVariants, CommandVariants) {
		unset, unsetError := native_runtime.RuntimeRequestFor(variant.Options)
		if unsetError != nil {
			test.Fatalf("%s, with no setting: %v", variant.Name, unsetError)
		}
		want := keysOf(Inputs(unset))
		for _, name := range slices.Sorted(maps.Keys(unreachedSettings)) {
			values := []string{"", "0", "1"}
			if name == "ADAMIC_APPLE_BINDINGS" {
				// Its value is a folder every other product's keys read.
				values = []string{"", test.TempDir(), test.TempDir()}
			}
			for _, value := range values {
				test.Setenv(name, value)
				set, setError := native_runtime.RuntimeRequestFor(variant.Options)
				if setError != nil {
					if name != "ADAMIC_PROGRAM_REGION" || value != "1" {
						test.Errorf("%s, %s set to %q: %v", variant.Name, name, value, setError)
					}
					continue
				}
				if !slices.Equal(set.Parts, unset.Parts) || set.Compiler != unset.Compiler ||
					set.Archiver != unset.Archiver || set.Options != unset.Options {
					test.Errorf("%s: %s set to %q changes the archive's request", variant.Name, name, value)
				}
				if keys := keysOf(Inputs(set)); keys != want {
					test.Errorf("%s: %s set to %q moves the archive's keys to %q, from %q", variant.Name, name, value,
						keys, want)
				}
				held := Inputs(set)
				held.Unreached = nil
				if keys := keysOf(held); keys[0] == want[0] || keys[1] == want[1] {
					test.Errorf("%s: %s is no setting a product's keys hold, so an archive needn't say it",
						variant.Name, name)
				}
			}
			if unsetError := os.Unsetenv(name); unsetError != nil {
				test.Fatal(unsetError)
			}
		}
	}
}

// fakeWasiSdk is a stand-in wasi-sdk installation for a test that asks native for a wasm request: its sysroot under
// share/wasi-sysroot, and bin/clang, which reports the pinned release's version (native_runtime's wasiClangVersion) and
// lists no header for a scan, so a request reads only what the census holds of it, with nothing compiled.
func fakeWasiSdk(test *testing.T) string {
	test.Helper()
	installation, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	if createDirectoryError := os.MkdirAll(
		filepath.Join(installation, "share", "wasi-sysroot"),
		0o755,
	); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if createDirectoryError := os.MkdirAll(filepath.Join(installation, "bin"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	clang := "#!/bin/sh\nfor argument in \"$@\"; do\n\tif [ \"$argument\" = --version ]; then\n\t\techo 'clang version 20.1.8-wasi-sdk (a stand-in)'\n\t\texit 0\n\tfi\ndone\n"
	if writeError := child_guard.WriteProgram(
		filepath.Join(installation, "bin", "clang"),
		[]byte(clang),
	); writeError != nil {
		test.Fatal(writeError)
	}
	return installation
}

// A program region's archive is keyed apart from the plain one by what the region changes in it, its flag (Node's
// condition 1 on the program region archives): native_runtime.RuntimeRequestFor turns options.ProgramRegion into
// -DADAMIC_PROGRAM_REGION among the request's flags, which RuntimeRequest.Build compiles with and its Portable holds,
// so Inputs holds it. For each region variant, its request and the one with ProgramRegion off differ in Inputs by that
// flag, and by the headers part if the flag reaches what the compile includes, and nothing else, and their name keys
// and their keys for this machine differ. Mutant: Inputs dropping the flag.
func TestAProgramRegionKeysItsArchiveApart(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	const flag = "flag -DADAMIC_PROGRAM_REGION"
	regions := 0
	for _, variant := range ProgramVariants {
		if !variant.Options.ProgramRegion {
			continue
		}
		regions++
		withoutRegion := variant.Options
		withoutRegion.ProgramRegion = false
		region, runtimeRequestForError := native_runtime.RuntimeRequestFor(variant.Options)
		if runtimeRequestForError != nil {
			test.Fatalf("%s: %v", variant.Name, runtimeRequestForError)
		}
		plain, runtimeRequestForError := native_runtime.RuntimeRequestFor(withoutRegion)
		if runtimeRequestForError != nil {
			test.Fatalf("%s without its region: %v", variant.Name, runtimeRequestForError)
		}
		regionInputs, plainInputs := Inputs(region), Inputs(plain)
		if !slices.Contains(regionInputs.Flags, flag) || slices.Contains(plainInputs.Flags, flag) {
			test.Errorf(
				"%s: the region's Inputs hold %q: %v, the plain one's: %v; want the region's alone",
				variant.Name,
				flag,
				slices.Contains(regionInputs.Flags, flag),
				slices.Contains(plainInputs.Flags, flag),
			)
		}
		for _, sides := range [][2]build_cache.Inputs{{regionInputs, plainInputs}, {plainInputs, regionInputs}} {
			for _, part := range sides[0].Flags {
				if part != flag && !strings.HasPrefix(part, "headers ") && !slices.Contains(sides[1].Flags, part) {
					test.Errorf(
						"%s: the requests with and without the region differ by %.80q too, not the region's flag",
						variant.Name,
						part,
					)
				}
			}
		}
		if !slices.Equal(regionInputs.Files, plainInputs.Files) ||
			!slices.Equal(regionInputs.Toolchain, plainInputs.Toolchain) ||
			regionInputs.Name != plainInputs.Name {
			test.Errorf(
				"%s: the requests with and without the region differ beyond their flags: %+v and %+v",
				variant.Name,
				regionInputs,
				plainInputs,
			)
		}
		if build_cache.NameKey(root, regionInputs) == build_cache.NameKey(root, plainInputs) {
			test.Errorf("%s: the region's archive and the plain one share a name key", variant.Name)
		}
		regionKey, keyError := build_cache.Key(root, regionInputs)
		if keyError != nil {
			test.Fatal(keyError)
		}
		plainKey, keyError := build_cache.Key(root, plainInputs)
		if keyError != nil {
			test.Fatal(keyError)
		}
		if regionKey == plainKey {
			test.Errorf("%s: the region's archive and the plain one share a key", variant.Name)
		}
	}
	if regions == 0 {
		test.Fatal("ProgramVariants names no program region")
	}
}
