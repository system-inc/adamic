package type_aware

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
)

// Generated controls are copied from profile_test.go at 7a10c877. Each mode
// owns the whole manifest; adding a source never moves an existing check.
const testVolumeProfileControlsShards = 2

// Keep the whole manifest together: its native global declaration is visible to
// native-console, and the original oracle checks the combined finding bytes.
func volumeProfileControlSources() []string {
	return append(volumeControls(),
		"function first(){const value=1;}function second(){const value=2;}",
		"const X=1;const C=class X<X>{m(){const X=2;}};",
		"const a=1;const b=2;function f(a:number,b:number){return a+b;}")
}

func volumeProfileControlsManifest(harness *harness) string {
	sources := volumeProfileControlSources()
	var paths []string
	for index, text := range sources {
		paths = append(paths, harness.write(fmt.Sprintf("control-%03d.ts", index), text+"\nexport {};\n"))
	}
	paths = append(
		paths,
		harness.write("native-globals.d.ts", "declare const console: {log():void};\n"),
		harness.write("native-console.ts", "const detached=console.log;\nexport {};\n"),
	)
	return harness.write("controls.manifest", strings.Join(paths, "\n")+"\n")
}

func volumeProfileHarness(test *testing.T) *harness {
	test.Helper()
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return &harness{test: test, repository: repository, directory: test.TempDir()}
}

// Go products retain the original build commands until GoBuild is available.
func volumeProfileStage0(harness *harness) string {
	return harness.stage0()
}

// typeAwareCompilerFiles are the sources a volume product's compilers are built from: stage 0 (./cmd/adamic) and the
// checker archive (./bridge/typescript_go/archive), each module file that pins what they import from outside the tree,
// and the rule packages cohere's oracle reads.
var typeAwareCompilerFiles = []string{
	"go.mod",
	"go.work",
	"cmd/adamic",
	"internal",
	"bridge/typescript_go",
	"cohere/go.mod",
	"cohere/go.sum",
	"cohere/internal",
	"cohere/policy",
	"cohere/rule_runner",
	"cohere/libraries/typescript_go/tsc/internal",
	"cohere/libraries/typescript_go/tsc/go.mod",
	"cohere/libraries/typescript_go/tsc/go.sum",
	"cohere/libraries/typescript_shim",
}

// typeAwareTrackedTypeScript lists the .ts files the tree carries under each root, relative to repository, in roots'
// order. The listing is key-time work (build_cache.Keying): every file it lists goes into a key's Files, so a .ts added
// or changed under a root moves that key by its bytes. Walked under Workshop's trace, it put every directory under
// stage1/cohere/lint into the read sets of the volume products and the type-symbol native, so deleting a doc file under
// a rule's evidence/ moved all five keys (#xfvshc6).
func typeAwareTrackedTypeScript(repository string, roots ...string) ([]string, error) {
	var files []string
	var walkError error
	build_cache.Keying(func() {
		for _, root := range roots {
			walkError = filepath.WalkDir(filepath.Join(
				repository,
				root,
			), func(path string, entry fs.DirEntry, pathError error) error {
				if pathError != nil {
					return pathError
				}
				// Only what the tree carries: lint's tests write stage1/cohere/lint/.generated/registry.ts into a
				// checkout, which a runner's source never has, and keyed it on Workshop alone (Planner's diff of
				// landable-7's tree).
				if !build_cache.Tracked(repository, path, entry.IsDir()) {
					if entry.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if !entry.IsDir() && strings.HasSuffix(path, ".ts") {
					relative, relativePathError := filepath.Rel(repository, path)
					if relativePathError != nil {
						return relativePathError
					}
					files = append(files, filepath.ToSlash(relative))
				}
				return nil
			})
			if walkError != nil {
				return
			}
		}
	})
	return files, walkError
}

// typeAwareCompilerKey is inputs keyed also by a volume product's compilers' sources, the TypeScript it compiles, the
// Go release and the C compiler the archive's cgo runs. It asks go nothing: go env and go list answer for the machine
// and checkout they run in, and a runner's answers keyed Workshop's products apart (#nm31pcn: typeaware_volume_lowered,
// and the corpus's stage 0, archives and oracle, on landable-6's tree a221706a).
func typeAwareCompilerKey(harness *harness, inputs build_cache.Inputs, sanitize bool) build_cache.Inputs {
	harness.test.Helper()
	keyed := inputs
	keyed.Files = append(slices.Clone(inputs.Files), typeAwareCompilerFiles...)
	// The key holds every .ts file tracked under lint and the stage-1 TypeScript by its bytes.
	// Reads: stage1/cohere/lint/*
	// Reads: stage1/typescript/*
	files, typeAwareTrackedTypeScriptError := typeAwareTrackedTypeScript(
		harness.repository,
		"stage1/cohere/type_aware",
		"stage1/cohere/lint",
		"stage1/typescript",
	)
	if typeAwareTrackedTypeScriptError != nil {
		harness.test.Fatal(typeAwareTrackedTypeScriptError)
	}
	keyed.Files = append(keyed.Files, files...)
	// cgo's C compiler: the CC toolchain.Environment runs the archive's go build with (clang where the caller sets
	// none, as on every Loom box), and clang for the sanitized archive, which sets CC itself. It reads no go:
	// Environment is this process's.
	compiler := typeAwareBuildSetting("CC")
	if sanitize {
		compiler = "clang"
	}
	keyed.Flags = append(slices.Clone(inputs.Flags), "CC="+compiler)
	keyed.Toolchain = []string{
		runtime.Version(),
		build_cache.CompilerReport("clang"),
		typeAwareCompilerReport(compiler),
	}
	return keyed
}

func volumeProfileNativeInputs(
	harness *harness,
	stage0, archive string,
	sanitize bool,
	name string,
	variant ...string,
) build_cache.Inputs {
	harness.test.Helper()
	archiveName, archiveFlags := "typeaware checker archive", ""
	if sanitize {
		archiveName += " asan"
		archiveFlags = "CC=clang CGO_CFLAGS=-O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all"
	}
	reproducible := strings.Join(build_cache.ReproducibleGoFlags(), " ")
	inputs := build_cache.Inputs{
		Name: name,
		Flags: []string{
			"build",
			"stage1/cohere/type_aware/volume_suite.ts",
			"--tsgo",
			"go build " + reproducible + " ./cmd/adamic",
			"archive=" + archiveName,
			"go build " + reproducible + " -buildmode=c-archive ./bridge/typescript_go/archive",
			archiveFlags,
			fmt.Sprintf("sanitize=%t", sanitize),
			"ADAMIC_NATIVE_SPLIT=" + os.Getenv("ADAMIC_NATIVE_SPLIT"),
		},
	}
	keyed := typeAwareCompilerKey(harness, inputs, sanitize)
	keyed.Flags = append(keyed.Flags, variant...)
	return keyed
}

func volumeProfileNative(
	typeawareHarness *harness,
	stage0, archive string,
	sanitize bool,
	name string,
	build func(*harness) string,
	variant ...string,
) string {
	inputs := volumeProfileNativeInputs(typeawareHarness, stage0, archive, sanitize, name, variant...)
	directory := build_cache.Product(typeawareHarness.test, inputs, func(directory string) error {
		local := &harness{test: typeawareHarness.test, repository: typeawareHarness.repository, directory: directory}
		product := build(local)
		return os.Rename(product, filepath.Join(directory, "volume"))
	})
	return filepath.Join(directory, "volume")
}

// This is compileLibrary + TSGoC from cmd/adamic, split before clang so each
// cold build unit can finish under the deadline. Both sanitizer modes use the
// exact same lowered C and the original BuildTsGo flags and runtime.
func volumeProfileControlsLowered(harness *harness, stage0 string) string {
	inputs := volumeProfileNativeInputs(harness, stage0, "", false, "typeaware volume lowered")
	directory := build_cache.Product(harness.test, inputs, func(directory string) error {
		program, loadError := load.Load(
			[]string{filepath.Join(harness.repository, "stage1/cohere/type_aware/volume_suite.ts")},
		)
		if loadError != nil {
			return loadError
		}
		program.EnableTsGo()
		ir, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			return lowerError
		}
		source, tsGoCError := native.TsGoC(ir)
		if tsGoCError != nil {
			return tsGoCError
		}
		return os.WriteFile(filepath.Join(directory, "volume.c"), []byte(source), 0o600)
	})
	return filepath.Join(directory, "volume.c")
}

func TestVolumeProfileControlsLower(test *testing.T) {
	test.Parallel()
	harness := volumeProfileHarness(test)
	volumeProfileControlsLowered(harness, volumeProfileStage0(harness))
}

type volumeProfileControlCase struct {
	name     string
	sanitize bool
}

func volumeProfileControlsCases() []volumeProfileControlCase {
	return []volumeProfileControlCase{{"controls", false}, {"controls-asan", true}}
}

func TestVolumeProfileControlsUnion(test *testing.T) {
	test.Parallel()
	cases := volumeProfileControlsCases()
	if len(cases) != testVolumeProfileControlsShards {
		test.Fatalf("controls enumeration: %d != %d", len(cases), testVolumeProfileControlsShards)
	}
	seen := map[string]int{}
	var keys []string
	for index := range volumeProfileControlSources() {
		keys = append(keys, fmt.Sprintf("control-%03d.ts", index))
	}
	keys = append(keys, "native-globals.d.ts", "native-console.ts")
	for _, controlCase := range cases {
		for _, key := range keys {
			seen[fmt.Sprintf("%s/asan=%t", key, controlCase.sanitize)]++
		}
	}
	for _, key := range keys {
		for _, mode := range []bool{false, true} {
			if count := seen[fmt.Sprintf("%s/asan=%t", key, mode)]; count != 1 {
				test.Fatalf("control union %s asan=%t: %d owners", key, mode, count)
			}
		}
	}
	test.Logf("controls union: %d live source/mode cases in %d shards", len(seen), len(cases))
}

func volumeProfileControlsBinary(typeawareHarness *harness, stage0, archive string, sanitize bool) string {
	test := typeawareHarness.test
	name := "typeaware volume"
	if sanitize {
		name += " asan"
	}
	lowered := volumeProfileControlsLowered(typeawareHarness, stage0)
	binary := volumeProfileNative(typeawareHarness, stage0, archive, sanitize, name, func(local *harness) string {
		source, readError := os.ReadFile(lowered)
		if readError != nil {
			test.Fatal(readError)
		}
		path := filepath.Join(local.directory, "volume")
		if typeAwareNativeBuildError := typeAwareNativeBuild(
			string(source),
			path,
			archive,
			sanitize,
		); typeAwareNativeBuildError != nil {
			test.Fatal(typeAwareNativeBuildError)
		}
		return path
	})
	return binary
}

func runVolumeProfileControls(test *testing.T, index int) {
	started := time.Now()
	controlCase := volumeProfileControlsCases()[index]
	typeawareHarness := volumeProfileHarness(test)
	var stage0 string
	var archive string
	var oracle string
	var builds sync.WaitGroup
	for _, job := range []struct {
		product *string
		build   func(*harness) string
	}{
		{&stage0, volumeProfileStage0},
		{&archive, func(harness *harness) string { return harness.archive(controlCase.sanitize) }},
		{&oracle, func(harness *harness) string { return volumeOracle(harness, "volume-oracle", "oracle_volume.go") }},
	} {
		local := volumeProfileHarness(test)
		builds.Add(1)
		go func() { defer builds.Done(); *job.product = job.build(local) }()
	}
	builds.Wait()
	if test.Failed() {
		return
	}
	test.Logf("setup: %.3fs", time.Since(started).Seconds())
	binary := volumeProfileControlsBinary(typeawareHarness, stage0, archive, controlCase.sanitize)
	checkStarted := time.Now()
	typeawareHarness.compare(
		controlCase.name,
		oracle,
		binary,
		filepath.Join(typeawareHarness.repository, "stage1/cohere/type_aware/testdata/tsconfig.json"),
		volumeProfileControlsManifest(typeawareHarness),
	)
	test.Logf("check after product fetch: %.3fs; cooked=false", time.Since(checkStarted).Seconds())
}

func TestVolumeProfileControls_000(test *testing.T) {
	test.Parallel()
	runVolumeProfileControls(test, 0)
}
func TestVolumeProfileControls_001(test *testing.T) {
	test.Parallel()
	runVolumeProfileControls(test, 1)
}

const testShadowIndexMissingBindingShards = 1

func TestShadowIndexMissingBindingUnion(test *testing.T) {
	test.Parallel()
	cases := []string{"missing-binding"}
	if len(cases) != testShadowIndexMissingBindingShards {
		test.Fatalf("missing-binding enumeration: %d != %d", len(cases), testShadowIndexMissingBindingShards)
	}
	seen := map[string]int{}
	for _, name := range cases {
		seen[name]++
	}
	for name, count := range seen {
		if count != 1 {
			test.Fatalf("%s: %d owners", name, count)
		}
	}
	test.Logf("missing-binding union: %d cases", len(cases))
}
