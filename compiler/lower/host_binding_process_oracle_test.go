package lower

import (
	"encoding/gob"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/compiler/ir"
	"github.com/system-inc/adamic/compiler/load"
)

// Ordinary runs check that the real table refuses all three typed process declarations. The row
// matches unknown exactly, so these fixtures must stop at their declarations. With the oracle
// environment set, this test runs alone in a subprocess with a synthetic row to exercise the model
// judgment and read representation. Isolation keeps that private replacement out of parallel tests.
func TestHostBindingProcessOracleIr(test *testing.T) {
	test.Parallel()
	of := os.Getenv("ADAMIC_PROCESS_ORACLE_TYPE")
	if of == "" {
		for _, of := range []string{"boolean", "string", "number"} {
			test.Run(of, func(test *testing.T) {
				test.Parallel()
				path, absolutePathError := filepath.Abs(
					filepath.Join(
						"..", "..", "internal", "oracle", "testdata", "host_bindings", "process_browser_"+of, "main.ts",
					),
				)
				if absolutePathError != nil {
					test.Fatal(absolutePathError)
				}
				loaded, loadError := load.Load([]string{path})
				if loadError != nil {
					test.Fatal(loadError)
				}
				_, lowerError := Lower(test.Context(), loaded)
				var notYet *NotYet
				var refused *Refused
				var where string
				var what string
				switch {
				case errors.As(lowerError, &notYet):
					where, what = notYet.Where, notYet.What
				case errors.As(lowerError, &refused):
					where, what = refused.Where, refused.What
				}
				want := filepath.Join(filepath.Dir(path), "core.ts") + ":3:1"
				if where != want || what != "an ambient value declaration" {
					test.Fatalf("want an ambient value declaration stop at %s, got %v", want, lowerError)
				}
			})
		}
		return
	}
	if flag.Lookup("test.run").Value.String() != "^TestHostBindingProcessOracleIr$" {
		test.Fatal("the typed-row builder must be the only selected test")
	}
	switch of {
	case "boolean", "string", "number":
	default:
		test.Fatalf("no synthetic process row for %q", of)
	}
	output := os.Getenv("ADAMIC_PROCESS_ORACLE_IR")
	if output == "" {
		test.Fatal("no oracle IR destination")
	}
	rows, hostBindingsError := load.HostBindings()
	if hostBindingsError != nil {
		test.Fatal(hostBindingsError)
	}
	for index := range rows {
		if rows[index].Name == "process" && rows[index].Declaration.File == "core.ts" {
			rows[index].Declaration.Type = "{ nextTick?: unknown; browser?: " + of + "; } | undefined"
		}
	}
	previous := hostBindingRows
	hostBindingRows = func() ([]load.HostBinding, error) { return rows, nil }
	test.Cleanup(func() { hostBindingRows = previous })
	path, absolutePathError := filepath.Abs(
		filepath.Join("..", "..", "internal", "oracle", "testdata", "host_bindings", "process_browser_"+of, "main.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerError := Lower(test.Context(), loaded)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	file, createError := os.Create(output)
	if createError != nil {
		test.Fatal(createError)
	}
	ir.RegisterGob()
	encodeError := gob.NewEncoder(file).Encode(program)
	// The parent reads the file once this process exits, so a close that fails is an IR it can't trust.
	closeError := file.Close()
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if closeError != nil {
		test.Fatal(closeError)
	}
}
