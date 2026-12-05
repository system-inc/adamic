package oracles

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
)

// TextFormatterProduct finds the Go cohere text formatter product directory.
func TextFormatterProduct(test *testing.T, root string) string {
	test.Helper()
	directory := oracleProduct(test, textToolInputs("formatter"), func(dir string) error {
		output, toolchainGoError := toolchainGo(test.Context(), filepath.Join(root, "cohere"), append(
			append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
			"-o",
			filepath.Join(dir, "cohere"),
			"./command/cohere",
		)...)
		if toolchainGoError != nil {
			return fmt.Errorf("formatter: %w\n%s", toolchainGoError, output)
		}
		return nil
	})
	return directory
}

// TextGeneratorProduct finds the text-class generator product directory.
func TextGeneratorProduct(test *testing.T, root string) string {
	test.Helper()
	directory := oracleProduct(test, textToolInputs("generator"), func(dir string) error {
		output, toolchainGoError := toolchainGo(test.Context(), root, append(
			append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
			"-o",
			filepath.Join(dir, "generate"),
			"./stage1/cohere/markdown_blocks/tools/generate_classes",
		)...)
		if toolchainGoError != nil {
			return fmt.Errorf("generator: %w\n%s", toolchainGoError, output)
		}
		return nil
	})
	return directory
}

func textToolInputs(target string) build_cache.Inputs {
	return textGoInputs(target, goCompilerIdentity())
}

func textGoInputs(target string, compilers compilerIdentity) build_cache.Inputs {
	flags := []string{
		"GOFLAGS=" + os.Getenv("GOFLAGS"),
		"CGO_ENABLED=" + os.Getenv("CGO_ENABLED"),
		"GOOS=" + os.Getenv("GOOS"),
		"GOARCH=" + os.Getenv("GOARCH"),
		"CC=" + compilers.C,
		"CXX=" + compilers.CPlusPlus,
		"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "),
	}
	tools := []string{build_cache.Tool("go", "version"), compilers.Report}
	switch target {
	case "go":
		return build_cache.Inputs{Name: "markdownblocks-text-go", Files: []string{
			"cohere",
			"stage1/cohere/markdown_blocks/testdata/text_go.go",
			"stage1/cohere/markdown_blocks/testdata/text_bridge.go",
		}, Flags: append(flags, "overlay text_go.go,text_bridge.go"), Toolchain: tools}
	case "formatter":
		return build_cache.Inputs{
			Name:      "markdownblocks-text-formatter",
			Files:     []string{"cohere"},
			Flags:     flags,
			Toolchain: tools,
		}
	case "generator":
		return build_cache.Inputs{
			Name:      "markdownblocks-text-generator",
			Files:     []string{"go.mod", "stage1/cohere/markdown_blocks/tools/generate_classes"},
			Flags:     flags,
			Toolchain: tools,
		}
	}
	// Invariant: every caller names one of the three text products above by a literal: TextGoBuild, the text tools
	// and the compiler-key checks.
	panic("unknown text Go product " + target)
}

func TextGoBuild(test *testing.T, target string) string {
	test.Helper()
	if target == "formatter" {
		return filepath.Join(TextFormatterProduct(test, root(test)), "cohere")
	}
	if target == "generator" {
		return filepath.Join(TextGeneratorProduct(test, root(test)), "generate")
	}
	root := root(test)
	cohere := filepath.Join(root, "cohere")
	binary, directory, packagePath := "go-text", cohere, filepath.Join(cohere, "cmd/adamic_text/main.go")
	switch target {
	case "formatter":
		binary, packagePath = "cohere", "./command/cohere"
	case "generator":
		binary, directory, packagePath = "generate", root, "./stage1/cohere/markdown_blocks/tools/generate_classes"
	}
	dir := oracleProduct(test, textGoInputs(target, goCompilerIdentity()), func(dir string) (productError error) {
		arguments := append([]string{"build"}, build_cache.ReproducibleGoFlags()...)
		if target == "go" {
			overlayPath, writeOverlayError := writeOverlay(dir, "overlay.json", map[string]string{
				packagePath: filepath.Join(root, "stage1/cohere/markdown_blocks/testdata/text_go.go"),
				filepath.Join(
					cohere,
					"internal/format/markdown/adamic_text.go",
				): filepath.Join(root, "stage1/cohere/markdown_blocks/testdata/text_bridge.go"),
			})
			if writeOverlayError != nil {
				return writeOverlayError
			}
			// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60).
			defer func() { productError = errors.Join(productError, os.Remove(overlayPath)) }()
			arguments = append(arguments, "-overlay="+overlayPath)
		}
		if output, toolchainGoError := toolchainGo(
			test.Context(),
			directory,
			append(arguments, "-o", filepath.Join(dir, binary), packagePath)...,
		); toolchainGoError != nil {
			return fmt.Errorf("text %s: %w\n%s", target, toolchainGoError, output)
		}
		return nil
	})
	return filepath.Join(dir, binary)
}

// TextGoProductInputs describes the actual text recipe for compiler-key checks.
func TextGoProductInputs(target, compiler, compilerPlusPlus, report string) build_cache.Inputs {
	return textGoInputs(target, compilerIdentity{compiler, compilerPlusPlus, report})
}
