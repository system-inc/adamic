package oracles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/toolchain"
)

var preflightMutations = []struct{ name, path, from, to string }{
	{
		"heading prefix",
		"heading.go",
		`strings.Repeat("#", currentNode(path).Depth)`,
		`strings.Repeat("#", currentNode(path).Depth+1)`,
	},
	{"list marker", "list.go", `rawPrefix = "- "`, `rawPrefix = "+ "`},
	{
		"fence length",
		"print.go",
		`max(3, getMaxContinuousCount(value, "` + "`" + `")+1)`,
		`max(4, getMaxContinuousCount(value, "` + "`" + `")+1)`,
	},
}

// PreflightGoProducts is the whole-document preflight's Go printer and its mutants, built under a hard deadline that
// ends the process when it passes, saying why on stderr, which the test hands in as its binary's own.
func PreflightGoProducts(test *testing.T, stderr io.Writer) (string, []string) {
	test.Helper()
	budget := newPreflightProductBudget(test, stderr)
	defer budget.close()
	root := root(test)
	driver, absolutePathError := filepath.Abs("testdata/go_driver.go")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	cohere := filepath.Join(root, "cohere")
	mainPath := filepath.Join(cohere, "cmd/adamic_markdown_blocks/main.go")
	alteredSources := make([][]byte, len(preflightMutations))
	for index, mutation := range preflightMutations {
		content, readError := os.ReadFile(filepath.Join(cohere, "internal/format/markdown", mutation.path))
		if readError != nil {
			test.Fatal(readError)
		}
		if strings.Count(string(content), mutation.from) != 1 {
			test.Fatal("mutant must alter exactly one site")
		}
		alteredSources[index] = []byte(strings.Replace(string(content), mutation.from, mutation.to, 1))
	}
	buildFiles := []string{
		"go.mod",
		"go.work",
		"cohere",
		"stage1/cohere/markdown_blocks/testdata/go_driver.go",
		"stage1/cohere/markdown_blocks/oracles/corpus.go",
		"stage1/cohere/markdown_blocks/oracles/oracles.go",
		"stage1/cohere/markdown_blocks/oracles/preflight_product_budget.go",
		"stage1/cohere/markdown_blocks/oracles/preflight_products.go",
		"stage1/cohere/markdown_blocks/oracles/range_edges.go",
		"stage1/cohere/markdown_blocks/oracles/text.go",
		"stage1/cohere/markdown_blocks/oracles/width.go",
	}
	for _, name := range []string{"go.sum", "go.work.sum"} {
		if _, statError := os.Stat(filepath.Join(root, name)); statError == nil {
			buildFiles = append(buildFiles, name)
		} else if !os.IsNotExist(statError) {
			test.Fatal(statError)
		}
	}
	product := oracleProduct(test, build_cache.Inputs{
		Name:  "markdownblocks-whole-document-preflight-go-products",
		Files: buildFiles,
		Flags: []string{
			"go build -overlay -o cmd/adamic_markdown_blocks/main.go",
			"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "),
		},
		Toolchain: []string{build_cache.Tool("go", "version"), build_cache.Tool(
			"go",
			"env",
			"GOOS",
			"GOARCH",
			"CGO_ENABLED",
			"GOEXPERIMENT",
			"GOFLAGS",
			"GOTOOLCHAIN",
			"GOWORK",
		)},
	}, func(dir string) error {

		build := func(replacements map[string]string, binary string) (buildError error) {
			replacements[mainPath] = driver
			overlayPath, writeOverlayError := writeOverlay(
				filepath.Dir(binary),
				filepath.Base(binary)+".overlay.json",
				replacements,
			)
			if writeOverlayError != nil {
				return writeOverlayError
			}
			// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60).
			defer func() { buildError = errors.Join(buildError, os.Remove(overlayPath)) }()
			if output, preflightGoError := preflightGo(budget, cohere, append(
				append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
				"-overlay="+overlayPath,
				"-o",
				binary,
				mainPath,
			)...); preflightGoError != nil {
				return fmt.Errorf("build: %w\n%s", preflightGoError, output)
			}
			return nil
		}
		if buildError := build(map[string]string{}, filepath.Join(dir, "go-printer")); buildError != nil {
			return buildError
		}
		for index, mutation := range preflightMutations {
			altered := filepath.Join(dir, mutation.path)
			if writeError := os.WriteFile(altered, alteredSources[index], 0o644); writeError != nil {
				return writeError
			}
			source := filepath.Join(cohere, "internal/format/markdown", mutation.path)
			if buildError := build(
				map[string]string{source: altered},
				filepath.Join(dir, fmt.Sprintf("mutant-%d", index)),
			); buildError != nil {
				return buildError
			}
		}
		return nil
	})
	mutants := make([]string, len(preflightMutations))
	for index := range preflightMutations {
		mutants[index] = filepath.Join(product, fmt.Sprintf("mutant-%d", index))
	}
	return filepath.Join(product, "go-printer"), mutants
}

func newPreflightProductBudget(test *testing.T, stderr io.Writer) *preflightProductBudget {
	test.Helper()
	label, limit := test.Name(), 590*time.Second
	timeoutContext, cancel := context.WithTimeout(context.Background(), limit)
	budget := &preflightProductBudget{
		deadlineContext: timeoutContext,
		cancel:          cancel,
		label:           label,
		limit:           limit,
		stderr:          stderr,
	}
	budget.timer = time.AfterFunc(limit, budget.cooked)
	return budget
}
func preflightGo(budget *preflightProductBudget, directory string, arguments ...string) ([]byte, error) {
	defer func() {
		if errors.Is(budget.deadlineContext.Err(), context.DeadlineExceeded) {
			budget.cooked()
		}
	}()
	command := toolchain.CommandContextIn(budget.deadlineContext, directory, "go", arguments...)
	command.Env = nil
	// Still CombinedOutput, not toolchainGo's Capture: cooked kills the groups Started registers before it exits the
	// process, and Capture has no Started to register this one by, so its group would outlive the exit. No WaitDelay,
	// so exec reads the output to its end and a build slow to close its pipes under load isn't red by chance
	// (#n3gk22h's shape): go waits for the compilers it starts before it exits, so nothing holds a pipe after it, and
	// the budget's hard deadline ends the wait if something did.
	var processId int
	defer func() { budget.groups.Delete(processId) }()
	return child_guard.CombinedOutput(
		command,
		child_guard.Options{
			Unbounded: true,
			Started:   func(pid int) { processId = pid; budget.groups.Store(pid, true) },
		},
	)
}
