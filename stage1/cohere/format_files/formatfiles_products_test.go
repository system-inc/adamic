package format_files

import (
	"github.com/system-inc/adamic/internal/build_cache"
	"os"
	"path/filepath"
	"testing"
)

// Each product is a separate build-phase unit. The recipes and cache keys are
// shared with shard preparation; no unit relies on another test having run.
func TestProduct_FormatfilesFindsGoOracle(test *testing.T) {
	test.Parallel()
	binary, _ := formatfilesOracle(test)
	build_cache.RequireArtifacts(
		test,
		filepath.Dir(binary),
		build_cache.Artifact{Name: filepath.Base(binary), Executable: true, Arguments: []string{"-test.list=^$"}},
	)
}

func TestProduct_FormatfilesNative(test *testing.T) {
	test.Parallel()
	product := formatfilesPreparedPort(test)
	requireFormatfilesBinary(test, product.binary)
	build_cache.RequireArtifacts(
		test,
		filepath.Dir(product.javascript),
		build_cache.Artifact{Name: filepath.Base(product.javascript)},
	)
}

// Used by the macOS leak check; building it also works on Linux.
func TestProduct_FormatfilesNativeUnsanitized(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesUnsanitized(test))
}

func TestProduct_FormatfilesNativeAdamicFilesDeclined(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 0).binary)
}

func TestProduct_FormatfilesNativeBareAdamicName(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 1).binary)
}

func TestProduct_FormatfilesNativeUppercaseAdamicExtension(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 2).binary)
}

func TestProduct_FormatfilesNativeJavaScriptLowercase(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 3).binary)
}

func TestProduct_FormatfilesNativeUtf16Sort(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 4).binary)
}

func TestProduct_FormatfilesNativeLinkLoop(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 5).binary)
}

func TestProduct_FormatfilesNativeQuoteDel(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 6).binary)
}

func TestProduct_FormatfilesNativeQuoteMark(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 7).binary)
}

func TestProduct_FormatfilesNativeDanglingLink(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 8).binary)
}

func TestProduct_FormatfilesNativeTrailingDot(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 9).binary)
}

func TestProduct_FormatfilesNativeDanglingGit(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 10).binary)
}

func TestProduct_FormatfilesNativeDanglingPrettierignore(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 11).binary)
}

func TestProduct_FormatfilesNativeRefusalNamesCohereSettings(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 12).binary)
}

func TestProduct_FormatfilesNativeRefusalNamesNexusCohereSettings(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 13).binary)
}

func TestProduct_FormatfilesNativeIndexUnlisted(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 14).binary)
}

func TestProduct_FormatfilesNativeRepositoryIsRoot(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 15).binary)
}

func TestProduct_FormatfilesNativeOnlyRootGitignore(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 16).binary)
}

func TestProduct_FormatfilesNativeGoVendorEntered(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 17).binary)
}

func TestProduct_FormatfilesNativeGoWorkNotAModule(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 18).binary)
}

func TestProduct_FormatfilesNativeGoModDirectoryAModule(test *testing.T) {
	test.Parallel()
	requireFormatfilesBinary(test, formatfilesPreparedMutant(test, 19).binary)
}

func requireFormatfilesBinary(test *testing.T, binary string) {
	test.Helper()
	manifest := filepath.Join(test.TempDir(), "empty-manifest")
	if writeError := os.WriteFile(manifest, nil, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	build_cache.RequireArtifacts(
		test,
		filepath.Dir(binary),
		build_cache.Artifact{Name: filepath.Base(binary), Executable: true, Arguments: []string{manifest}},
	)
}
