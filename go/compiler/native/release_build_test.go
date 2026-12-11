package native

import (
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// -Wcast-function-type-strict joined with the closure convention (area-next): a closure called
// through the wrong code type fails to compile instead of running. {triple} is this host's (pinnedTriples), which every
// native build names before -pthread (#5xsd2ha).
const historicalCommonFlags = "-std=c11 -Wall -Wextra -Werror -Wcast-function-type-strict -pedantic -Wno-unused-variable -Wno-unused-but-set-variable -Wno-unused-function -Wno-unused-parameter -Wno-self-assign -ffp-contract=off -fno-optimize-sibling-calls --target={triple} -pthread"

// pinnedTriples mirrors toolchain's table as literals, so the pin below holds its triple independently of the code it
// checks: a row the table changes reddens it, where ResolveTarget would carry the change into both sides.
var pinnedTriples = map[[2]string]string{
	{"linux", "amd64"}:  "x86_64-linux-gnu",
	{"linux", "arm64"}:  "aarch64-linux-gnu",
	{"darwin", "arm64"}: "arm64-apple-macosx",
	{"darwin", "amd64"}: "x86_64-apple-macosx",
}

// These literals pin order and bytes to the policy before link-time optimization, independently of Flags. The build
// is this host's, as a Loom unit's `GOOS` and `GOARCH` are the box's own and the tests that set them aren't parallel,
// so they've finished first.
func TestNonShippingFlagsStayIdentical(test *testing.T) {
	test.Parallel()
	triple, found := pinnedTriples[[2]string{goruntime.GOOS, goruntime.GOARCH}]
	if !found {
		test.Skipf("%s/%s has no native target", goruntime.GOOS, goruntime.GOARCH)
	}
	common := strings.Replace(historicalCommonFlags, "{triple}", triple, 1)
	for _, release := range []bool{false, true} {
		for _, row := range []struct {
			name    string
			options native_runtime.Options
			suffix  string
		}{
			{"counted", native_runtime.Options{Release: release, Count: true}, " -DADAMIC_COUNT -O2"},
			{
				"thread sanitized",
				native_runtime.Options{Release: release, ThreadSanitize: true},
				" -O1 -g -fsanitize=thread -DADAMIC_TSAN_TEST",
			},
			{
				"sanitized",
				native_runtime.Options{Release: release, Sanitize: true},
				" -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all -fsanitize-undefined-strip-path-components=-1",
			},
			{
				"oracle counts",
				native_runtime.Options{Release: release, Sanitize: true, Count: true},
				" -DADAMIC_COUNT -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all -fsanitize-undefined-strip-path-components=-1",
			},
			{
				"slab probe",
				native_runtime.Options{Release: release, Sanitize: true, Count: true, Slabs: true, Cpu: "haswell"},
				" -DADAMIC_COUNT -DADAMIC_SLABS -march=haswell -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all -fsanitize-undefined-strip-path-components=-1",
			},
		} {
			want := strings.ReplaceAll(common+row.suffix, " ", "\x00")
			for _, got := range [][]string{native_runtime.Flags(row.options), LinkFlags(row.options)} {
				if strings.Join(got, "\x00") != want {
					test.Errorf("%s release=%v: got %q, want %q", row.name, release, got, want)
				}
			}
		}
	}
	want := strings.ReplaceAll(common+" -O2", " ", "\x00")
	for _, got := range [][]string{
		native_runtime.Flags(native_runtime.Options{}),
		LinkFlags(native_runtime.Options{}),
	} {
		if strings.Join(got, "\x00") != want {
			test.Errorf("ordinary oracle/test flags changed: %q", got)
		}
	}
}

func TestReleaseFlagsReachLink(test *testing.T) {
	test.Parallel()
	options := native_runtime.Options{Release: true}
	compile, link := native_runtime.Flags(options), LinkFlags(options)
	if !slices.Contains(compile, "-flto=thin") {
		test.Fatal("shipped release is not ThinLTO")
	}
	if len(link) < len(compile) || !slices.Equal(compile, link[:len(compile)]) {
		test.Fatal("link lost or reordered compilation flags")
	}
	if goruntime.GOOS != "darwin" && !slices.Contains(link, "-fuse-ld=lld") {
		test.Fatal("release link is not using lld")
	}
}

func TestReleaseArithmeticIsNeverFused(test *testing.T) {
	test.Parallel()
	cpu, why, ok := fusingProcessor()
	if !ok {
		test.Skip(why)
	}
	binary := filepath.Join(test.TempDir(), "release")
	if buildError := Build(fusedHarness, binary, native_runtime.Options{Release: true, Cpu: cpu}); buildError != nil {
		test.Fatal(buildError)
	}
	if got := runWithInput(test, "", binary); got != "0 0 0\n" {
		test.Fatalf("shipped arithmetic differs: %q", got)
	}
	// This changes only the actual program compilation/link command, not the runtime.
	// With the semantic option omitted, clang's default contraction must be observable.
	source := filepath.Join(test.TempDir(), "fused.c")
	if writeError := os.WriteFile(source, []byte(fusedHarness), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	library, runtimeLibraryError := native_runtime.RuntimeLibrary("", native_runtime.Options{Release: true, Cpu: cpu})
	if runtimeLibraryError != nil {
		test.Fatal(runtimeLibraryError)
	}
	flags := slices.DeleteFunc(
		LinkFlags(native_runtime.Options{Release: true, Cpu: cpu}),
		func(flag string) bool { return flag == "-ffp-contract=off" },
	)
	flags = append(flags, "-o", binary, source)
	flags = append(flags, native_runtime.RuntimeLinkFlags(library)...)
	flags = append(flags, "-lm")
	if output, combinedOutputError := exec.Command("clang", flags...).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("mutant compile: %v\n%s", combinedOutputError, output)
	}
	if got := runWithInput(test, "", binary); got == "0 0 0\n" {
		test.Fatal("link contraction-option mutant survived")
	}
	test.Log("link-only -ffp-contract=off omission caught by arithmetic output")
}
