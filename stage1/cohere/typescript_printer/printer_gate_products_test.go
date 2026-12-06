package typescript_printer

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/typescript_printer/oracles"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/compiler_inputs"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/native"
)

// printerGateEntry is a family's port: expressions' main.ts, statements' statementsMain.ts, documents' docMain.ts.
func printerGateEntry(family string) string {
	switch family {
	case "statements":
		return "statementsMain.ts"
	case "documents":
		return "docMain.ts"
	}
	return "main.ts"
}

// printerGateLoweredFiles are what a family's lowering reads: the compiler, which runs in this process, so its code is
// in the key by name (compiler_inputs.Lowering), not cohere whole, whose TypeScript submodule a populated tree hashed
// for every lookup (#4ycgm2n); then the port and the TypeScript it imports. TestPrinterGateLoweredKeyCoversWhatItReads
// holds it to what the loader reads.
func printerGateLoweredFiles() []string {
	return append(compiler_inputs.Lowering(), "stage1/cohere/typescript_printer", "stage1/typescript")
}

func printerGateLowered(test *testing.T, family string) string {
	test.Helper()
	return oracles.PrinterGateOnce(test, "lowered-"+family, func() string {
		entry := printerGateEntry(family)
		path, absolutePathError := filepath.Abs(entry)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		return build_cache.Product(test, build_cache.Inputs{
			Name:      "tsprinter-lowered-" + family + "-v3",
			Files:     printerGateLoweredFiles(),
			Flags:     []string{"entry=" + entry},
			Toolchain: []string{build_cache.Tool("go", "version"), runtime.Version(), runtime.GOOS, runtime.GOARCH},
		}, func(dir string) error {
			program := lowered(test, path)
			if writeError := os.WriteFile(dir+"/port.c", []byte(native.C(program)), 0o644); writeError != nil {
				return writeError
			}
			return os.WriteFile(dir+"/program.mjs", []byte(javascript.JavaScript(program)), 0o644)
		})
	})
}

func printerGateNative(test *testing.T, family string, sanitize bool) string {
	test.Helper()
	name := fmt.Sprintf("native-%s-%t", family, sanitize)
	return oracles.PrinterGateOnce(test, name, func() string {
		lowered := printerGateLowered(test, family)
		source, readError := os.ReadFile(lowered + "/port.c")
		if readError != nil {
			test.Fatal(readError)
		}
		options := native_runtime.Options{Sanitize: sanitize, Split: true, Jobs: 4}
		flags := append(
			[]string{"C sha256=" + oracles.StatementBytesHash(source), "split=true", "jobs=4"},
			native_runtime.Flags(options)...,
		)
		for _, variable := range []string{
			"ADAMIC_NATIVE_SPLIT",
			"CPATH",
			"C_INCLUDE_PATH",
			"LIBRARY_PATH",
			"SDKROOT",
			"MACOSX_DEPLOYMENT_TARGET",
		} {
			flags = append(flags, variable+"="+os.Getenv(variable))
		}
		return build_cache.Product(test, build_cache.Inputs{
			Name: "tsprinter-" + name + "-v2", Files: []string{
				"internal/native",
				"internal/native_runtime",
				"stage1/cohere/typescript_printer/printer_gate_products_test.go",
			}, Flags: flags,
			Toolchain: []string{
				build_cache.CompilerReport("clang"),
				build_cache.Tool("ar", "--version"),
				build_cache.Tool("ld", "--version"),
				runtime.Version(),
				runtime.GOOS,
				runtime.GOARCH,
			},
		}, func(dir string) error { return native.Build(string(source), dir+"/port", options) })
	})
}

func printerGateFamilyProducts(test *testing.T, family string) tsPrinterProducts {
	test.Helper()
	path, absolutePathError := filepath.Abs(printerGateEntry(family))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return tsPrinterProducts{
		source:    path,
		backend:   printerGateLowered(test, family) + "/program.mjs",
		sanitized: printerGateNative(test, family, true) + "/port",
		release:   printerGateNative(test, family, false) + "/port",
	}
}

func TestProduct_TsPrinterExpressionsLowered(test *testing.T) {
	test.Parallel()
	printerGateLowered(test, "expressions")
}
func TestProduct_TsPrinterExpressionsSanitized(test *testing.T) {
	test.Parallel()
	printerGateNative(test, "expressions", true)
}
func TestProduct_TsPrinterExpressionsRelease(test *testing.T) {
	test.Parallel()
	printerGateNative(test, "expressions", false)
}
func TestProduct_TsPrinterStatementsLowered(test *testing.T) {
	test.Parallel()
	printerGateLowered(test, "statements")
}
func TestProduct_TsPrinterStatementsSanitized(test *testing.T) {
	test.Parallel()
	printerGateNative(test, "statements", true)
}
func TestProduct_TsPrinterStatementsRelease(test *testing.T) {
	test.Parallel()
	printerGateNative(test, "statements", false)
}

// The document port's lowered program and natives are products, as expressions' and statements' are: building the
// sanitized native inside TestDocumentsAgainstGoAndPrettier was 5.8 of its 10.6 s alone on one core, and most of its
// 65.5 s at load 37 on Cloud, which reddened a lint-only change by the time budget (#g7a9yd3).
func TestProduct_TsPrinterDocumentsLowered(test *testing.T) {
	test.Parallel()
	printerGateLowered(test, "documents")
}
func TestProduct_TsPrinterDocumentsSanitized(test *testing.T) {
	test.Parallel()
	printerGateNative(test, "documents", true)
}
func TestProduct_TsPrinterDocumentsRelease(test *testing.T) {
	test.Parallel()
	printerGateNative(test, "documents", false)
}
