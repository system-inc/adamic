// Command adamic-split prints the IR proof for each Wasm boundary decision.
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/internal/split"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
func run(commandLineArguments []string, output, errors io.Writer) int {
	if len(commandLineArguments) != 1 {
		// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
		fmt.Fprintln(errors, "usage: adamic-split <file.a>")
		return 2
	}
	source, loadError := load.Load(commandLineArguments)
	if loadError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(errors, loadError)
		return 1
	}
	program, lowerError := lower.Lower(context.Background(), source)
	if lowerError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(errors, lowerError)
		return 1
	}
	if printError := split.Print(output, split.Analyze(program)); printError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(errors, printError)
		return 1
	}
	return 0
}
