package generate

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Framework restricts exports to public headers below Headers. Dependencies
// that should also be bound must be listed explicitly.
type Framework struct{ Name, Headers string }
type Configuration struct {
	Frameworks []Framework
	Platform   string // macos, ios, tvos, watchos, visionos
	Umbrella   string // check-source include; not copied into output as an absolute path
	ReadSource func(string) ([]byte, error)
}
type File struct {
	Path    string
	Content []byte
}
type Output struct {
	Files []File
	Check []byte
	// Leaves is the cycle finder's leaf table, with its derivation (leaves.go), and Holds what every
	// other class may hold, by the same derivation.
	Leaves []byte
	Holds  []byte
}

// movedHeaders are headers Apple moved below the framework their declarations belong to: CGRect,
// CGPoint and CGSize are defined in CoreFoundation's CFCGTypes.h, while Swift and every caller
// find them in CoreGraphics, so they're generated there when CoreGraphics is.
//
// NSObject is declared by the Objective-C runtime's objc/NSObject.h; the rename table already names
// it FoundationObject, so it's generated with Foundation, and any object (id) binds to it.
var movedHeaders = map[string]string{
	"CoreFoundation.framework/Headers/CFCGTypes.h": "CoreGraphics",
	"usr/include/objc/NSObject.h":                  "Foundation",
}

// Generate is the loader-facing library entry. The caller owns clang's stream
// and checks its process exit status before publishing Output.
func Generate(input io.Reader, configuration Configuration) (Output, error) {
	if configuration.ReadSource == nil {
		configuration.ReadSource = os.ReadFile
	}
	if configuration.Platform == "" {
		configuration.Platform = "macos"
	}
	switch configuration.Platform {
	case "macos", "ios", "tvos", "watchos", "visionos":
	default:
		return Output{}, fmt.Errorf("unsupported platform %q", configuration.Platform)
	}
	if len(configuration.Frameworks) == 0 {
		return Output{}, fmt.Errorf("no frameworks")
	}
	configuration.Frameworks = append([]Framework{}, configuration.Frameworks...)
	for index, framework := range configuration.Frameworks {
		if !safeName(framework.Name) || framework.Headers == "" {
			return Output{}, fmt.Errorf("invalid framework %q", framework.Name)
		}
		absolute, absolutePathError := filepath.Abs(framework.Headers)
		if absolutePathError != nil {
			return Output{}, absolutePathError
		}
		configuration.Frameworks[index].Headers = filepath.Clean(absolute)
	}
	generator := &generator{
		configuration: configuration,
		types:         map[string]*definition{},
		sources:       map[string][]byte{},
		modules:       map[string]*module{},
		bound:         map[string]bool{},
	}
	readAstError := readAst(input, func(node *node) error {
		if !node.Location.Valid {
			return nil
		}
		file, absolutePathError := filepath.Abs(node.Location.File)
		if absolutePathError != nil {
			return absolutePathError
		}
		for _, framework := range configuration.Frameworks {
			relative, relativePathError := filepath.Rel(framework.Headers, file)
			home := ""
			for moved, framework := range movedHeaders {
				if strings.HasSuffix(filepath.ToSlash(file), "/"+moved) {
					home = framework
				}
			}
			if home == framework.Name || home == "" &&
				relativePathError == nil &&
				relative != ".." &&
				!strings.HasPrefix(relative, ".."+string(filepath.Separator)) &&
				strings.HasSuffix(strings.ToLower(file), ".h") {
				node.Framework = framework.Name
				generator.nodes = append(generator.nodes, node)
				break
			}
		}
		return nil
	})
	if readAstError != nil {
		return Output{}, fmt.Errorf("clang JSON: %w", readAstError)
	}
	return generator.build()
}

func safeName(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range text {
		if !(character >= 'A' && character <= 'Z' ||
			character >= 'a' && character <= 'z' ||
			character >= '0' && character <= '9' ||
			character == '_') {
			return false
		}
	}
	return true
}

// RunClang invokes clang with a pipe, so the SDK AST is never written or read as
// one byte slice. Failed clang invocations never produce a successful binding.
func RunClang(
	callerContext context.Context,
	clang string,
	arguments []string,
	configuration Configuration,
) (Output, error) {
	command := exec.CommandContext(callerContext, clang, arguments...)
	stream, stdoutPipeError := command.StdoutPipe()
	if stdoutPipeError != nil {
		return Output{}, stdoutPipeError
	}
	var diagnostics strings.Builder
	command.Stderr = &diagnostics
	if startError := command.Start(); startError != nil {
		return Output{}, startError
	}
	output, generateError := Generate(stream, configuration)
	if generateError != nil {
		// Ignored: generation has already failed, which is the outcome, and the kill only stops clang early; clang is
		// this process's own child, so the one failure it can meet is a clang that already exited.
		command.Process.Kill()
	}
	waitError := command.Wait()
	if generateError != nil {
		if waitError != nil {
			return Output{}, fmt.Errorf("generation: %w\nclang: %w\n%s", generateError, waitError, diagnostics.String())
		}
		return Output{}, generateError
	}
	if waitError != nil {
		return Output{}, fmt.Errorf("clang: %w\n%s", waitError, diagnostics.String())
	}
	return output, nil
}

// LeavesFile is where Write puts the leaf table, beside the bindings, for the cycle finder.
const LeavesFile = "leaves.txt"

// HoldsFile is where Write puts what every class that isn't a leaf may hold.
const HoldsFile = "holds.txt"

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
