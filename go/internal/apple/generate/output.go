package generate

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Output struct {
	Files []File
	Check []byte
	// Leaves is the cycle finder's leaf table, with its derivation (generator_leaves.go), and Holds what every
	// other class may hold, by the same derivation.
	Leaves []byte
	Holds  []byte
}

// Write writes paths in canonical order. Generation, validation and clang's
// successful exit have completed before this function can be called.
func (output Output) Write(directory string) error {
	files := append([]File{}, output.Files...)
	files = append(
		files,
		File{Path: "bindings-check.m", Content: output.Check},
		File{Path: LeavesFile, Content: output.Leaves},
		File{Path: HoldsFile, Content: output.Holds},
	)
	sort.Slice(files, func(left, right int) bool { return files[left].Path < files[right].Path })
	for _, file := range files {
		clean := filepath.Clean(filepath.FromSlash(file.Path))
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("invalid output path %q", file.Path)
		}
		name := filepath.Join(directory, clean)
		if createDirectoryError := os.MkdirAll(filepath.Dir(name), 0o755); createDirectoryError != nil {
			return createDirectoryError
		}
		if writeError := os.WriteFile(name, file.Content, 0o644); writeError != nil {
			return writeError
		}
	}
	return nil
}
