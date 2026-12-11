// json_types supplies the oracle's source loader with type descriptors, not lowered code.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"os"
)

func main() {
	program, loadError := load.Load(os.Args[1:])
	if loadError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, loadError)
		os.Exit(1)
	}
	sources, decodeJsonSourcesError := lower.DecodeJsonSources(context.Background(), program)
	if decodeJsonSourcesError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, decodeJsonSourcesError)
		os.Exit(1)
	}
	if encodeError := json.NewEncoder(os.Stdout).Encode(sources); encodeError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, encodeError)
		os.Exit(1)
	}
}
