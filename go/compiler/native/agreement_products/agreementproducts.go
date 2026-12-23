// Package agreement_products is go/compiler/lower's native agreement binaries as lean build_cache products: each row
// that runs a program natively fetches the binary its C builds, and TestProduct_LowerAgreementNative builds every one
// ahead.
//
// Built as plain products, each traced window held the whole process's reads, so the 14 builds read each other's, a
// ring Loom refuses to record (#kfjqsnh, #egjbcre). So each is a LeanProductOf build (BuildAgreementNative), keyed by
// its own window and what it's handed: the C, a file of the lower agreement C (C, a product of its own, built ahead by
// TestProduct_LowerAgreementC), and the runtime archive its features need, found first as runtime_products' own
// product. It builds through native.BuildLean, which reads nothing of the process, and the code that build reaches is
// the files it's keyed by (NativeFiles). The recipe is here, not in lower's tests, since build_cache builds lean only
// for a package it has reviewed (its leanCallers), and the C's build is here too, since it runs stage 0 rather than
// lowering in process: a package that imported go/compiler/lower couldn't be imported by lower's own tests.
package agreement_products

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// NativeFiles are go/compiler/native's and go/compiler/native_runtime's files defining everything native.BuildLean
// reaches, which an agreement native's lean recipe keys as files: runtime_products'
// TestTheLeanBuildReachesOnlyItsDeclaredFiles holds BuildLean to them, its reach into go/compiler/native_runtime with
// it, and the rest of go/compiler/native, the compiler, is no input of the binary. The runtime is keyed as the archive
// it's handed.
func NativeFiles() []string {
	return []string{
		"go/compiler/native/lean_build.go",
		"go/compiler/native/native.go",
		"go/compiler/native/regexp_compiler_library.go",
		"go/compiler/native_runtime/jobserver.go",
		"go/compiler/native_runtime/library.go",
		"go/compiler/native_runtime/runtime_request.go",
		"go/compiler/native_runtime/options.go",
		"go/compiler/native_runtime/target.go",
	}
}

// Product is the directory holding the native agreement binary, native, that the C at source, a file of the lower
// agreement C (FindC), builds, linked with the runtime archive in archive (a runtime_products product's directory).
// split is ADAMIC_NATIVE_SPLIT as the caller read it: native.BuildLean builds one translation unit, and a split build
// reads the unit cache, so split on is refused. held is the inputs of the archive's own product (NativeInputs).
//
// clang is found here, outside the build's window, as Build finds it (toolchain.Path), keyed by its report under the
// binary's triple (build_cache.Tool, which names what it is and never where), and handed to the build by its absolute
// path, the third of handed.Paths: a handed path never keys, so the key is the same on every machine running the same
// clang, and the window values what it reads there by content. A Flags entry would key the path's spelling, per box.
func Product(test testing.TB, source string, archive string, held build_cache.Inputs, split string) string {
	test.Helper()
	if split == "1" {
		test.Fatal(
			"ADAMIC_NATIVE_SPLIT=1: an agreement native is built lean, in one translation unit (native.BuildLean)",
		)
	}
	compiler, pathError := toolchain.Path("clang")
	if pathError != nil {
		test.Fatal(pathError)
	}
	// A C its test wrote, outside every product, is a read under the temporary directory, which a traced window can
	// only refuse as temp not made by this run (#egjbcre): refused here first, on every machine, naming where it came
	// from.
	if !strings.HasPrefix(build_cache.Relative(source), "<build cache>/") {
		test.Fatalf(
			"agreement_products: the C at %s isn't a product's: hand a native the lower agreement C's <name>/main.c (FindC)",
			source,
		)
	}
	code, readError := os.ReadFile(source)
	if readError != nil {
		test.Fatal(readError)
	}
	inputs, inputsError := NativeInputs(build_cache.Absolute("<repository>"), code, compiler, held, split)
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	return build_cache.LeanProductOf(
		test,
		build_cache.Handed{Inputs: inputs, Paths: []string{source, archive, compiler}},
		BuildAgreementNative,
	)
}

// NativeInputs key the native agreement binary of code, compiled with compiler and linked with the archive held keys,
// in the tree at root. The C is held by what it holds, since most edits of the compiler emit the same C, and by the
// key of the product it comes from each of them would build every binary again. The archive is held by its product's
// key: the C includes system headers of its own, which that key names and the archive's bytes don't say.
func NativeInputs(
	root string,
	code []byte,
	compiler string,
	held build_cache.Inputs,
	split string,
) (build_cache.Inputs, error) {
	// clang's report is read under the triple the binary is built for, which picks clang's config files (#5xsd2ha).
	resolved, resolveTargetError := native_runtime.ResolveTarget(options())
	if resolveTargetError != nil {
		return build_cache.Inputs{}, resolveTargetError
	}
	return build_cache.HoldingProducts(root, build_cache.Inputs{
		// v3: a lean build of what it's handed, keyed by its own window (#egjbcre).
		Name:  "lower agreement native v3",
		Files: append(NativeFiles(), "go/compiler/native/agreement_products"),
		Flags: append(
			native_runtime.Flags(options()),
			fmt.Sprintf("C=%x", sha256.Sum256(code)),
			"ADAMIC_NATIVE_SPLIT="+split,
		),
		Toolchain: append(platform(), build_cache.Tool(compiler, "--target="+resolved.Target, "--version")),
	}, held)
}

// BuildAgreementNative builds what it's handed, the C, the archive's directory and clang, into directory as native.
// It's a top-level function of what it's handed alone (build_cache.LeanProductOf), but for one ambient handle: the
// process's compile jobserver (compiler_job_server.Process), the only thing it takes that it isn't handed, since a
// named build can't close over its caller's. The jobserver decides when clang runs, never what it writes: BuildLean's
// binary is the same bytes under none, one token and eight (go/compiler/lower's
// TestNativeAgreementLeanBuildIsBuildsBytes).
func BuildAgreementNative(handed build_cache.Handed, directory string) error {
	if len(handed.Paths) != 3 {
		return fmt.Errorf("agreement_products: handed %q, want the C, the archive's directory and clang", handed.Paths)
	}
	jobserver, processError := compiler_job_server.Process()
	if processError != nil {
		return processError
	}
	return native.BuildLean(
		handed.Paths[2],
		handed.Paths[0],
		handed.Paths[1],
		filepath.Join(directory, "native"),
		options(),
		jobserver,
	)
}

// options are what every agreement native is compiled with: native, unsanitized, as a user's build.
// platform is the build's goos and goarch, toolchain.Platform of the environment, as native's builds and cgo's
// compilers read it: a key holding this process's `runtime.GOOS` and `runtime.GOARCH` would key a cross build as the
// host's (#5xsd2ha).
func platform() []string {
	goos, goarch := toolchain.Platform(os.Environ())
	return []string{goos, goarch}
}

func options() native_runtime.Options {
	return native_runtime.Options{}
}
