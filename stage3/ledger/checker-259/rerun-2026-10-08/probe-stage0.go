// Tooling for the checker ledger. This loads witnesses without invoking lowering.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/internal/load"
)

func main() {
	if runError := run(os.Args[1:]); runError != nil {
		// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
		fmt.Fprintln(os.Stderr, "probe-stage0:", runError)
		os.Exit(1)
	}
}

// run loads each name in arguments, or all of them as one program after --whole, and writes one JSON line for each
// load: its checker diagnostics, or the error that stopped it.
func run(arguments []string) error {
	names := arguments
	whole := len(names) > 0 && names[0] == "--whole"
	if whole {
		names = names[1:]
	}
	for _, name := range names {
		paths := []string{name}
		if whole {
			paths = names
			name = "<whole>"
		}
		var loadError error
		if os.Getenv("LEDGER_STRICT") == "1" {
			tree := os.Getenv("LEDGER_TREE")
			configurationPath := filepath.Join(tree, "src/compiler/tsconfig.json")
			data, readError := os.ReadFile(configurationPath)
			if readError != nil {
				return fmt.Errorf("reading the compiler's configuration: %w", readError)
			}
			if strings.Count(string(data), `"types": ["node"]`) != 1 {
				return fmt.Errorf("unexpected compiler config shape in %s", configurationPath)
			}
			configuration := strings.Replace(
				string(data),
				`"types": ["node"]`,
				`"types": ["node"], "noUncheckedIndexedAccess": true, "exactOptionalPropertyTypes": true, "useUnknownInCatchVariables": true, "strictBindCallApply": true`,
				1,
			)
			if os.Getenv("LEDGER_PROFILE") == "census" {
				configuration = `{"compilerOptions":{"strict":true,"noUncheckedIndexedAccess":true,"exactOptionalPropertyTypes":true,"erasableSyntaxOnly":false,"verbatimModuleSyntax":true,"allowImportingTsExtensions":true,"noEmit":true,"module":"ESNext","moduleDetection":"force","moduleResolution":"Bundler","target":"ES2024","lib":["es2024"],"types":["node"]},"include":["**/*"]}`
			}
			_, loadError = load.LoadOverlay(paths, map[string]string{configurationPath: configuration})
		} else {
			_, loadError = load.Load(paths)
		}
		result := struct {
			File        string   `json:"file"`
			Diagnostics []string `json:"diagnostics"`
			Error       string   `json:"error,omitempty"`
		}{File: name, Diagnostics: []string{}}
		if loadError != nil {
			if check, ok := loadError.(*load.CheckError); ok {
				result.Diagnostics = check.Diagnostics
			} else {
				result.Error = loadError.Error()
			}
		}
		data, encodeError := json.Marshal(result)
		if encodeError != nil {
			return fmt.Errorf("encoding the result for %s: %w", name, encodeError)
		}
		if _, printError := fmt.Println(string(data)); printError != nil {
			return fmt.Errorf("writing the result for %s: %w", name, printError)
		}
		if whole {
			break
		}
	}
	return nil
}
