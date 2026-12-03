// lint-registry prepares static imports before building the stage 1 lint driver.
package main

import (
	"flag"
	"fmt"
	"github.com/system-inc/adamic/stage1/cohere/lint/registry"
	"os"
)

func main() {
	root := flag.String("root", "stage1/cohere/lint", "lint source directory")
	flag.Parse()
	descriptors, generateError := registry.Generate(*root)
	if generateError != nil {
		fail(generateError)
	}
	if checkWitnessesError := registry.CheckWitnesses(*root, descriptors); checkWitnessesError != nil {
		fail(checkWitnessesError)
	}
	for _, descriptor := range descriptors {
		if _, printError := fmt.Println(descriptor.Name); printError != nil {
			fail(fmt.Errorf("writing the rule names: %w", printError))
		}
	}
}

func fail(sourceError error) {
	// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
	fmt.Fprintln(os.Stderr, sourceError)
	os.Exit(1)
}
