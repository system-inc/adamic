package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandRefusesBadArgumentsAndWritesBindings(test *testing.T) {
	test.Parallel()
	for _, arguments := range [][]string{nil, {"AppKit"}, {"AppKit", "-o"}, {"AppKit", "-unknown"}} {
		if runError := run(arguments); runError == nil {
			test.Errorf("invalid command accepted: %v", arguments)
		}
	}
	directory := test.TempDir()
	root := filepath.Join("..", "..", "internal", "apple", "generate", "testdata")
	if runError := run([]string{
		"Foundation",
		"AppKit",
		"-o",
		directory,
		"-headers",
		filepath.Join(root, "SDK"),
		"-umbrella",
		filepath.Join(root, "umbrella.h"),
	}); runError != nil {
		test.Fatal(runError)
	}
	output, readError := os.ReadFile(filepath.Join(directory, "appkit", "fixture-panel.d.ts"))
	if readError != nil {
		test.Fatal(readError)
	}
	// Flipped is bit 63, read unsigned: the case a signed parse refused.
	if !strings.Contains(string(output), "1.style:options(Plain=0,Bright=2,Quiet=8,Flipped=9223372036854775808)") {
		test.Fatal("command did not emit the generated option binding")
	}
	if _, statError := os.Stat(filepath.Join(directory, "bindings-check.m")); statError != nil {
		test.Fatal("command did not emit the header witness", statError)
	}
}
