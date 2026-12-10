package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/compiler_census"
)

// compiler-dependencies prints the map compiler_census.Map derives for the checkout, in the committed file's shape,
// and never the committed file: here the committed map is stale, naming a package the derivation doesn't, and the
// printed map is the derived one, which Loom's planner reads as a version 1 census (planner/plan.go,
// CompilerDependencies: its version and packages). A map that can't be derived, or an argument, is refused with
// nothing printed. Mutant: the command printing the committed file (the stale map is printed).
func TestCompilerDependenciesCommandPrintsTheDerivedMapNotTheCommittedOne(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	stale := compiler_census.CompilerMap{
		Version:   1,
		Packages:  map[string][]string{"gone": {"compiler/lower"}},
		Launchers: map[string]json.RawMessage{},
	}
	staleBytes, staleError := stale.Encoded()
	if staleError != nil {
		test.Fatal(staleError)
	}
	committed := filepath.Join(root, filepath.FromSlash(compiler_census.MapPath))
	if makeError := os.MkdirAll(filepath.Dir(committed), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(committed, staleBytes, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	derived := compiler_census.CompilerMap{
		Version: 1,
		Packages: map[string][]string{
			"bench":                   {"compiler/lower", "compiler/native"},
			"measure/typescript/lane": {"stage3/adapted_tree"},
		},
		Launchers: map[string]json.RawMessage{
			"measure/typescript/lane": json.RawMessage(`{"runs": ["python3"], "why": "runs its shards under python3"}`),
		},
	}
	want, wantError := derived.Encoded()
	if wantError != nil {
		test.Fatal(wantError)
	}
	var derivedFor []string
	deriving := projectCommandTools{compilerMap: func(derivedRoot string) (compiler_census.CompilerMap, error) {
		derivedFor = append(derivedFor, derivedRoot)
		return derived, nil
	}}
	ran := runCommand(root, map[string]string{}, deriving, compilerDependenciesCommand)
	if !ran.isProjectCommand || ran.exitCode != 0 {
		test.Fatalf("compiler-dependencies: project command %t, exit %d, want true and 0\n%s", ran.isProjectCommand,
			ran.exitCode, ran.standardError)
	}
	if ran.standardOutput != string(want) {
		test.Errorf("compiler-dependencies printed\n%s\nwant the derived map\n%s", ran.standardOutput, want)
	}
	if len(derivedFor) != 1 || derivedFor[0] != root {
		test.Errorf("compiler-dependencies derived the maps of %v, want only %s", derivedFor, root)
	}
	var census struct {
		Version  int                 `json:"version"`
		Packages map[string][]string `json:"packages"`
	}
	if decodeError := json.Unmarshal([]byte(ran.standardOutput), &census); decodeError != nil ||
		census.Version != 1 || census.Packages == nil {
		test.Errorf("Loom's planner reads no version 1 census in it (%v): %s", decodeError, ran.standardOutput)
	}
	if !reflect.DeepEqual(census.Packages, derived.Packages) {
		test.Errorf("Loom's planner reads the packages %v, want %v", census.Packages, derived.Packages)
	}
	failing := projectCommandTools{compilerMap: func(string) (compiler_census.CompilerMap, error) {
		return compiler_census.CompilerMap{}, errors.New("go list for darwin/arm64 failed")
	}}
	for _, refused := range []struct {
		tools     projectCommandTools
		arguments []string
		says      string
	}{
		{tools: failing, arguments: nil, says: "go list for darwin/arm64 failed"},
		{tools: deriving, arguments: []string{"--tree", root}, says: "takes no arguments, and was given --tree"},
	} {
		ran := runCommand(root, map[string]string{}, refused.tools,
			append([]string{compilerDependenciesCommand}, refused.arguments...)...)
		if ran.exitCode != 2 || ran.standardOutput != "" || !strings.Contains(ran.standardError, refused.says) {
			test.Errorf("compiler-dependencies %v exited %d, printed %q and said %q, want 2, nothing, and %q",
				refused.arguments, ran.exitCode, ran.standardOutput, ran.standardError, refused.says)
		}
	}
}
