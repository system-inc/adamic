package css

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
)

func TestProduct_CssPrinterSanitizedAndLowered(test *testing.T) {
	test.Parallel()
	requireCssPrinter(test, cssPrinterProduct(test, -1))
}
func TestProduct_CssPrinterSemicolonMutant(test *testing.T) {
	test.Parallel()
	requireCssPrinter(test, cssPrinterProduct(test, 0))
}
func TestProduct_CssPrinterIndentMutant(test *testing.T) {
	test.Parallel()
	requireCssPrinter(test, cssPrinterProduct(test, 1))
}
func TestProduct_CssPrinterWidthMutant(test *testing.T) {
	test.Parallel()
	requireCssPrinter(test, cssPrinterProduct(test, 2))
}
func TestProduct_CssPrinterDarwinLeaks(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "darwin" {
		test.Skip("macOS leaks requires an unsanitized executable")
	}
	requireCssPrinter(test, cssPrinterProduct(test, 3))
}

func requireCssPrinter(test *testing.T, product cssExecutable) {
	test.Helper()
	manifest := filepath.Join(test.TempDir(), "empty-manifest")
	if writeError := os.WriteFile(manifest, nil, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	build_cache.RequireArtifacts(
		test,
		filepath.Dir(product.binary),
		build_cache.Artifact{Name: "native", Executable: true, Arguments: []string{manifest}},
		build_cache.Artifact{Name: "main.c"},
		build_cache.Artifact{Name: "main.mjs"},
		build_cache.Artifact{Name: "sources/css/print_main.ts"},
	)
}
