package compiler_inputs

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Derive lists the repository directories linked by roots and go.work, which picks the modules, in sorted order, and
// the paths of the non-main modules the links reach, in sorted order: a key holds those by their entries, not by their
// go.mod and go.sum files (#xywf356). Linux and Darwin are both queried with cgo enabled, as the guard did before
// generation, so a platform-specific import still belongs to the key. Only generation and its guard run this query;
// product lookups read the table.
func Derive(repositoryRoot string, roots []string) ([]string, []string, error) {
	root, absolutePathError := filepath.Abs(repositoryRoot)
	if absolutePathError != nil {
		return nil, nil, absolutePathError
	}
	if len(roots) == 0 {
		return nil, nil, fmt.Errorf("compiler input derivation needs package roots")
	}
	inputs := []string{"go.work"}
	var modules []string
	inside := func(path string) (string, bool) {
		if path == "" {
			return "", false
		}
		relative, relativePathError := filepath.Rel(root, path)
		return filepath.ToSlash(
			relative,
		), relativePathError == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
	}
	for _, system := range []string{"linux", "darwin"} {
		arguments := append(
			[]string{
				"list",
				"-deps",
				"-f",
				"{{if not .Standard}}{{.Dir}}\t{{with .Module}}{{.Path}}\t{{.Main}}{{end}}{{end}}",
			},
			roots...,
		)
		command := toolchain.CommandIn(root, "go", arguments...)
		command.Env = append(command.Env, "GOOS="+system, "CGO_ENABLED=1")
		var stderr bytes.Buffer
		command.Stderr = &stderr
		listing, outputError := command.Output()
		if outputError != nil {
			return nil, nil, fmt.Errorf("go list for %s: %w\n%s", system, outputError, stderr.Bytes())
		}
		for _, line := range strings.Split(string(listing), "\n") {
			fields := strings.Split(line, "\t")
			if relative, ok := inside(fields[0]); ok {
				inputs = append(inputs, relative)
			}
			if len(fields) == 3 && fields[1] != "" && fields[2] != "true" {
				modules = append(modules, fields[1])
			}
		}
	}
	return orderedSet(inputs), orderedSet(modules), nil
}

// One order holds every generated root set and projection.
func orderedSet(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	var result []string
	for _, path := range paths {
		if !seen[path] {
			seen[path] = true
			result = append(result, path)
		}
	}
	sort.Strings(result)
	return result
}
