package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
)

// Compiler workers amortize startup without giving up the original process isolation: a hung
// checker can still be killed at the two-minute deadline. Each request owns a fresh load.Program.
func init() {
	if len(os.Args) != 2 || os.Args[1] != "--compiler-worker" {
		return
	}
	decoder := json.NewDecoder(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for {
		var path string
		if decodeError := decoder.Decode(&path); decodeError != nil {
			os.Exit(0)
		}
		if encodeError := encoder.Encode(recordExecution(compileInProcess(path))); encodeError != nil {
			os.Exit(1)
		}
	}
}

func compileInProcess(path string) (result execution) {
	defer func() {
		if value := recover(); value != nil {
			result = execution{Exit: 2, Stderr: fmt.Sprintf("panic: %v\n", value)}
		}
		if len(result.Stdout) > 16<<20 || len(result.Stderr) > 16<<20 {
			result = execution{Exit: -1, Stderr: "command output exceeded capture limit\n"}
		}
	}()
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		var checkError *load.CheckError
		var diagnostic strings.Builder
		if errors.As(loadError, &checkError) {
			for _, text := range checkError.Diagnostics {
				fmt.Fprintln(&diagnostic, text)
			}
		} else {
			fmt.Fprintf(&diagnostic, "adamic: %v\n", loadError)
		}
		return execution{Exit: 1, Stderr: diagnostic.String()}
	}
	lowered, lowerError := lower.Lower(context.Background(), loaded)
	if lowerError != nil {
		return execution{Exit: 1, Stderr: "adamic: " + lowerError.Error() + "\n"}
	}
	if native.UsesTsGo(lowered) {
		return execution{Exit: 1, Stderr: "adamic: tsgo requires a native build with --tsgo <archive>\n"}
	}
	code := native.C(lowered)
	if len(code) > 16<<20 {
		return execution{Exit: -1, Stderr: "command output exceeded capture limit\n"}
	}
	return execution{Stdout: code}
}
