package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/system-inc/adamic/go/internal/worker"
)

func workerCommand(arguments []string) int {
	entry, output := arguments[0], ""
	var names []string
	for index := 1; index < len(arguments); index++ {
		flag := arguments[index]
		index++
		if index >= len(arguments) {
			// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
			fmt.Fprintln(os.Stderr, usage)
			return 2
		}
		switch flag {
		case "--out":
			if output != "" {
				// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
				fmt.Fprintln(os.Stderr, usage)
				return 2
			}
			output = arguments[index]
		case "--wasm":
			for _, name := range strings.Split(arguments[index], ",") {
				if name == "" {
					// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
					fmt.Fprintln(os.Stderr, "adamic: --wasm requires function names; fix: use --wasm first,second")
					return 2
				}
				names = append(names, name)
			}
		default:
			// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
			fmt.Fprintln(os.Stderr, usage)
			return 2
		}
	}
	if output == "" {
		// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	options := worker.Options{Wasm: names, BuildWasm: func(entry, module, abi string, names []string) error {
		arguments := []string{"--target", "wasm32-wasi", "--abi-json", abi}
		for _, name := range names {
			arguments = append(arguments, "--export", name)
		}
		if code := buildWithExports(entry, module, arguments, true); code != 0 {
			return fmt.Errorf(
				"worker: Wasm build refused; fix: use ABI version 1 signatures and a configured WASI toolchain",
			)
		}
		return nil
	}}
	if buildWithError := worker.BuildWith(entry, output, options); buildWithError != nil {
		// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "adamic: "+relative(buildWithError.Error()))
		return 1
	}
	return 0
}
