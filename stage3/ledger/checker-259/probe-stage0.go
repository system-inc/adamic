// Tooling for the checker ledger. This loads witnesses without invoking lowering.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/system-inc/adamic/internal/load"
)

func main() {
	names := os.Args[1:]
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
		_, loadError := load.Load(paths)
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
			// Invariant: a result holds strings and a list of them, which always encode as JSON.
			panic(encodeError)
		}
		if _, printError := fmt.Println(string(data)); printError != nil {
			// Ignored: exit 1 already reports the failed write, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "probe-stage0: writing a result: "+printError.Error())
			os.Exit(1)
		}
		if whole {
			break
		}
	}
}
