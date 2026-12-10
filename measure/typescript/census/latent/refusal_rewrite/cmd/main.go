package main

import (
	"flag"
	"fmt"
	"github.com/system-inc/adamic/measure/typescript/census/latent/refusal_rewrite"
	"os"
)

func main() {
	input := flag.String("input", "", "the compiler/lower file that declares lowering.refuse")
	output := flag.String("output", "", "scratch overlay output")
	flag.Parse()
	source, runError := os.ReadFile(*input)
	if runError == nil {
		var rewritten []byte
		rewritten, runError = refusal_rewrite.Rewrite(source)
		if runError == nil {
			runError = os.WriteFile(*output, rewritten, 0o600)
		}
	}
	if runError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, runError)
		os.Exit(1)
	}
}
