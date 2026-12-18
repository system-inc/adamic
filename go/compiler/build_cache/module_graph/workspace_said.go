package module_graph

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
)

// WorkspaceSaid is what a go.work says as go work edit -json gives it: every directive a go.work holds.
type WorkspaceSaid struct {
	Go, Toolchain string
	Godebug       []struct{ Key, Value string }
	Use           []WorkspaceUse
	Replace       []WorkspaceReplace
}

// WorkspaceUse is one use directive of a go.work, as go work edit -json gives it.
type WorkspaceUse struct{ DiskPath, ModulePath string }

// WorkspaceReplace is one replace directive of a go.work, as go work edit -json gives it.
type WorkspaceReplace struct{ Old, New WorkspaceVersion }

// WorkspaceVersion is one side of a go.work's replace directive: a module path and its version, or a directory alone.
type WorkspaceVersion struct{ Path, Version string }

// SaidWorkspace is what the go.work at path says, as edit gives it (go work edit -json path, run by the caller, whose
// go it is), refusing a field WorkspaceSaid doesn't hold, with each use's directory and each directory replacement's
// as the directory it resolves to, links followed, and the uses and replacements sorted, since their order says
// nothing.
func SaidWorkspace(edit func(path string) ([]byte, error), path string) (WorkspaceSaid, error) {
	output, outputError := edit(path)
	if outputError != nil {
		return WorkspaceSaid{}, outputError
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.DisallowUnknownFields()
	var said WorkspaceSaid
	if decodeError := decoder.Decode(&said); decodeError != nil {
		return WorkspaceSaid{}, decodeError
	}
	directory := func(name string) string {
		absolute := name
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(filepath.Dir(path), name)
		}
		if real, resolveError := filepath.EvalSymlinks(absolute); resolveError == nil {
			return real
		}
		return filepath.Clean(absolute)
	}
	for index := range said.Use {
		said.Use[index].DiskPath = directory(said.Use[index].DiskPath)
	}
	for index := range said.Replace {
		if said.Replace[index].New.Version == "" {
			said.Replace[index].New.Path = directory(said.Replace[index].New.Path)
		}
	}
	slices.SortFunc(said.Use, func(left, right WorkspaceUse) int {
		return strings.Compare(left.DiskPath+"\x00"+left.ModulePath, right.DiskPath+"\x00"+right.ModulePath)
	})
	slices.SortFunc(said.Replace, func(left, right WorkspaceReplace) int {
		return strings.Compare(
			left.Old.Path+"\x00"+left.Old.Version+"\x00"+left.New.Path+"\x00"+left.New.Version,
			right.Old.Path+"\x00"+right.Old.Version+"\x00"+right.New.Path+"\x00"+right.New.Version,
		)
	})
	return said, nil
}
