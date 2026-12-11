// The real driver is supplied by make_overlay.py; ordinary builds cannot invoke the measurement API.
package main

import (
	"fmt"
	"os"
)

func main() {
	// Ignored: exit 2 already reports the refusal, and stderr is the only place left to say why.
	fmt.Fprintln(os.Stderr, "build with the scratch latent census overlay")
	os.Exit(2)
}
