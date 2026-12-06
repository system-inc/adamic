// Package oracles owns markdown_blocks' compiler-free Go reference products.
// Paths resolve from stage1/cohere/markdown_blocks in both test binaries.
package oracles

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/toolchain"
)

// LayoutGoProducts holds the two Go reference programs for a layout family.
type LayoutGoProducts struct{ List, Document string }

var oracleProducer bool

// EnableProductProduction enables recipes in the owner test binary's TestMain.
func EnableProductProduction() { oracleProducer = true }

// oracleProduct builds an oracle in the owner test binary and finds it everywhere else, naming the owner package as
// build_cache.BuiltElsewhere does in every other oracles package, so ahra loom check's products step, which settles the
// owner packages a "<directory> owners" literal names, settles these too. With the gate inside the recipe instead, the
// check settled no markdown_blocks/oracles owner and every check reaching markdown_blocks went red (Operations, Oct
// 28).
func oracleProduct(test *testing.T, inputs build_cache.Inputs, build func(string) error) string {
	test.Helper()
	inputs.Name += " oracle-owner-v1"
	if oracleProducer {
		return build_cache.Product(test, inputs, build)
	}
	return build_cache.BuiltElsewhere(test, inputs.Name, inputs, "stage1/cohere/markdown_blocks/oracles owners", func(
		string,
	) error {
		return fmt.Errorf(
			"oracle %s is missing: settle the stage1/cohere/markdown_blocks/oracles owners first",
			inputs.Name,
		)
	})
}

// LeafCompositionGoProduct finds one leaf-composition Go reference program.
func LeafCompositionGoProduct(test *testing.T, root, name, driverName string) string {
	test.Helper()
	cohere := filepath.Join(root, "cohere")
	bridge, absolutePathError := filepath.Abs("testdata/list_bridge.go")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	driver, absolutePathError := filepath.Abs(filepath.Join("testdata", driverName))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	main := filepath.Join(cohere, "cmd", name, "main.go")
	inputs := build_cache.Inputs{Name: "markdown-leaf-go-" + name, Files: []string{
		"stage1/cohere/markdown_blocks/testdata/" + driverName,
		"stage1/cohere/markdown_blocks/testdata/list_bridge.go",
		"cohere/internal", "cohere/libraries/typescript_go/tsc", "cohere/libraries/typescript_shim",
		"cohere/go.mod", "cohere/go.sum", "cohere/go.work", "cohere/go.work.sum", "go.mod", "go.work",
	}, Flags: []string{
		"overlay=" + driverName,
		"GOFLAGS=" + os.Getenv("GOFLAGS"),
		"CGO_ENABLED=" + os.Getenv("CGO_ENABLED"),
		"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "),
	}, Toolchain: []string{build_cache.Tool("go", "version"), runtime.GOOS, runtime.GOARCH}}
	product := oracleProduct(test, inputs, func(out string) (productError error) {
		replacements := map[string]string{main: driver}
		if name == "adamic_markdown_lists" {
			replacements[filepath.Join(cohere, "internal/format/markdown/adamic_lists.go")] = bridge
		}
		overlay, encodeError := json.Marshal(map[string]any{"Replace": replacements})
		if encodeError != nil {
			return encodeError
		}
		overlayPath := filepath.Join(out, "overlay.json")
		if writeError := os.WriteFile(overlayPath, overlay, 0o644); writeError != nil {
			return writeError
		}
		// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60).
		defer func() { productError = errors.Join(productError, os.Remove(overlayPath)) }()
		cancelContext, cancel := context.WithCancel(context.Background())
		test.Cleanup(cancel)
		if output, toolchainGoError := toolchainGo(cancelContext, cohere, append(
			append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
			"-overlay="+overlayPath,
			"-o",
			filepath.Join(out, "oracle"),
			main,
		)...); toolchainGoError != nil {
			return fmt.Errorf("Go bridge: %w\n%s", toolchainGoError, output)
		}
		return nil
	})
	return filepath.Join(product, "oracle")
}

// QuoteLayoutGoProducts finds the requested quote-layout Go reference programs.
func QuoteLayoutGoProducts(test *testing.T, root, target string) LayoutGoProducts {
	test.Helper()
	var products LayoutGoProducts
	// Cache the unchanged Go overlay builds as products.
	cohere := filepath.Join(root, "cohere")
	for _, mode := range []struct{ name, driver, command string }{
		{"lists", "list_go.go", "adamic_markdown_lists"},
		{"layout", "document_go.go", "adamic_markdown_doclayout"},
	} {
		if target != "" && target != mode.name {
			continue
		}
		driver, absolutePathError := filepath.Abs(filepath.Join("testdata", mode.driver))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		mainPath := filepath.Join(cohere, "cmd", mode.command, "main.go")
		replace := map[string]string{mainPath: driver}
		if mode.name == "lists" {
			bridge, absolutePathError := filepath.Abs("testdata/list_bridge.go")
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			replace[filepath.Join(cohere, "internal/format/markdown/adamic_lists.go")] = bridge
		}
		overlay, encodeError := json.Marshal(map[string]any{"Replace": replace})
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		goInputs := build_cache.Inputs{
			Name: "markdown-quote-layout-go-" + mode.name,
			Files: []string{
				"cohere",
				"go.mod",
				"go.work",
				"stage1/cohere/markdown_blocks/testdata/list_go.go",
				"stage1/cohere/markdown_blocks/testdata/list_bridge.go",
				"stage1/cohere/markdown_blocks/testdata/document_go.go",
			},
			Flags: []string{
				"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "),
				"overlay=" + mode.name,
				"GOFLAGS=" + os.Getenv("GOFLAGS"),
				"CGO_ENABLED=" + os.Getenv("CGO_ENABLED"),
				"GOOS=" + os.Getenv("GOOS"),
				"GOARCH=" + os.Getenv("GOARCH"),
			},
			Toolchain: []string{runtime.Version(), build_cache.Tool("go", "version")},
		}
		dir := oracleProduct(test, goInputs, func(dir string) (productError error) {
			overlayPath := filepath.Join(dir, mode.name+".json")
			if writeError := os.WriteFile(overlayPath, overlay, 0o644); writeError != nil {
				return writeError
			}
			// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60).
			defer func() { productError = errors.Join(productError, os.Remove(overlayPath)) }()
			if output, toolchainGoError := toolchainGo(test.Context(), cohere, append(
				append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
				"-overlay="+overlayPath,
				"-o",
				filepath.Join(dir, mode.name),
				mainPath,
			)...); toolchainGoError != nil {
				return fmt.Errorf("Go %s: %w\n%s", mode.name, toolchainGoError, output)
			}
			return nil
		})
		binary := filepath.Join(dir, mode.name)
		if mode.name == "lists" {
			products.List = binary
		} else {
			products.Document = binary
		}
	}

	return products
}

// StructureLayoutGoProducts finds the requested structure-layout Go reference programs.
func StructureLayoutGoProducts(test *testing.T, root, target string) LayoutGoProducts {
	test.Helper()
	var products LayoutGoProducts
	cohere := filepath.Join(root, "cohere")
	for _, item := range []struct {
		command, driver string
		bridge          bool
	}{{"adamic_markdown_lists", "list_go.go", true}, {"adamic_markdown_doclayout", "document_go.go", false}} {
		if target != "" && target != item.command {
			continue
		}
		driver, absolutePathError := filepath.Abs(filepath.Join("testdata", item.driver))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		main := filepath.Join(cohere, "cmd", item.command, "main.go")
		replace := map[string]string{main: driver}
		if item.bridge {
			bridge, absolutePathError := filepath.Abs("testdata/list_bridge.go")
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			replace[filepath.Join(cohere, "internal/format/markdown/adamic_lists.go")] = bridge
		}
		overlay, encodeError := json.Marshal(map[string]any{"Replace": replace})
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		// Keep overlay files inside the content-addressed product. Their source
		// paths are stable, so warm setup fetches the Go oracle instead of
		// charging whichever shard first enters sync.Once for a new build.
		goFiles := []string{
			"cohere/internal",
			"cohere/go.mod",
			"cohere/go.sum",
			"cohere/go.work",
			"cohere/go.work.sum",
			"cohere/libraries/typescript_go/tsc",
			"cohere/libraries/typescript_shim",
			"cohere/modules/mutation_aliasing",
			"cohere/modules/static_single_assignment",
			"go.mod",
			"go.work",
			"stage1/cohere/markdown_blocks/testdata/" + item.driver,
		}
		if item.bridge {
			goFiles = append(goFiles, "stage1/cohere/markdown_blocks/testdata/list_bridge.go")
		}
		goDirectory := oracleProduct(test, build_cache.Inputs{
			Name: "markdown-structure-go-" + item.command, Files: goFiles,
			Flags: []string{
				"overlay=" + string(overlay),
				"main=" + main,
				"GOFLAGS=" + os.Getenv("GOFLAGS"),
				"CGO_ENABLED=" + os.Getenv("CGO_ENABLED"),
				"GOOS=" + runtime.GOOS,
				"GOARCH=" + runtime.GOARCH,
				"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "),
			},
			Toolchain: []string{build_cache.Tool("go", "version")},
		}, func(dir string) (productError error) {
			overlayPath := filepath.Join(dir, "overlay.json")
			if writeError := os.WriteFile(overlayPath, overlay, 0o644); writeError != nil {
				return writeError
			}
			// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60).
			defer func() { productError = errors.Join(productError, os.Remove(overlayPath)) }()
			cancelContext, cancel := context.WithCancel(context.Background())
			defer cancel()
			if output, toolchainGoError := toolchainGo(cancelContext, cohere, append(
				append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
				"-overlay="+overlayPath,
				"-o",
				filepath.Join(dir, "oracle"),
				main,
			)...); toolchainGoError != nil {
				return fmt.Errorf("Go bridge: %w\n%s", toolchainGoError, output)
			}
			return nil
		})
		binary := filepath.Join(goDirectory, "oracle")
		if item.bridge {
			products.List = binary
		} else {
			products.Document = binary
		}
	}

	return products
}

// TableLayoutGoProducts finds the requested table-layout Go reference programs.
func TableLayoutGoProducts(test *testing.T, root, target string) LayoutGoProducts {
	test.Helper()
	var products LayoutGoProducts
	cohere := filepath.Join(root, "cohere")
	for _, mode := range []string{"list", "document"} {
		if target != "" && target != mode {
			continue
		}
		driver := "list_go.go"
		command := "adamic_markdown_lists"
		if mode == "document" {
			driver = "document_go.go"
			command = "adamic_markdown_doclayout"
		}
		driverPath, absolutePathError := filepath.Abs(filepath.Join("testdata", driver))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		main := filepath.Join(cohere, "cmd", command, "main.go")
		replacements := map[string]string{main: driverPath}
		if mode == "list" {
			bridge, absolutePathError := filepath.Abs("testdata/list_bridge.go")
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			replacements[filepath.Join(cohere, "internal/format/markdown/adamic_lists.go")] = bridge
		}
		overlay, encodeError := json.Marshal(map[string]any{"Replace": replacements})
		if encodeError != nil {
			test.Fatal(encodeError)
		}

		goInputs := build_cache.Inputs{
			Name:      "markdown table Go " + mode,
			Files:     []string{"cohere", "stage1/cohere/markdown_blocks/testdata/" + driver},
			Flags:     []string{string(overlay), "go build " + strings.Join(build_cache.ReproducibleGoFlags(), " ")},
			Toolchain: []string{build_cache.Tool("go", "version")},
		}
		if mode == "list" {
			goInputs.Files = append(goInputs.Files, "stage1/cohere/markdown_blocks/testdata/list_bridge.go")
		}
		product := oracleProduct(test, goInputs, func(product string) (productError error) {
			overlayPath := filepath.Join(product, mode+".json")
			if writeError := os.WriteFile(overlayPath, overlay, 0o644); writeError != nil {
				return writeError
			}
			defer func() { productError = errors.Join(productError, os.Remove(overlayPath)) }()
			cancelContext, cancel := context.WithCancel(test.Context())
			defer cancel()
			if output, toolchainGoError := toolchainGo(cancelContext, cohere, append(
				append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
				"-overlay="+overlayPath,
				"-o",
				filepath.Join(product, "oracle"),
				main,
			)...); toolchainGoError != nil {
				return fmt.Errorf("Go %s: %w\n%s", mode, toolchainGoError, output)
			}
			return nil
		})
		binary := filepath.Join(product, "oracle")
		if mode == "list" {
			products.List = binary
		} else {
			products.Document = binary
		}
	}

	return products
}

// WhitespaceLayoutGoProducts finds the requested whitespace-layout Go reference programs.
func WhitespaceLayoutGoProducts(test *testing.T, callerContext context.Context, root, target string) LayoutGoProducts {
	test.Helper()
	var products LayoutGoProducts
	cohere := filepath.Join(root, "cohere")
	for _, mode := range []struct{ name, driver, command string }{
		{"lists", "list_go.go", "adamic_markdown_lists"},
		{"layout", "document_go.go", "adamic_markdown_doclayout"},
	} {
		if target != "" && target != mode.name {
			continue
		}
		driver, absolutePathError := filepath.Abs(filepath.Join("testdata", mode.driver))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		mainPath := filepath.Join(cohere, "cmd", mode.command, "main.go")
		replace := map[string]string{mainPath: driver}
		if mode.name == "lists" {
			bridge, absolutePathError := filepath.Abs("testdata/list_bridge.go")
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			replace[filepath.Join(cohere, "internal/format/markdown/adamic_lists.go")] = bridge
		}
		overlay, encodeError := json.Marshal(map[string]any{"Replace": replace})
		if encodeError != nil {
			test.Fatal(encodeError)
		}

		goInputs := whitespaceGoInputs(test, root)
		goInputs.Name = "markdown-whitespace-layout-go-" + mode.name
		goInputs.Flags = append(
			goInputs.Flags,
			"go build "+strings.Join(build_cache.ReproducibleGoFlags(), " "),
			"overlay="+mode.driver,
			"CGO_ENABLED="+os.Getenv("CGO_ENABLED"),
			"GOFLAGS="+os.Getenv("GOFLAGS"),
		)
		product := oracleProduct(test, goInputs, func(product string) (productError error) {
			overlayPath := filepath.Join(product, mode.name+".json")
			if writeError := os.WriteFile(overlayPath, overlay, 0o644); writeError != nil {
				return writeError
			}
			defer func() { productError = errors.Join(productError, os.Remove(overlayPath)) }()
			if output, toolchainGoError := toolchainGo(callerContext, cohere, append(
				append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
				"-overlay="+overlayPath,
				"-o",
				filepath.Join(product, "oracle"),
				mainPath,
			)...); toolchainGoError != nil {
				return fmt.Errorf("Go %s: %w\n%s", mode.name, toolchainGoError, output)
			}
			return nil
		})
		binary := filepath.Join(product, "oracle")
		if mode.name == "lists" {
			products.List = binary
		} else {
			products.Document = binary
		}
	}

	return products
}

func whitespaceGoInputs(test *testing.T, root string) build_cache.Inputs {
	// Reads: stage1/cohere/markdown_blocks/*.[mM][aAdDkK]*
	return build_cache.Inputs{Files: []string{
		"cohere",
		"go.mod",
		"go.work",
		"stage1/cohere/markdown_blocks/testdata/list_go.go",
		"stage1/cohere/markdown_blocks/testdata/list_bridge.go",
		"stage1/cohere/markdown_blocks/testdata/document_go.go",
	},
		Flags: []string{
			root,
			os.Getenv("ADAMIC_NATIVE_SPLIT"),
			os.Getenv("GOFLAGS"),
			os.Getenv("CGO_ENABLED"),
			"Split=true",
			"Jobs=2",
		},
		Toolchain: []string{
			runtime.Version(),
			runtime.GOOS,
			runtime.GOARCH,
			build_cache.CompilerReport("clang"),
			build_cache.Tool("go", "version"),
		}}
}

func NumericBatch(inputs [][]uint16) []byte {
	var batch strings.Builder
	for _, units := range inputs {
		if len(units) == 0 {
			batch.WriteString("-")
		} else {
			for index, unit := range units {
				if index > 0 {
					batch.WriteByte(',')
				}
				fmt.Fprint(&batch, unit)
			}
		}
		batch.WriteByte('\n')
	}
	return []byte(batch.String())
}

func TokenizerEventLiveEnumeration(test *testing.T) (string, [][]uint16, []string, int) {
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	corpus, files := BlockCorpus(test, root, "whitespace")
	// Upstream selection verifies the two fixed checkout pins against Git.
	// The repository portion, frozen in testdata/auditcorpus, must independently remain non-empty.
	repositoryFiles := 0
	for _, item := range corpus {
		if !strings.HasPrefix(item.Name, "cohere/") && !strings.HasPrefix(item.Name, "generated/") {
			repositoryFiles++
		}
	}
	if repositoryFiles == 0 {
		test.Fatal("repository Markdown corpus is empty")
	}
	inputs := [][]uint16{{}}
	names := []string{"empty"}
	for _, item := range corpus {
		inputs = append(inputs, utf16.Encode([]rune(item.Text)))
		names = append(names, item.Name)
	}
	for unit := 0; unit <= 65535; unit++ {
		inputs = append(inputs, []uint16{uint16(unit)})
		names = append(names, fmt.Sprintf("unit/%d", unit))
	}
	alphabet := []uint16{0, 9, 10, 13, 65279, 65}
	for length := 1; length <= 5; length++ {
		count := 1
		for index := 0; index < length; index++ {
			count *= len(alphabet)
		}
		for ordinal := 0; ordinal < count; ordinal++ {
			units := make([]uint16, length)
			number := ordinal
			for unitIndex := range units {
				units[unitIndex] = alphabet[number%len(alphabet)]
				number /= len(alphabet)
			}
			inputs = append(inputs, units)
			names = append(names, fmt.Sprintf("sequence/%d/%d", length, ordinal))
		}
	}
	for _, prefix := range []string{"", "a", "ab", "abc", "abcd", "abcde", "中", "😀", "a😀"} {
		for _, tail := range []string{"\t", "\t\t", "\r\n", "\rX\n", "\rX", "\x00\t", "\ufeff\t"} {
			inputs = append(inputs, utf16.Encode([]rune(prefix+tail)))
			names = append(names, fmt.Sprintf("columns/%q/%q", prefix, tail))
		}
	}
	return root, inputs, names, files
}

const ownerDirectory = "stage1/cohere/markdown_blocks/oracles"

var errorOwnedHere = errors.New("built by " + ownerDirectory + "'s product tests")

func goOracle(test *testing.T, owner, module, output, packagePath string, arguments []string) string {
	test.Helper()
	ownedOutput := output + "-oracle-owner-v1"
	if oracleProducer {
		if module == "" {
			return build_cache.GoBuild(test, ownedOutput, packagePath, arguments)
		}
		return build_cache.GoBuildIn(test, module, ownedOutput, packagePath, arguments)
	}
	inputs, goBuildInInputsError := build_cache.GoBuildInInputs(module, ownedOutput, packagePath, arguments, nil)
	if goBuildInInputsError != nil {
		test.Fatalf("go build %s: %v", packagePath, goBuildInInputsError)
	}
	directory := build_cache.BuiltElsewhere(
		test,
		ownedOutput,
		inputs,
		ownerDirectory+" "+owner,
		func(string) error { return errorOwnedHere },
	)
	return filepath.Join(directory, ownedOutput)
}

func writeOverlay(directory, name string, replace map[string]string) (string, error) {
	overlay, encodeError := json.Marshal(map[string]any{"Replace": replace})
	if encodeError != nil {
		return "", encodeError
	}
	overlayPath := filepath.Join(directory, name)
	return overlayPath, os.WriteFile(overlayPath, overlay, 0o644)
}

// toolchainGo runs the toolchain's go in directory and returns its stdout, then its stderr, for an error message.
// Output is read through child_guard.Capture, to its end with no timer deciding when: CombinedOutput's copying under a
// one-second WaitDelay reported exec.ErrWaitDelay whenever the reads hadn't reached EOF a second after go exited, so a
// build that had finished could fail its product under load (#n3gk22h's shape). Capture has no stall guard, and the
// builds that had one lose nothing: a go build writes nothing until it fails, so only child_guard's first-output window
// (30 minutes) could fire, and ctx and the unit's own ceiling end it sooner (Loom kills a test unit at 90 s and a
// product unit at 600 s).
func toolchainGo(callerContext context.Context, directory string, arguments ...string) ([]byte, error) {
	stdout, stderr, captureError := child_guard.Capture(
		callerContext,
		toolchain.CommandContextIn(callerContext, directory, "go", arguments...),
	)
	return append(stdout, stderr...), captureError
}

// callerGo is toolchainGo with the caller's environment.
func callerGo(callerContext context.Context, directory string, arguments ...string) ([]byte, error) {
	command := toolchain.CommandContextIn(callerContext, directory, "go", arguments...)
	// The caller's environment, with PWD set to the directory, as a command with no environment of its own gets.
	command.Env = nil
	stdout, stderr, captureError := child_guard.Capture(callerContext, command)
	return append(stdout, stderr...), captureError
}

type run struct {
	stdout, stderr []byte
	exitCode       int
}

// execute reads a run's output through child_guard.Capture, as toolchainGo does and for its reason. Here the old
// WaitDelay was worse than red: an exec.ErrWaitDelay came with a ProcessState, so it passed as exit 0 with the output
// cut where the reads were closed, and an answers product could store that.
func execute(callerContext context.Context, environment []string, name string, arguments ...string) (run, error) {
	command := toolchain.CommandContextIn(callerContext, "", name, arguments...)
	command.Env = nil
	if environment != nil {
		command.Env = append(os.Environ(), environment...)
	}
	stdout, stderr, captureError := child_guard.Capture(callerContext, command)
	if callerContext.Err() != nil {
		return run{}, callerContext.Err()
	}
	if captureError != nil && command.ProcessState == nil {
		return run{}, fmt.Errorf("running %s: %w", name, captureError)
	}
	return run{stdout, stderr, command.ProcessState.ExitCode()}, nil
}

type compilerIdentity struct{ C, CPlusPlus, Report string }

func goCompilerIdentity() compilerIdentity {
	var compilers compilerIdentity
	for _, setting := range toolchain.Environment() {
		switch name, value, _ := strings.Cut(setting, "="); name {
		case "CC":
			compilers.C = value
		case "CXX":
			compilers.CPlusPlus = value
		}
	}
	compilers.Report = "no C compiler"
	// By every word of CC, as cgo runs it: Environment's default names the build's triple, which picks clang's config
	// files (#5xsd2ha).
	if fields := strings.Fields(compilers.C); len(fields) > 0 {
		compilers.Report = build_cache.Tool(fields[0], append(fields[1:], "--version")...)
	}
	return compilers
}

func overlayGoOracle(test *testing.T, owner, command, output string, replacements map[string]string) string {
	test.Helper()
	cohere := filepath.Join(root(test), "cohere")
	mainPath := filepath.Join(cohere, "cmd", command, "main.go")
	replace := map[string]string{}
	for target, source := range replacements {
		absolute, absolutePathError := filepath.Abs(filepath.Join("testdata", source))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		if target == "" {
			target = mainPath
		} else {
			target = filepath.Join(cohere, target)
		}
		replace[target] = absolute
	}
	overlayPath, writeOverlayError := writeOverlay(test.TempDir(), "overlay.json", replace)
	if writeOverlayError != nil {
		test.Fatal(writeOverlayError)
	}
	return goOracle(test, owner, "cohere", output, mainPath, []string{"-overlay=" + overlayPath})
}

func ChunksGoOracle(test *testing.T) string {
	test.Helper()
	return overlayGoOracle(test, "TestProduct_MarkdownChunksGo", "adamic_chunks", "go-chunks", map[string]string{
		"": "chunks_go.go",
		"internal/format/markdown/micromark/adamic_chunks.go": "chunks_bridge.go",
	})
}

func AstGoOracle(test *testing.T) string {
	test.Helper()
	return overlayGoOracle(test, "TestProduct_MarkdownAstGo", "adamic_ast", "go-ast", map[string]string{
		"":                                       "ast_go.go",
		"internal/format/markdown/adamic_ast.go": "ast_bridge.go",
		"internal/format/markdown/adamic_ast_facts.go": "ast_facts.go",
	})
}

func FrontMatterGoOracle(test *testing.T) string {
	test.Helper()
	return overlayGoOracle(
		test,
		"TestProduct_MarkdownFrontMatterGo",
		"adamic_frontmatter",
		"go-parser",
		map[string]string{"": "frontmatter_go.go"},
	)
}

func PrefixGoOracle(test *testing.T) string {
	test.Helper()
	return overlayGoOracle(test, "TestProduct_MarkdownPrefixGo", "adamic_prefix", "go-prefix", map[string]string{
		"": "prefix_go.go",
		"internal/format/markdown/micromark/adamic_prefix.go": "prefix_bridge.go",
	})
}

func PilotGoProduct(test *testing.T, family string) string {
	test.Helper()
	root := root(test)
	cohere := filepath.Join(root, "cohere")
	command, output := "adamic_identifier", "go-identifier"
	targets := map[string]string{"": "identifier_go.go"}
	if family == "events" {
		command, output = "adamic_chunks", "go-chunks"
		targets = map[string]string{
			"": "events_go.go",
			"internal/format/markdown/micromark/adamic_chunks.go":          "events_bridge.go",
			"internal/format/markdown/micromark/adamic_event_transport.go": "events_transport.go",
		}
	}
	files := []string{"cohere"}
	replace := make(map[string]string)
	for target, source := range targets {
		files = append(files, "stage1/cohere/markdown_blocks/testdata/"+source)
		if target == "" {
			target = filepath.Join(cohere, "cmd", command, "main.go")
		} else {
			target = filepath.Join(cohere, target)
		}
		replace[target] = filepath.Join(root, "stage1/cohere/markdown_blocks/testdata", source)
	}
	// Sort map-derived inputs to keep the recipe key deterministic.
	sort.Strings(files)
	flags := []string{"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "), "overlay:" + command}
	for _, name := range []string{"GOFLAGS", "GOOS", "GOARCH", "CGO_ENABLED", "GOAMD64", "CC", "CXX"} {
		flags = append(flags, name+"="+os.Getenv(name))
	}
	dir := oracleProduct(test, build_cache.Inputs{
		Name:      "markdownblocks-pilot-" + family + "-go",
		Files:     files,
		Flags:     flags,
		Toolchain: []string{build_cache.Tool("go", "version")},
	}, func(dir string) (productError error) {
		overlayPath, writeOverlayError := writeOverlay(dir, "overlay.json", replace)
		if writeOverlayError != nil {
			return writeOverlayError
		}
		// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60).
		defer func() { productError = errors.Join(productError, os.Remove(overlayPath)) }()
		if result, callerGoError := callerGo(test.Context(), cohere, append(
			append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
			"-overlay="+overlayPath,
			"-o",
			filepath.Join(dir, output),
			filepath.Join(cohere, "cmd", command, "main.go"),
		)...); callerGoError != nil {
			return fmt.Errorf("%s Go product: %w\n%s", family, callerGoError, result)
		}
		return nil
	})
	return filepath.Join(dir, output)
}

func TokenizerEventAnswers(test *testing.T, goBinary string, batch []byte) []byte {
	test.Helper()
	binary, readError := os.ReadFile(goBinary)
	if readError != nil {
		test.Fatal(readError)
	}
	inputs := build_cache.Inputs{
		Name: "markdownblocks-tokenizer-events-answers",
		Files: []string{
			"stage1/cohere/markdown_blocks/oracles/corpus.go",
			"stage1/cohere/markdown_blocks/oracles/oracles.go",
			"stage1/cohere/markdown_blocks/oracles/preflight_product_budget.go",
			"stage1/cohere/markdown_blocks/oracles/preflight_products.go",
			"stage1/cohere/markdown_blocks/oracles/range_edges.go",
			"stage1/cohere/markdown_blocks/oracles/text.go",
			"stage1/cohere/markdown_blocks/oracles/width.go",
		},
		Flags: []string{
			fmt.Sprintf("oracle-sha256=%x", sha256.Sum256(binary)),
			fmt.Sprintf("cases-sha256=%x", sha256.Sum256(batch)),
		},
		Toolchain: []string{runtime.GOOS, runtime.GOARCH},
	}
	// A key names its inputs relative to the repository root, while auditCorpusFiles returns the absolute paths
	// AuditCorpus reads, so convert here (#y6ff7ea).
	repositoryRoot := root(test)
	for _, file := range auditCorpusFiles(test, repositoryRoot) {
		relative, relativePathError := filepath.Rel(repositoryRoot, file.path)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			test.Fatalf("markdown corpus file %s is outside the repository", file.path)
		}
		inputs.Files = append(inputs.Files, filepath.ToSlash(relative))
	}
	directory := oracleProduct(test, inputs, func(directory string) (productError error) {
		scratch, temporaryDirectoryError := os.MkdirTemp("", "markdown-events-cases-")
		if temporaryDirectoryError != nil {
			return temporaryDirectoryError
		}
		defer func() { productError = errors.Join(productError, os.RemoveAll(scratch)) }()
		cases := filepath.Join(scratch, "cases.txt")
		if writeError := os.WriteFile(cases, batch, 0o644); writeError != nil {
			return writeError
		}
		want, executeError := execute(test.Context(), nil, goBinary, cases)
		if executeError != nil {
			return executeError
		}
		if want.exitCode != 0 || len(want.stderr) > 0 {
			return fmt.Errorf("full Go mutant oracle exit %d stderr %s", want.exitCode, want.stderr)
		}
		return os.WriteFile(filepath.Join(directory, "answers.txt"), want.stdout, 0o644)
	})
	answers, readError := os.ReadFile(filepath.Join(directory, "answers.txt"))
	if readError != nil {
		test.Fatal(readError)
	}
	return answers
}

func TokenizerEventsAnswers(test *testing.T) []byte {
	test.Helper()
	_, inputs, _, _ := TokenizerEventLiveEnumeration(test)
	return TokenizerEventAnswers(test, PilotGoProduct(test, "events"), NumericBatch(inputs))
}

func MalformedEventsGoOracle(test *testing.T) string {
	test.Helper()
	cohere := filepath.Join(root(test), "cohere")
	dir := oracleProduct(test, build_cache.Inputs{
		Name: "markdownblocks-malformed-events-go-errors",
		Files: []string{
			"cohere",
			"stage1/cohere/markdown_blocks/testdata/mdast_go.go",
			"stage1/cohere/markdown_blocks/testdata/mdast_bridge.go",
			"stage1/cohere/markdown_blocks/testdata/events_transport.go",
		},
		Flags: []string{
			"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "),
			"overlay: mdast_go.go, mdast_bridge.go, events_transport.go",
			"GOFLAGS=" + os.Getenv("GOFLAGS"),
			"GOOS=" + os.Getenv("GOOS"),
			"GOARCH=" + os.Getenv("GOARCH"),
			"CGO_ENABLED=" + os.Getenv("CGO_ENABLED"),
			"GOAMD64=" + os.Getenv("GOAMD64"),
		},
		Toolchain: []string{build_cache.Tool("go", "version")},
	}, func(dir string) (productError error) {
		mainPath := filepath.Join(cohere, "cmd/adamic_mdast_errors/main.go")
		replace := map[string]string{}
		for _, mapping := range []struct{ target, source string }{
			{mainPath, "testdata/mdast_go.go"},
			{filepath.Join(cohere, "internal/format/markdown/mdast/adamic_mdast.go"), "testdata/mdast_bridge.go"},
			{
				filepath.Join(cohere, "internal/format/markdown/micromark/adamic_events.go"),
				"testdata/events_transport.go",
			},
		} {
			source, absolutePathError := filepath.Abs(mapping.source)
			if absolutePathError != nil {
				return absolutePathError
			}
			replace[mapping.target] = source
		}
		overlayPath, writeOverlayError := writeOverlay(dir, "overlay.json", replace)
		if writeOverlayError != nil {
			return writeOverlayError
		}
		// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60).
		defer func() { productError = errors.Join(productError, os.Remove(overlayPath)) }()
		if output, callerGoError := callerGo(test.Context(), cohere, append(
			append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
			"-overlay="+overlayPath,
			"-o",
			filepath.Join(dir, "go-errors"),
			mainPath,
		)...); callerGoError != nil {
			return fmt.Errorf("Go errors: %w\n%s", callerGoError, output)
		}
		return nil
	})
	return filepath.Join(dir, "go-errors")
}

type grainRecipe struct {
	command string
	overlay map[string]string
}

var grainRecipes = map[string]grainRecipe{
	"path": {"adamic_path", map[string]string{
		"cmd/adamic_path/main.go":                       "path_go.go",
		"internal/format/markdown/adamic_path_facts.go": "path_facts.go",
		"internal/format/markdown/adamic_path.go":       "path_bridge.go",
		"internal/format/markdown/adamic_ast.go":        "ast_bridge.go",
	}},
	"mdast": {"adamic_mdast", map[string]string{
		"cmd/adamic_mdast/main.go":                            "mdast_go.go",
		"internal/format/markdown/mdast/adamic_mdast.go":      "mdast_bridge.go",
		"internal/format/markdown/micromark/adamic_events.go": "events_transport.go",
	}},
	"decode": {"adamic_decode", map[string]string{"cmd/adamic_decode/main.go": "decode_go.go"}},
	"width":  {"adamic_width", map[string]string{"cmd/adamic_width/main.go": "width_go.go"}},
}

func grainGoInputs(name string, compilers compilerIdentity) build_cache.Inputs {
	inputs := build_cache.Inputs{
		Name: "markdown-grain-" + name + "-go-v2",
		Files: []string{
			"go.mod",
			"go.work",
			"cohere",
			"stage1/cohere/markdown_blocks/testdata",
			"stage1/cohere/markdown_blocks/oracles/corpus.go",
			"stage1/cohere/markdown_blocks/oracles/oracles.go",
			"stage1/cohere/markdown_blocks/oracles/preflight_product_budget.go",
			"stage1/cohere/markdown_blocks/oracles/preflight_products.go",
			"stage1/cohere/markdown_blocks/oracles/range_edges.go",
			"stage1/cohere/markdown_blocks/oracles/text.go",
			"stage1/cohere/markdown_blocks/oracles/width.go",
		},
		Toolchain: []string{build_cache.Tool("go", "version"), compilers.Report},
		Flags:     []string{"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " ")},
	}
	for _, variable := range []string{
		"GOFLAGS",
		"CGO_ENABLED",
		"GOOS",
		"GOARCH",
		"GOAMD64",
		"GOARM64",
		"GOEXPERIMENT",
		"CGO_CFLAGS",
		"CGO_CPPFLAGS",
		"CGO_CXXFLAGS",
		"CGO_LDFLAGS",
	} {
		inputs.Flags = append(inputs.Flags, variable+"="+os.Getenv(variable))
	}
	inputs.Flags = append(
		inputs.Flags,
		"CC="+compilers.C,
		"CXX="+compilers.CPlusPlus,
		build_cache.Tool("go", "env", "GOWORK"),
	)
	return inputs
}

func GrainGoOracle(test *testing.T, name string) string {
	test.Helper()
	recipe := grainRecipes[name]
	root := root(test)
	cohere := filepath.Join(root, "cohere")
	dir := oracleProduct(test, grainGoInputs(name, goCompilerIdentity()), func(dir string) (productError error) {
		replace := map[string]string{}
		for to, from := range recipe.overlay {
			target := filepath.Join(cohere, "cmd", recipe.command, "main.go")
			if to != "" {
				target = filepath.Join(cohere, to)
			}
			replace[target] = filepath.Join(root, "stage1/cohere/markdown_blocks/testdata", from)
		}
		overlayPath, writeOverlayError := writeOverlay(dir, "overlay.json", replace)
		if writeOverlayError != nil {
			return writeOverlayError
		}
		// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60).
		defer func() { productError = errors.Join(productError, os.Remove(overlayPath)) }()
		if output, toolchainGoError := toolchainGo(test.Context(), cohere, append(
			append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
			"-overlay="+overlayPath,
			"-o",
			filepath.Join(dir, "oracle"),
			filepath.Join(cohere, "cmd", recipe.command, "main.go"),
		)...); toolchainGoError != nil {
			return fmt.Errorf("Go oracle: %w\n%s", toolchainGoError, output)
		}
		return nil
	})
	return filepath.Join(dir, "oracle")
}

type grainToolPreparation struct {
	once sync.Once
	path string
}

var grainToolPreparations sync.Map

func GrainTool(test *testing.T, name string) string {
	test.Helper()
	state, _ := grainToolPreparations.LoadOrStore(name, &grainToolPreparation{})
	prepared, isPreparation := state.(*grainToolPreparation)
	if !isPreparation {
		test.Fatalf("grainToolPreparations holds %T for %s, not a *grainToolPreparation", state, name)
	}
	prepared.once.Do(func() {
		packagePath := "./stage1/cohere/markdown_blocks/tools/generate_" + name
		owner := "TestProduct_GrainMarkdownEntitiesGenerator"
		switch name {
		case "formatter":
			packagePath, owner = "github.com/system-inc/cohere/command/cohere", "TestProduct_GrainMarkdownFormatter"
		case "width":
			owner = "TestProduct_GrainMarkdownWidthGenerator"
		}
		prepared.path = goOracle(test, owner, "", "grain-"+name, packagePath, nil)
	})
	return prepared.path
}

// GrainGoProductInputs describes the actual grain recipe for compiler-key checks.
func GrainGoProductInputs(name, compiler, compilerPlusPlus, report string) build_cache.Inputs {
	return grainGoInputs(name, compilerIdentity{compiler, compilerPlusPlus, report})
}
