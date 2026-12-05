// Package oracles owns lint reference products without linking the compiler.
package oracles

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/test_guard"
	"github.com/system-inc/adamic/internal/toolchain"
	"github.com/system-inc/adamic/stage1/cohere/executable"
	"github.com/system-inc/adamic/stage1/cohere/lint/registry"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const repository = "../../.."

const compilerCommit = "050880ce59e30b356b686bd3144efe24f875ebc8"

const goOraclePackage = "adamic_lint_oracle"

const compilerAgreementCheckerKey = "compiler/src/compiler/checker.ts"

const compilerAgreementCheckerPath = "<compiler agreement checker.ts row>"

var packageDirectory string

var packageDirectoryError error

var sharedDirectory = os.TempDir()

var environmentOnce sync.Once

var oracleProducer bool

var lintOracleOnce sync.Once

var lintOraclePath string

var rulesAgreeCaptureOnce sync.Once

var rulesAgreeCaptureDirectory string

// resolveEnvironment resolves packageDirectory once, from the working directory every caller in this process shares.
func resolveEnvironment() error {
	environmentOnce.Do(func() {
		packageDirectory, packageDirectoryError = filepath.Abs(".")
	})
	return packageDirectoryError
}

func ensureEnvironment(test *testing.T) {
	test.Helper()
	if resolveEnvironmentError := resolveEnvironment(); resolveEnvironmentError != nil {
		test.Fatalf("resolve the lint oracles package directory: %v", resolveEnvironmentError)
	}
}

func oracleProduct(test *testing.T, inputs build_cache.Inputs, build func(string) error) string {
	return oracleProductDirectory(test, inputs, build)
}

// A nil build resolves a product the caller already prepared, without building it again.
// Both producers and artifact rows use this one owner identity.
func oracleProductDirectory(test *testing.T, inputs build_cache.Inputs, build func(string) error) string {
	test.Helper()
	inputs.Name += " oracle-owner-v1"
	if build == nil {
		// Get deliberately rebuilds every request in uncached mode. Absolute also resolves
		// directories already held by this process, including uncached products.
		if os.Getenv("ADAMIC_BUILD_CACHE") == "off" {
			root, absolutePathError := filepath.Abs(repository)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			return build_cache.Absolute("<build cache>/" + build_cache.NameKey(root, inputs))
		}
		directory, getError := build_cache.Get(inputs, func(string) error {
			return fmt.Errorf("prepare oracle product before checking its artifacts: %s", inputs.Name)
		})
		if getError != nil {
			test.Fatal(getError)
		}
		return directory
	}
	if oracleProducer {
		return build_cache.Product(test, inputs, build)
	}
	return build_cache.BuiltElsewhere(test, inputs.Name, inputs, "stage1/cohere/lint/oracles owners", func(
		string,
	) error {
		return fmt.Errorf("settle stage1/cohere/lint/oracles owners first: %s", inputs.Name)
	})
}

func oracleFiles(test *testing.T) []string {
	files := []string{
		"cohere",
		"go.mod",
		"go.work",
		"stage1/cohere/lint/registry",
		"stage1/cohere/lint/testdata",
		"stage1/cohere/lint/oracles",
	}
	for _, file := range portFiles(test) {
		files = append(files, "stage1/cohere/lint/"+filepath.ToSlash(file))
	}
	return files
}

func guardedRun(
	commandName string,
	directory string,
	environment []string,
	arguments ...string,
) (captured []byte, runError error) {
	command := toolchain.CommandContextIn(context.Background(), directory, commandName, arguments...)
	if strings.ContainsRune(commandName, filepath.Separator) {
		command.Env = append(os.Environ(), environment...)
	} else {
		command.Env = append(command.Env, environment...)
	}
	if directory != "" {
		command.Env = append(command.Env, "PWD="+directory)
	}
	output, temporaryFileError := os.CreateTemp(sharedDirectory, "oracle-stdout-")
	if temporaryFileError != nil {
		return nil, temporaryFileError
	}
	// Outside the owner's TestMain, sharedDirectory is the system's temporary directory, which nothing else clears, so
	// a capture that won't close or go fails the run.
	defer func() {
		runError = errors.Join(runError, closeAndRemoveCapture(output))
	}()
	command.Stdout = output
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if prepareError := test_guard.PrepareCpu(command, test_guard.Budget); prepareError != nil {
		return nil, prepareError
	}
	childRunError := child_guard.Run(
		command,
		child_guard.Options{FirstOutput: test_guard.Ceiling, Stall: test_guard.Ceiling, Ceiling: test_guard.Ceiling},
	)
	if childRunError != nil {
		return nil, fmt.Errorf("%s %v: %w\n%s", commandName, arguments, childRunError, &stderr)
	}
	if len(commandDiagnostics(commandName, stderr.Bytes())) != 0 {
		return nil, fmt.Errorf("%s %v: diagnostics on stderr\n%s", commandName, arguments, &stderr)
	}
	return os.ReadFile(output.Name())
}

// removeOverlay removes a build's overlay from the product directory it was written into.
func removeOverlay(path string) error {
	if removeError := os.Remove(path); removeError != nil {
		return fmt.Errorf("removing the overlay %s: %w", path, removeError)
	}
	return nil
}

// closeAndRemoveCapture closes a run's stdout capture and removes it, and returns what failed of the two.
func closeAndRemoveCapture(capture *os.File) error {
	var failure error
	if closeError := capture.Close(); closeError != nil {
		failure = fmt.Errorf("closing the stdout capture %s: %w", capture.Name(), closeError)
	}
	if removeError := os.Remove(capture.Name()); removeError != nil {
		failure = errors.Join(failure, fmt.Errorf("removing the stdout capture %s: %w", capture.Name(), removeError))
	}
	return failure
}

func rulesAgreeCaptureRun(directory string, environment []string, arguments ...string) ([]byte, error) {
	return guardedRun("go", directory, environment, arguments...)
}

func testShardsAgreeRun(
	directory string,
	environment []string,
	name string,
	arguments ...string,
) (captured []byte, runError error) {
	command := toolchain.CommandContextIn(context.Background(), directory, name, arguments...)
	if strings.ContainsRune(name, filepath.Separator) {
		command.Env = append(os.Environ(), environment...)
		if directory != "" {
			command.Env = append(command.Env, "PWD="+directory)
		}
	} else {
		command.Env = append(command.Env, environment...)
	}
	output, temporaryFileError := os.CreateTemp(sharedDirectory, "oracle-stdout-")
	if temporaryFileError != nil {
		return nil, temporaryFileError
	}
	defer func() {
		runError = errors.Join(runError, closeAndRemoveCapture(output))
	}()
	command.Stdout = output
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if childRunError := child_guard.Run(
		command,
		child_guard.Options{Unbounded: true},
	); childRunError != nil {
		return nil, fmt.Errorf("%s %v: %w\n%s", name, arguments, childRunError, &stderr)
	}
	if len(commandDiagnostics(name, stderr.Bytes())) != 0 {
		return nil, fmt.Errorf("%s %v: diagnostics on stderr\n%s", name, arguments, &stderr)
	}
	return os.ReadFile(output.Name())
}

func execute(test *testing.T, directory, name string, arguments ...string) execution {
	test.Helper()
	start := time.Now()
	output, guardedRunError := guardedRun(name, directory, nil, arguments...)
	if guardedRunError != nil {
		test.Fatal(guardedRunError)
	}
	return execution{output, time.Since(start)}
}

func lintGoOracleProduct(test *testing.T) string {
	test.Helper()
	lintOracleOnce.Do(func() {
		prepareRegistry(test, packageDirectory)
		path, overlayError := goOracleOverlay(packageDirectory, test.TempDir())
		if overlayError != nil {
			test.Fatal(overlayError)
		}
		const output = "oracle-owner-v1"
		arguments := []string{"-tags=lintoracle", "-overlay=" + path}
		if oracleProducer {
			lintOraclePath = build_cache.GoBuildIn(test, "cohere", output, "./"+goOraclePackage, arguments)
			return
		}
		inputs, inputsError := build_cache.GoBuildInInputs("cohere", output, "./"+goOraclePackage, arguments, nil)
		if inputsError != nil {
			test.Fatal(inputsError)
		}
		directory := build_cache.BuiltElsewhere(
			test,
			"lint Go oracle",
			inputs,
			"stage1/cohere/lint/oracles TestProduct_LintGoOracle",
			func(string) error { return fmt.Errorf("settle the lint Go oracle owner first") },
		)
		lintOraclePath = filepath.Join(directory, output)
	})
	if lintOraclePath == "" {
		test.Fatal("lint Go oracle preparation failed")
	}
	return lintOraclePath
}

func completeSuggestionOracleProduct(callerContext context.Context, test *testing.T, directory string) string {
	test.Helper()
	return oracleProduct(test, build_cache.Inputs{
		Name: "complete-suggestion-go-oracle", Files: oracleFiles(test),
		Flags: []string{
			packageDirectory,
			"serialization-only-no-debugger-v1",
			"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "),
		},
		Toolchain: []string{runtime.Version(), build_cache.Tool("go", "version"), lintGoSettings()},
	}, func(out string) error { return completeSuggestionBuildOracle(callerContext, directory, out) })
}

func rulesAgreeCapture(test *testing.T) string {
	test.Helper()
	rulesAgreeCaptureOnce.Do(func() {
		directory := packageDirectory
		captureInputs := build_cache.Inputs{
			Name:      "lint-rules-agree-capture",
			Files:     oracleFiles(test),
			Flags:     []string{"asserted-cases-overlay", "-count=1", "-timeout=0"},
			Toolchain: []string{runtime.Version(), lintGoSettings()},
		}
		rulesAgreeCaptureDirectory = oracleProduct(test, captureInputs, func(output string) error {
			captured, captureError := rulesAgreeCaptureUpstream(test, directory, output)
			if captureError != nil {
				return captureError
			}
			for index, row := range captured {
				fields := strings.SplitN(row, "\t", 2)
				relative, relativePathError := filepath.Rel(output, fields[0])
				if relativePathError != nil {
					return relativePathError
				}
				captured[index] = relative + "\t" + fields[1]
			}
			data, encodeError := json.Marshal(captured)
			if encodeError != nil {
				return encodeError
			}
			return os.WriteFile(filepath.Join(output, "rows.json"), data, 0o644)
		})

	})
	if rulesAgreeCaptureDirectory == "" {
		test.Fatal("capture preparation failed")
	}
	return rulesAgreeCaptureDirectory
}

// testShardsAgreeUpstream is the upstream capture's rows for ShardsAgree, each case by its path in the capture product.
// RulesAgree and ShardsAgree read one capture: the two products they read ran the same upstream tests, through the same
// harness overlay, into the same deduplicated and sorted cases, so every cold tree captured everything twice
// (#v20m3an).
func testShardsAgreeUpstream(test *testing.T) []string {
	test.Helper()
	directory := rulesAgreeCapture(test)
	data, readError := os.ReadFile(filepath.Join(directory, "rows.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var captured []string
	if decodeError := json.Unmarshal(data, &captured); decodeError != nil {
		test.Fatal(decodeError)
	}
	rows := make([]string, 0, len(captured))
	for _, row := range captured {
		fields := strings.SplitN(row, "\t", 2)
		path := filepath.Join(directory, fields[0])
		if len(fields) != 2 || !strings.HasPrefix(path, directory+"/case-") {
			test.Fatalf("capture row: %q", row)
		}
		rows = append(rows, path+"\t"+fields[1])
	}
	return rows
}

func compilationOracleInputs(test *testing.T, binary, source []byte) build_cache.Inputs {
	test.Helper()
	witness := strings.SplitN(compilationCase(test), "\t", 2)[0]
	return build_cache.Inputs{
		Name:  "lint-profile-oracle-outputs",
		Files: []string{witness, "stage1/cohere/lint/oracles"},
		Flags: []string{
			"mode=no-var",
			fmt.Sprintf("oracle-sha256=%x", sha256.Sum256(binary)),
			fmt.Sprintf("case-sha256=%x", sha256.Sum256(source)),
		},
		Toolchain: []string{runtime.GOOS, runtime.GOARCH},
	}
}

func compilationOracleOutputs(test *testing.T, oracle, manifestPath string) ([]byte, []byte) {
	test.Helper()
	binary, oracleReadError := os.ReadFile(oracle)
	if oracleReadError != nil {
		test.Fatal(oracleReadError)
	}
	text, manifestReadError := os.ReadFile(manifestPath)
	if manifestReadError != nil {
		test.Fatal(manifestReadError)
	}
	sourcePath := strings.SplitN(string(text), "\t", 2)[0]
	source, sourceReadError := os.ReadFile(sourcePath)
	if sourceReadError != nil {
		test.Fatal(sourceReadError)
	}
	inputs := compilationOracleInputs(test, binary, source)
	product := oracleProduct(test, inputs, func(dir string) error {
		for _, mode := range []string{"wire", "count"} {
			arguments := []string{"--manifest", manifestPath}
			if mode == "count" {
				arguments = append(arguments, "--count")
			}
			data := execute(test, "", oracle, arguments...).output
			data = bytes.ReplaceAll(data, []byte(sourcePath), []byte("@profile-case@"))
			if writeError := os.WriteFile(filepath.Join(dir, mode), data, 0o644); writeError != nil {
				return writeError
			}
		}
		return nil
	})
	read := func(name string) []byte {
		data, readError := os.ReadFile(filepath.Join(product, name))
		if readError != nil {
			test.Fatal(readError)
		}
		return bytes.ReplaceAll(data, []byte("@profile-case@"), []byte(sourcePath))
	}
	return read("wire"), read("count")
}

func yepestaPrepare(test *testing.T) string {
	test.Helper()
	directory := oracleProduct(test, yepestaInputs(), func(out string) error {
		oracle := lintGoOracleProduct(test)
		rows := jsxTextnodesRows(test, oracle)
		witnesses := recoveryRows(test, oracle, ownedWitnessRows(test, ".", jsxTextnodesDescriptor(test)))
		bundle := yepestaBundle{Oracle: filepath.Join(out, "oracle")}
		data, oracleReadError := os.ReadFile(oracle)
		if oracleReadError != nil {
			return oracleReadError
		}
		if writeError := executable.Write(bundle.Oracle, data); writeError != nil {
			return writeError
		}
		persist := func(rows []string, prefix string) ([]string, error) {
			var result []string
			for index, row := range rows {
				fields := strings.Split(row, "\t")
				data, readError := os.ReadFile(fields[0])
				if readError != nil {
					return nil, readError
				}
				name := filepath.Join(prefix, fmt.Sprintf("%03d", index), filepath.Base(fields[0]))
				target := filepath.Join(out, name)
				if createDirectoryError := os.MkdirAll(filepath.Dir(target), 0o755); createDirectoryError != nil {
					return nil, createDirectoryError
				}
				if writeError := os.WriteFile(target, data, 0o644); writeError != nil {
					return nil, writeError
				}
				fields[0] = name
				result = append(result, strings.Join(fields, "\t"))
			}
			return result, nil
		}
		var persistError error
		bundle.Rows, persistError = persist(rows, "rows")
		if persistError != nil {
			return persistError
		}
		bundle.Witnesses, persistError = persist(witnesses, "witnesses")
		if persistError != nil {
			return persistError
		}
		bundle.Oracle = "oracle"
		encoded, encodeError := json.Marshal(bundle)
		if encodeError != nil {
			return encodeError
		}
		return os.WriteFile(filepath.Join(out, "bundle.json"), encoded, 0o644)
	})
	return directory
}

func yepestaInputs() build_cache.Inputs {
	return build_cache.Inputs{
		Name:      "yepesta-setup-v2",
		Files:     []string{"go.mod", "go.work", "stage1/cohere/lint/rules", "stage1/cohere/lint/oracles"},
		Toolchain: []string{build_cache.Tool("go", "version"), lintGoSettings()},
	}
}

func jsxGoOracle(test *testing.T, name, root, side, virtualName string) string {
	test.Helper()
	inputs := jsxProductInputs{
		Name:  name,
		Files: jsxInputFiles(test, side, filepath.Join(repository, "cohere")),
		Flags: []string{
			"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "),
			"-overlay",
			virtualName,
		},
		Toolchain: []string{runtime.Version(), lintGoSettings()},
	}
	directory := oracleProduct(test, build_cache.Inputs{
		Name:      inputs.Name,
		Files:     inputs.Files,
		Flags:     inputs.Flags,
		Toolchain: inputs.Toolchain,
	}, func(dir string) (buildError error) {
		virtual := filepath.Join(root, virtualName)
		overlay, encodeError := json.Marshal(map[string]any{"Replace": map[string]string{virtual: side}})
		if encodeError != nil {
			return encodeError
		}
		overlayPath := filepath.Join(dir, "overlay.json")
		if writeError := os.WriteFile(overlayPath, overlay, 0o644); writeError != nil {
			return writeError
		}
		// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60), so one
		// that won't go fails the build.
		defer func() { buildError = errors.Join(buildError, removeOverlay(overlayPath)) }()
		// toolchain's go, under its environment, in root with PWD set to it: the go and the settings the key reads.
		command := toolchain.CommandContextIn(test.Context(), root, "go", append(
			append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
			"-overlay="+overlayPath,
			"-o",
			filepath.Join(dir, "oracle"),
			virtual,
		)...)
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		command.Stdout, command.Stderr = &stdout, &stderr
		if runError := child_guard.Run(command, child_guard.Options{Unbounded: true}); runError != nil {
			return fmt.Errorf("build %s: %w\n%s\n%s", name, runError, &stdout, &stderr)
		}
		if diagnostics := commandDiagnostics("go", stderr.Bytes()); len(diagnostics) != 0 {
			return fmt.Errorf("build %s: %s", name, diagnostics)
		}
		return nil
	})
	return filepath.Join(directory, "oracle")
}

func completeSuggestionBuildOracle(callerContext context.Context, sourceRoot, directory string) (buildError error) {
	root, rootPathError := filepath.Abs(filepath.Join(repository, "cohere"))
	if rootPathError != nil {
		return rootPathError
	}
	side, sidePathError := filepath.Abs(filepath.Join(packageDirectory, "testdata/oracle.go"))
	if sidePathError != nil {
		return sidePathError
	}
	descriptors, generateError := registry.Generate(sourceRoot)
	if generateError != nil {
		return generateError
	}
	replacements := map[string]string{}
	var virtualFiles []string
	var failure error
	add := func(name, source string) {
		virtual := filepath.Join(root, "adamic_lint_"+name+".go")
		absolute, absolutePathError := filepath.Abs(source)
		if absolutePathError != nil {
			failure = absolutePathError
			return
		}
		replacements[virtual] = absolute
		virtualFiles = append(virtualFiles, virtual)
	}
	add("oracle", side)
	add("registry", filepath.Join(sourceRoot, ".generated/registry.go"))
	for _, descriptor := range descriptors {
		add(
			strings.ReplaceAll(descriptor.Slug, "-", "_"),
			filepath.Join(sourceRoot, "rules", descriptor.Slug, "oracle.go"),
		)
	}
	if failure != nil {
		return failure
	}
	overlay, encodeError := json.Marshal(map[string]any{"Replace": replacements})
	if encodeError != nil {
		return encodeError
	}
	path := filepath.Join(directory, "overlay.json")
	if writeError := os.WriteFile(path, overlay, 0o644); writeError != nil {
		return writeError
	}
	// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60), so one that
	// won't go fails the build.
	defer func() { buildError = errors.Join(buildError, removeOverlay(path)) }()
	binary := filepath.Join(directory, "oracle")
	arguments := append(
		append(append([]string{"build"}, build_cache.ReproducibleGoFlags()...), "-overlay="+path, "-o", binary),
		virtualFiles...,
	)
	command := toolchain.CommandContextIn(callerContext, root, "go", arguments...)
	var output bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout, command.Stderr = &output, &stderr
	runError := child_guard.Run(command, child_guard.Options{Unbounded: true})
	if runError != nil {
		return fmt.Errorf("Go oracle build: %w\n%s\n%s", runError, &output, &stderr)
	}
	if len(commandDiagnostics("go", stderr.Bytes())) != 0 {
		return fmt.Errorf("Go oracle build: diagnostics on stderr\n%s\n%s", &output, &stderr)
	}
	return nil
}

func suggestionAlongsideGoOracle(test *testing.T, sourceRoot, directory string) (oracle string, buildError error) {
	root, rootPathError := filepath.Abs(filepath.Join(repository, "cohere"))
	if rootPathError != nil {
		return "", rootPathError
	}
	side, sidePathError := filepath.Abs(filepath.Join(packageDirectory, "testdata/oracle.go"))
	if sidePathError != nil {
		return "", sidePathError
	}
	descriptors, generateError := registry.Generate(sourceRoot)
	if generateError != nil {
		return "", generateError
	}
	replacements := map[string]string{}
	var virtualFiles []string
	var failure error
	add := func(name, source string) {
		virtual := filepath.Join(root, "adamic_lint_"+name+".go")
		absolute, absolutePathError := filepath.Abs(source)
		if absolutePathError != nil {
			failure = absolutePathError
			return
		}
		replacements[virtual] = absolute
		virtualFiles = append(virtualFiles, virtual)
	}
	add("oracle", side)
	add("registry", filepath.Join(sourceRoot, ".generated/registry.go"))
	for _, descriptor := range descriptors {
		add(
			strings.ReplaceAll(descriptor.Slug, "-", "_"),
			filepath.Join(sourceRoot, "rules", descriptor.Slug, "oracle.go"),
		)
	}
	if failure != nil {
		return "", failure
	}
	overlay, encodeError := json.Marshal(map[string]any{"Replace": replacements})
	if encodeError != nil {
		return "", encodeError
	}
	path := filepath.Join(directory, "overlay.json")
	if writeError := os.WriteFile(path, overlay, 0o644); writeError != nil {
		return "", writeError
	}
	// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60), so one that
	// won't go fails the build.
	defer func() { buildError = errors.Join(buildError, removeOverlay(path)) }()
	binary := filepath.Join(directory, "oracle")
	arguments := append(
		append(append([]string{"build"}, build_cache.ReproducibleGoFlags()...), "-overlay="+path, "-o", binary),
		virtualFiles...,
	)
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	command := toolchain.CommandContextIn(cancelContext, root, "go", arguments...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if runError := child_guard.Run(
		command,
		child_guard.Options{Unbounded: true},
	); runError != nil {
		return "", fmt.Errorf("go build: %w\n%s", runError, &stderr)
	}
	if len(commandDiagnostics("go", stderr.Bytes())) != 0 {
		return "", fmt.Errorf("go build: diagnostics on stderr\n%s", &stderr)
	}
	return binary, nil
}

func suggestionAlongsideFixture(test *testing.T) (string, string) {
	directory, temporaryDirectoryError := os.MkdirTemp(sharedDirectory, "suggestion-alongside-")
	if temporaryDirectoryError != nil {
		test.Fatal(temporaryDirectoryError)
	}
	// Removed with the test: a package that finds this oracle (FindSuggestionAlongsideOracle) runs no TestMain of
	// this package, so sharedDirectory there is the system's temporary directory, which nothing else clears.
	test.Cleanup(func() {
		if removeError := os.RemoveAll(directory); removeError != nil {
			test.Errorf("the suggestion-alongside fixture stays behind: %v", removeError)
		}
	})
	copyPort(test, directory, "", "")
	// This pinned case selects only no-debugger. Exclude unrelated rules from
	// the generated dispatch so setup does not lower the entire live corpus.
	rules, readDirectoryError := os.ReadDir(filepath.Join(directory, "rules"))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	for _, rule := range rules {
		if rule.IsDir() && rule.Name() != "no-debugger" {
			if removeError := os.RemoveAll(filepath.Join(directory, "rules", rule.Name())); removeError != nil {
				test.Fatal(removeError)
			}
		}
	}
	for _, name := range []string{"rule.a", "oracle.go"} {
		data, readError := os.ReadFile(filepath.Join("testdata/serialization", name))
		if readError != nil {
			test.Fatal(readError)
		}
		from, to := "debuggerMessage, '', '', ''", "debuggerMessage, 'fix', ';', ''"
		if name == "oracle.go" {
			from, to = "d.Fixes = nil", "d.Fixes[0].Text = \";\""
		}
		if bytes.Count(data, []byte(from)) != 1 {
			test.Fatal("automatic fix anchor changed")
		}
		if writeError := os.WriteFile(
			filepath.Join(directory, "rules/no-debugger", name),
			bytes.Replace(data, []byte(from), []byte(to), 1),
			0o644,
		); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if removeError := os.Remove(filepath.Join(directory, "rules/no-debugger/rule.ts")); removeError != nil {
		test.Fatal(removeError)
	}
	InstallSerializationDescriptor(test, directory)
	prepareRegistry(test, directory)
	source := filepath.Join(directory, "mixed.ts")
	if writeError := os.WriteFile(source, []byte("/*😀*/debugger;\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	// Keep the manifest alive after the setup test returns.
	path := filepath.Join(directory, "manifest.txt")
	if writeError := os.WriteFile(path, []byte(source+"\tno-debugger\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return directory, path
}

func suggestionAlongsideOracleProduct(test *testing.T, directory string) string {
	inputs := build_cache.Inputs{Name: "suggestion-alongside-go-oracle-v1", Files: oracleFiles(test), Flags: []string{
		"go build " + strings.Join(build_cache.ReproducibleGoFlags(), " "),
		"overlay=serialization-semicolon",
		"GOFLAGS=" + os.Getenv("GOFLAGS"),
		"CGO_ENABLED=" + os.Getenv("CGO_ENABLED"),
	}, Toolchain: []string{build_cache.Tool("go", "version"), lintGoSettings(), runtime.GOOS, runtime.GOARCH}}
	out := oracleProduct(
		test,
		inputs,
		func(out string) error {
			_, buildError := suggestionAlongsideGoOracle(test, directory, out)
			return buildError
		},
	)
	return filepath.Join(out, "oracle")
}

func compilerAgreementCheckerAllAnswer(test *testing.T, owned []compilerAgreementCase) []byte {
	test.Helper()
	oracle := lintGoOracleProduct(test)
	binary, oracleReadError := os.ReadFile(oracle)
	if oracleReadError != nil {
		test.Fatal(oracleReadError)
	}
	files := make([][]byte, len(owned))
	var rows []string
	for index, agreementCase := range owned {
		if agreementCase.key != compilerAgreementCheckerKey || agreementCase.rule != "all" {
			test.Fatalf("the checker.ts combined-rule owner holds %s/%s", agreementCase.key, agreementCase.rule)
		}
		// The source bytes are key material (their SHA is in Inputs.Flags).
		// The child reads only the private snapshot of those exact bytes below.
		var readError error
		build_cache.Keying(func() { files[index], readError = os.ReadFile(agreementCase.path) })
		if readError != nil {
			test.Fatal(readError)
		}
		rows = append(rows, agreementCase.path+"\t"+agreementCase.rule)
	}
	if len(rows) != 1 {
		test.Fatalf("the checker.ts combined-rule owner holds %d rows, want one", len(rows))
	}
	directory := oracleProduct(test, compilerAgreementCheckerAllInputs(
		binary,
		owned,
		files,
	), func(directory string) (productError error) {
		scratch, temporaryDirectoryError := os.MkdirTemp("", "compiler-agreement-checker-")
		if temporaryDirectoryError != nil {
			return temporaryDirectoryError
		}
		// The scratch is in the system's temporary directory, which nothing else clears, so one that won't go fails
		// the product.
		defer func() {
			if removeError := os.RemoveAll(scratch); removeError != nil {
				productError = errors.Join(
					productError,
					fmt.Errorf("removing the scratch %s: %w", scratch, removeError),
				)
			}
		}()
		path := filepath.Join(scratch, "manifest.txt")
		source := filepath.Join(scratch, "checker.ts")
		if writeError := os.WriteFile(source, files[0], 0o644); writeError != nil {
			return writeError
		}
		if writeError := os.WriteFile(path, []byte(source+"\tall\n"), 0o644); writeError != nil {
			return writeError
		}
		output, runError := testShardsAgreeRun("", nil, oracle, "--manifest", path)
		if runError != nil {
			return runError
		}
		if bytes.Contains(output, []byte(compilerAgreementCheckerPath)) {
			return fmt.Errorf(
				"the Go answer for checker.ts already holds %q, so its path can't stand in for it",
				compilerAgreementCheckerPath,
			)
		}
		return os.WriteFile(
			filepath.Join(directory, "answer"),
			bytes.ReplaceAll(output, []byte(source), []byte(compilerAgreementCheckerPath)),
			0o644,
		)
	})
	answer, answerReadError := os.ReadFile(filepath.Join(directory, "answer"))
	if answerReadError != nil {
		test.Fatal(answerReadError)
	}
	return bytes.ReplaceAll(answer, []byte(compilerAgreementCheckerPath), []byte(owned[0].path))
}

func compilerAgreementCheckerAllInputs(
	oracle []byte,
	owned []compilerAgreementCase,
	files [][]byte,
) build_cache.Inputs {
	flags := []string{fmt.Sprintf("Go oracle binary sha256 %x", sha256.Sum256(oracle)), "--manifest"}
	for index, agreementCase := range owned {
		flags = append(
			flags,
			fmt.Sprintf("row %s sha256 %x rule %s", agreementCase.key, sha256.Sum256(files[index]), agreementCase.rule),
		)
	}
	return build_cache.Inputs{
		Name:  "compiler agreement checker.ts combined-rule Go answer",
		Files: []string{"stage1/cohere/lint/oracles"},
		Flags: flags,
	}
}

// The pinned TypeScript-go fixture is byte-for-byte checker.ts from the
// agreement corpus. Its bytes key the same answer; the live-oracle test checks
// both that equality and the normalized answer against the supplied checkout.
func prepareCheckerAnswer(test *testing.T) {
	path := filepath.Join(repository, "cohere/libraries/typescript_go/tsc/testdata/fixtures/compiler/checker.ts")
	compilerAgreementCheckerAllAnswer(
		test,
		[]compilerAgreementCase{{path: path, key: compilerAgreementCheckerKey, rule: "all"}},
	)
}

func prepareProfileOracleOutputs(test *testing.T) {
	compilationCase(test)
	directory := test.TempDir()
	copyPort(test, directory, "", "")
	prepareRegistry(test, directory)
	path := manifest(test, []string{ownedWitnesses(test, directory, "no-var")[0] + "\tno-var"})
	compilationOracleOutputs(test, lintGoOracleProduct(test), path)
}

type compilerAgreementCase struct {
	path, key, rule string
}

func completeSuggestionFixture(test *testing.T, mutant bool) string {
	test.Helper()
	directory, temporaryDirectoryError := os.MkdirTemp(sharedDirectory, "complete-suggestion-")
	if temporaryDirectoryError != nil {
		test.Fatal(temporaryDirectoryError)
	}
	copyPort(test, directory, "", "")
	for _, name := range []string{"rule.a", "oracle.go"} {
		data, readError := os.ReadFile(filepath.Join("testdata/serialization", name))
		if readError != nil {
			test.Fatal(readError)
		}
		if mutant && name == "rule.a" {
			from := []byte("start + 1, start + 2, ''")
			if bytes.Count(data, from) != 1 {
				test.Fatal("suggestion mutant anchor changed")
			}
			data = bytes.Replace(data, from, []byte("start + 1, start + 3, ''"), 1)
		}
		target := filepath.Join(directory, "rules/no-debugger", name)
		if writeError := os.WriteFile(target, data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if removeError := os.Remove(filepath.Join(directory, "rules/no-debugger/rule.ts")); removeError != nil {
		test.Fatal(removeError)
	}
	InstallSerializationDescriptor(test, directory)
	completeSuggestionOnlyRule(test, directory)
	return directory
}

func completeSuggestionOnlyRule(test *testing.T, directory string) {
	test.Helper()
	entries, readDirectoryError := os.ReadDir(filepath.Join(directory, "rules"))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != "no-debugger" {
			if removeError := os.RemoveAll(filepath.Join(directory, "rules", entry.Name())); removeError != nil {
				test.Fatal(removeError)
			}
		}
	}
	prepareRegistry(test, directory)
}

func rulesAgreeCaptureUpstream(
	test *testing.T,
	sourceRoot, directory string,
) (capturedRows []string, captureError error) {
	root, absolutePathError := filepath.Abs(filepath.Join(repository, "cohere"))
	if absolutePathError != nil {
		return nil, absolutePathError
	}
	harness := filepath.Join(root, "internal/typescript_language/rule_testing/rule_testing.go")
	data, readError := os.ReadFile(harness)
	if readError != nil {
		return nil, readError
	}
	original := "expectEachFixParses(test, sourceFile, diagnostics)\n\treturn Result{Diagnostics: diagnostics, SourceFile: sourceFile, Notes: notes, capture: captured}"
	replacement := "expectEachFixParses(test, sourceFile, diagnostics)\n\tresult := Result{Diagnostics: diagnostics, SourceFile: sourceFile, Notes: notes, capture: captured}\n\tRecordAssertedCase(test, result)\n\treturn result"
	if strings.Count(string(data), original) != 1 {
		return nil, fmt.Errorf("capture overlay anchor changed")
	}
	side := filepath.Join(directory, "rule_testing.go")
	sideSource := []byte(strings.Replace(string(data), original, replacement, 1))
	if writeError := os.WriteFile(side, sideSource, 0o644); writeError != nil {
		return nil, writeError
	}
	overlay, encodeError := json.Marshal(map[string]any{"Replace": map[string]string{harness: side}})
	if encodeError != nil {
		return nil, encodeError
	}
	overlayPath := filepath.Join(directory, "overlay.json")
	if writeError := os.WriteFile(overlayPath, overlay, 0o644); writeError != nil {
		return nil, writeError
	}
	// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60), so one that
	// won't go fails the build.
	defer func() { captureError = errors.Join(captureError, removeOverlay(overlayPath)) }()
	capture := filepath.Join(directory, "capture")
	descriptors, generateError := registry.Generate(sourceRoot)
	if generateError != nil {
		return nil, generateError
	}
	discovered := map[string]bool{}
	packages := map[string][]string{}
	for _, descriptor := range descriptors {
		discovered[descriptor.Name] = true
		packages[descriptor.UpstreamPackage] = append(packages[descriptor.UpstreamPackage], descriptor.UpstreamTest)
	}
	var names []string
	for name := range packages {
		names = append(names, name)
	}
	sort.Strings(names)
	// Independent upstream packages capture into separate destinations. Bound
	// concurrent packages to the instance's four CPUs; capture is shared setup.
	var workers sync.WaitGroup
	slots := make(chan struct{}, 4)
	failures := make([]error, len(names))
	for index, name := range names {
		workers.Add(1)
		go func() {
			defer workers.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			destination := filepath.Join(capture, name)
			environment := []string{"COHERE_DOCS_CAPTURE=" + destination}
			started := time.Now()
			_, failures[index] = rulesAgreeCaptureRun(
				root,
				environment,
				"test",
				"-overlay="+overlayPath,
				"./internal/typescript_language/rules/"+name,
				"-run",
				"^("+strings.Join(packages[name], "|")+")",
				"-count=1",
				"-timeout=0",
			)
			test.Logf("capture package %s: %.3fs", name, time.Since(started).Seconds())
		}()
	}
	workers.Wait()
	for _, failure := range failures {
		if failure != nil {
			return nil, failure
		}
	}

	var files []string
	captureWalkError := filepath.WalkDir(capture, func(path string, entry os.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".jsonl") {
			files = append(files, path)
		}
		return nil
	})
	if captureWalkError != nil {
		return nil, captureWalkError
	}
	type record struct {
		Rule, File, Source, Outcome, FixedSource string
		Options                                  json.RawMessage
	}
	unique := map[string]record{}
	// The raw capture is the upstream tests' own record, a file per process named by its pid, its lines in the
	// order parallel tests wrote them: never a product's bytes, which must be the same build to build (landable-15's
	// tree, Oct 11: lint-rules-agree-capture held capture-<pid>.jsonl). The rows and cases made from it are sorted.
	defer func() {
		if removeError := os.RemoveAll(capture); removeError != nil {
			captureError = errors.Join(
				captureError,
				fmt.Errorf("removing the raw capture %s: %w", capture, removeError),
			)
		}
	}()
	for _, path := range files {
		data, readError := os.ReadFile(path)
		if readError != nil {
			return nil, readError
		}
		for _, line := range bytes.Split(data, []byte("\n")) {
			if len(line) == 0 {
				continue
			}
			var row record
			if decodeError := json.Unmarshal(line, &row); decodeError != nil {
				return nil, decodeError
			}
			if !discovered[row.Rule] {
				continue
			}
			key := fmt.Sprintf("%s\t%s\t%+v\t%s", row.Rule, row.File, row.Options, row.Source)
			unique[key] = row
		}
	}
	// Every rule the registry names records a case, so a package or an upstream test the capture lost is a refusal,
	// never a smaller corpus both agreements quietly pass over (#v20m3an: each of the 74 rules held cases in
	// Adam's capture 2f99113b, core 2,603 of its 3,785).
	captured := map[string]int{}
	for _, row := range unique {
		captured[row.Rule]++
	}
	for _, descriptor := range descriptors {
		if captured[descriptor.Name] == 0 {
			return nil, fmt.Errorf(
				"capture recorded no case of %s (upstream %s %s)",
				descriptor.Name,
				descriptor.UpstreamPackage,
				descriptor.UpstreamTest,
			)
		}
	}
	var keys []string
	for key := range unique {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var rows []string
	for index, key := range keys {
		row := unique[key]
		// The case keeps its file name's directories, not only its base name: a rule that judges a
		// path (a utils folder, a page directory) reads them, and Go's capture recorded them.
		name := filepath.Clean(strings.TrimLeft(strings.ReplaceAll(row.File, "\\", "/"), "/"))
		if name == "." || name == "" || strings.HasPrefix(name, "..") {
			name = filepath.Base(name)
		}
		if name == "." || name == "" || name == ".." {
			name = "source.ts"
		}
		caseDirectory := filepath.Join(directory, fmt.Sprintf("case-%03d", index))
		path := filepath.Join(caseDirectory, name)
		if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
			return nil, createDirectoryError
		}
		if writeError := os.WriteFile(path, []byte(row.Source), 0o644); writeError != nil {
			return nil, writeError
		}
		var legacy struct {
			Mode, Null      string
			AllowEmptyCatch bool
		}
		if len(row.Options) > 0 && row.Options[0] == '{' {
			if decodeError := json.Unmarshal(row.Options, &legacy); decodeError != nil {
				return nil, decodeError
			}
		}
		mode := ""
		if row.Rule == "@typescript-eslint/method-signature-style" {
			switch row.Source {
			case "type T = { m: => void };":
				mode = "recovery"
			case "interface I", "interface I { m(a: string): void;", "interface I { m<(a: string): void; }",
				"interface I { m<T(a: T): T; }":
				mode = "unsupported-recovery"
			}
		}
		if row.Rule == "no-div-regex" && (row.Source == "var a = /;" ||
			row.Source == "var a = /" ||
			row.Source == "var a = [/];" ||
			row.Source == "if (/) {}" ||
			row.Source == "var a = /=") {
			mode = "recovery"
		}
		rows = append(rows, fmt.Sprintf(
			"%s\t%s\t%s\t%s\t%t\t%s\t%s",
			path,
			row.Rule,
			legacy.Mode,
			legacy.Null,
			legacy.AllowEmptyCatch,
			string(row.Options),
			mode,
		))
	}
	if len(rows) < 150 {
		return nil, fmt.Errorf("capture unexpectedly small: %d cases", len(rows))
	}
	return rows, nil
}

type jsxProductInputs struct {
	Name      string
	Files     []string
	Flags     []string
	Toolchain []string
}

// jsxInputFiles names every input relative to the repository root, as an untraced build's key requires; the parent's
// jsxProduct does the same conversion for its own products.
func jsxInputFiles(test *testing.T, roots ...string) []string {
	test.Helper()
	repositoryRoot, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	files := map[string]bool{}
	for _, root := range roots {
		walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, entryError error) error {
			if entryError != nil {
				return entryError
			}
			if entry.IsDir() {
				if entry.Name() == ".git" || entry.Name() == "node_modules" || lintRuleSubdirectory(path) {
					return filepath.SkipDir
				}
				return nil
			}
			switch filepath.Ext(path) {
			case ".go", ".ts", ".a", ".c", ".h", ".mod", ".sum", ".work", ".json":
				if strings.HasSuffix(path, "_test.go") {
					return nil
				}
				absolute, absolutePathError := filepath.Abs(path)
				if absolutePathError != nil {
					return absolutePathError
				}
				relative, relativePathError := filepath.Rel(repositoryRoot, absolute)
				if relativePathError != nil {
					return relativePathError
				}
				if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
					return fmt.Errorf("jsx input %s is outside the repository", absolute)
				}
				files[filepath.ToSlash(relative)] = true
			}
			return nil
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
	}
	result := make([]string, 0, len(files))
	for path := range files {
		result = append(result, path)
	}
	sort.Strings(result)
	return result
}

func jsxParserOracle(test *testing.T) string {
	test.Helper()
	root, rootPathError := filepath.Abs(filepath.Join(repository, "cohere/libraries/typescript_go/tsc"))
	if rootPathError != nil {
		test.Fatal(rootPathError)
	}
	side, sidePathError := filepath.Abs(filepath.Join(repository, "stage1/typescript/parser/testdata/oracle.go"))
	if sidePathError != nil {
		test.Fatal(sidePathError)
	}
	return jsxGoOracle(test, "jsx-parser", root, side, "adamic_jsx_oracle.go")
}

func jsxMembershipOracle(test *testing.T) string {
	test.Helper()
	root, rootPathError := filepath.Abs(filepath.Join(repository, "cohere"))
	if rootPathError != nil {
		test.Fatal(rootPathError)
	}
	side, sidePathError := filepath.Abs("testdata/jsx_inventory.go")
	if sidePathError != nil {
		test.Fatal(sidePathError)
	}
	return jsxGoOracle(test, "jsx-membership", root, side, "adamic_jsx_inventory.go")
}

func prepareRegistry(test *testing.T, directory string) []registry.Descriptor {
	test.Helper()
	descriptors, generateError := registry.Generate(directory)
	if generateError != nil {
		test.Fatal(generateError)
	}
	return descriptors
}

func portFiles(test *testing.T) []string {
	test.Helper()
	var files []string
	walkError := filepath.WalkDir(".", func(path string, entry fs.DirEntry, entryError error) error {
		if entryError != nil {
			return entryError
		}
		if entry.IsDir() && (path == "gaps" || strings.HasSuffix(path, "testdata") || lintRuleSubdirectory(path)) {
			return filepath.SkipDir
		}
		if !entry.IsDir() && (strings.HasSuffix(path, ".ts") ||
			strings.HasSuffix(path, ".a") ||
			strings.HasSuffix(path, "rule.json") ||
			strings.HasSuffix(path, "mutant.json") ||
			strings.HasSuffix(path, "oracle.go")) {
			files = append(files, path)
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	return files
}

func lintRuleSubdirectory(path string) bool {
	slashed := filepath.ToSlash(filepath.Clean(path))
	if index := strings.LastIndex(slashed, "stage1/cohere/lint/rules/"); index >= 0 {
		slashed = slashed[index+len("stage1/cohere/lint/"):]
	}
	parts := strings.Split(slashed, "/")
	return len(parts) >= 3 && parts[0] == "rules"
}

type execution struct {
	output   []byte
	duration time.Duration
}

var moduleDownload = regexp.MustCompile(`(?m)^go: downloading \S+ \S+\n`)

func commandDiagnostics(name string, stderr []byte) []byte {
	if name == "go" {
		return moduleDownload.ReplaceAll(stderr, nil)
	}
	return stderr
}

func manifest(test *testing.T, rows []string) string {
	test.Helper()
	path := filepath.Join(test.TempDir(), "manifest.txt")
	if writeError := os.WriteFile(path, []byte(strings.Join(rows, "\n")+"\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

func recoveryRows(test *testing.T, oracle string, rows []string) []string {
	test.Helper()
	if len(rows) == 0 {
		return rows
	}
	answer := execute(test, "", oracle, "--manifest", manifest(test, rows), "--diagnostics")
	flags := strings.Fields(string(answer.output))
	if len(flags) != len(rows) {
		test.Fatalf("diagnostics answered %d rows of %d", len(flags), len(rows))
	}
	result := make([]string, len(rows))
	for index, row := range rows {
		result[index] = row
		if flags[index] != "1" {
			continue
		}
		fields := strings.Split(row, "\t")
		for len(fields) < 7 {
			fields = append(fields, "")
		}
		if fields[6] == "" {
			fields[6] = "recovery"
		}
		result[index] = strings.Join(fields, "\t")
	}
	return result
}

func generated(test *testing.T) []string {
	sources := []string{
		"debugger; if(x) debugger; while(x) debugger; label: debugger; function f(){ debugger; } function noop(){} switch(x){case 1: debugger;}",
		"if(x){} else { /* intent */ } try{}catch(e){}finally{}; switch('/*'){}; switch(x){/* intent */}; class C{static{}}",
		"a == b; 1 == 2; 1 == 1n; (typeof a) != 'number'; (null) === null; /a/ == null; `a` != 'b';",
		"var a; for(var x=0;x<3;x++){}; for(var y in z){}; for(var q of z){}; declare var b; declare global{ var c; namespace N{var d;} } namespace M{var e;}",
		"switch(x){case f( a /* c */ ):break;case f(a):break;case a?.b:break;case a.b:break;case (a):break;case a:break;case /[/*]/:break;case /[/*]/:break;case -1:break;case +1:break;case 1.0:break;case 1:break;}",
		"const é = '😀';\r\n é == null;\n debugger;\r\n if(é){} // outside\n",
		"outer: while(x){continue outer; break outer; await f(); async function nested(){await g();}} with(x){y();} new C(); void new D(); const holes=[,,x]; ([,a]=b); function* missing(){function* inner(){yield 1;} return 1;} function* good(){yield 1;} f(); var late;",
		"async function f(){for(let i=await init();await test();await update()){await body();} for await(const x of xs){await ignored();} for(const x of xs){await body();}} function g(){'use strict'; var top; f(); var late;} class C{static{f();var late;}}",
		"const placeholder='${x}${y}'; const empty='${}'; const regex=/=foo/g; const escaped=/\\=foo/; a|0; a|(0); 0|a; a>>>=b; ~a; for(a,b,c; a,b; a++,b++); for(let r=/;/; a,b; a++,b++); const arrow = a => (b,c); const deliberate = a => ((b,c));",
		"const nested=(a?true:false)?false:true; const bool=a == b ? false : true; const same=f()?true:true; const coerced=(a + b)?true:false; const assertion=(a as any)?false:true; const fallback=a?a:b??c; const nonnull=a!?true:false;",
		"// TODO: fix this xxx\nconst url='http://todo'; const fake=/[/*]TODO/; const template=`// TODO ${f() /* FIXME */} /* XXX */`; /* eslint no-warning-comments: error todo */\n// TODOé and fixme\n/** TODO decorated */ const arr=[1, // FIXME trailing comma\n]; import data from 'data' with {/* TODO attributes */}; type Empty=import('data', {with:{/* TODO import type */}});",
		"\ufeff\ufeff // TODO two marks\nconst x=1;",
		"// ſomething\n// K\n// ſa\n// Σ σ ς\n// TODO éééééééééééééééééééé é\n// TODO \\ quoted \"text\"\n// ABC TODO\n// K ſ TODO\n// -/ TODO\n",
		"async function f(){for await([, x] of values){await work();} for([,y] of values){} for([,z] in values){}}",
	}
	var rows []string
	for index, source := range sources {
		path := filepath.Join(test.TempDir(), fmt.Sprintf("generated-%d.ts", index))
		if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		for _, options := range []string{
			"all\tAlways\tAlways\tfalse",
			"all\tSmart\t\ttrue",
			"all\tAlways\tNever\tfalse",
			"all\tAlways\tIgnore\ttrue",
			"all\tAlways\tAlways\tfalse\t{\"allowLoop\":true,\"allowSwitch\":true,\"int32Hint\":true,\"allow\":[\"~\"],\"allowInParentheses\":false,\"defaultAssignment\":false,\"terms\":[\"todo\",\"fixme\",\"xxx\"],\"location\":\"anywhere\",\"decoration\":[\"*\"]}",
			"all\tAlways\tAlways\tfalse\t{\"Require\":\"always\",\"terms\":[]}",
			"no-warning-comments\t\t\tfalse\t{\"terms\":[\"s\",\"k\",\"σ\",\"todo\"],\"location\":\"anywhere\"}",
			"no-warning-comments\t\t\tfalse\t{\"decoration\":[\"a\",\"-\",\"z\"]}",
			"no-warning-comments\t\t\tfalse\t{\"decoration\":[\"z\",\"-\",\"a\"]}",
			"no-warning-comments\t\t\tfalse\t{\"decoration\":[\"-\",\"/\"]}",
		} {
			rows = append(rows, path+"\t"+options)
		}
	}
	// One source exercising the ten rules that came from the frequency-ranked slice (`VOLUME.md`), by default
	// and under the options each takes.
	path := filepath.Join(test.TempDir(), "options.ts")
	if writeError := os.WriteFile(path, []byte(
		"interface Bare { n: number }; interface WrongType { value: number }; type Alias = string; const Choice={Yes:'Yes'} as const; function guard(x: unknown): x is string { return true; } console.log('one'); console['warn']('two'); let count=0; count++; for(let i=0;i<3;i++){count++;} interface CallableType { method(value: string): number; readonly property: (value: string) => number; } enum Direction { Left=1, Right=Left|2, Other=compute() } let boxed: Number; class Thing implements Boolean {} if(!flag){doOne();}else{doTwo();} const chosen=!flag?left:right; const assigning=()=>left=right; const wrapped=()=>(left=right); function returning(){return left=right;}\n",
	), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return append(rows, path,
		path+"\tno-plusplus\t\t\t\t{\"AllowForLoopAfterthoughts\":true}",
		path+"\t@typescript-eslint/method-signature-style\t\t\t\t{\"Style\":\"method\"}",
		path+"\t@typescript-eslint/prefer-literal-enum-member\t\t\t\t{\"AllowBitwiseExpressions\":true}",
		path+"\tno-return-assign\t\t\t\t\"always\"",
	)
}

func copyPort(test *testing.T, directory, from, to string, targets ...string) string {
	return copyPortImporting(test, directory, rewritePortImports, from, to, targets...)
}

func copyPortImporting(
	test *testing.T,
	directory string,
	imports func(test *testing.T, file, source string) string,
	from, to string,
	targets ...string,
) string {
	selectedTargets := targets
	if len(targets) == 0 && from != "" {
		selectedTargets = []string{"lint.ts"}
	}
	changed := 0
	prepareRegistry(test, ".")
	for _, file := range portFiles(test) {
		data, readError := os.ReadFile(file)
		if readError != nil {
			test.Fatal(readError)
		}
		source := string(data)
		selected := len(selectedTargets) == 0 || filepath.Clean(file) == filepath.Clean(selectedTargets[0])
		if from != "" && selected && !strings.HasSuffix(file, "mutant.json") && strings.Contains(source, from) {
			if strings.Count(source, from) != 1 {
				test.Fatalf("mutant anchor repeated in %s", file)
			}
			source = strings.Replace(source, from, to, 1)
			changed++
		}
		if strings.HasSuffix(file, ".ts") || strings.HasSuffix(file, ".a") {
			source = imports(test, file, source)
		}
		destination := filepath.Join(directory, file)
		if createDirectoryError := os.MkdirAll(filepath.Dir(destination), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(destination, []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	// Validation requires each rule's owned witnesses too.
	for _, descriptor := range prepareRegistry(test, ".") {
		paths, witnessesError := registry.Witnesses(filepath.Join("rules", descriptor.Slug))
		if witnessesError != nil {
			test.Fatal(witnessesError)
		}
		for _, path := range paths {
			data, readError := os.ReadFile(path)
			if readError != nil {
				test.Fatal(readError)
			}
			target := filepath.Join(directory, path)
			if createDirectoryError := os.MkdirAll(filepath.Dir(target), 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			if writeError := os.WriteFile(target, data, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
	}
	if from != "" && changed != 1 {
		test.Fatalf("mutant anchor count: %d for %q", changed, from)
	}
	return directory
}

const nativeCanaryRule = "react/jsx-no-comment-textnodes"

var portImport = regexp.MustCompile(`(?m)(^import\s+[^;]*?\s+from\s+)(['"])([^'"]+)(['"])`)

func rewritePortImports(test *testing.T, file, source string) string {
	test.Helper()
	root, absolutePathError := filepath.Abs(".")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return portImport.ReplaceAllStringFunc(source, func(declaration string) string {
		parts := portImport.FindStringSubmatch(declaration)
		if !strings.HasPrefix(parts[3], ".") {
			return declaration
		}
		absolute := filepath.Clean(filepath.Join(root, filepath.Dir(file), parts[3]))
		relative, relativePathError := filepath.Rel(root, absolute)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		if relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return declaration
		}
		return parts[1] + parts[2] + filepath.ToSlash(absolute) + parts[4]
	})
}

func compilationCase(test *testing.T) string {
	test.Helper()
	paths, witnessesError := registry.Witnesses("rules/no-var")
	if witnessesError != nil {
		test.Fatal(witnessesError)
	}
	if len(paths) == 0 {
		test.Fatal("profile witness corpus is empty")
	}
	return filepath.ToSlash(filepath.Join("stage1/cohere/lint", paths[0])) + "\tno-var"
}

func ownedWitnesses(test *testing.T, directory, slug string) []string {
	test.Helper()
	paths, witnessesError := registry.Witnesses(filepath.Join(directory, "rules", slug))
	if witnessesError != nil {
		test.Fatal(witnessesError)
	}
	var sources []string
	for index, path := range paths {
		data, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		target := filepath.Join(
			test.TempDir(),
			fmt.Sprintf("%s-%d%s", slug, index, filepath.Ext(strings.TrimSuffix(path, ".txt"))),
		)
		// A witness in a directory under testdata is linted at that relative path, for a rule that judges it.
		relative, relativePathError := filepath.Rel(filepath.Join(directory, "rules", slug, "testdata"), path)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		if filepath.Dir(relative) != "." {
			target = filepath.Join(test.TempDir(), strings.TrimSuffix(relative, ".txt"))
			if createDirectoryError := os.MkdirAll(filepath.Dir(target), 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
		}
		if writeError := os.WriteFile(target, data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		sources = append(sources, target)
	}
	if len(sources) == 0 {
		test.Fatalf("%s has no witnesses", slug)
	}
	return sources
}

func ownedWitnessRows(test *testing.T, directory string, descriptor registry.Descriptor) []string {
	test.Helper()
	paths, witnessesError := registry.Witnesses(filepath.Join(directory, "rules", descriptor.Slug))
	if witnessesError != nil {
		test.Fatal(witnessesError)
	}
	sources := ownedWitnesses(test, directory, descriptor.Slug)
	var rows []string
	for index, path := range paths {
		row := sources[index] + "\t" + descriptor.Name
		sidecar := strings.TrimSuffix(
			strings.TrimSuffix(path, ".txt"),
			filepath.Ext(strings.TrimSuffix(path, ".txt")),
		) +
			".options.json"
		data, readError := os.ReadFile(sidecar)
		if readError == nil {
			// The options keep the sidecar's bytes: Unmarshal checks they are JSON, and Marshal compacts them
			// onto the row's one line.
			var options json.RawMessage
			if decodeError := json.Unmarshal(data, &options); decodeError != nil {
				test.Fatalf("%s: %v", sidecar, decodeError)
			}
			compact, encodeError := json.Marshal(options)
			if encodeError != nil {
				test.Fatal(encodeError)
			}
			row += "\t\t\tfalse\t" + string(compact)
		} else if !os.IsNotExist(readError) {
			test.Fatal(readError)
		}
		rows = append(rows, row)
	}
	return rows
}

func goOracleOverlay(sourceRoot, directory string) (string, error) {
	root, rootPathError := filepath.Abs(filepath.Join(repository, "cohere"))
	if rootPathError != nil {
		return "", rootPathError
	}
	side, sidePathError := filepath.Abs(filepath.Join(packageDirectory, "testdata/oracle.go"))
	if sidePathError != nil {
		return "", sidePathError
	}
	descriptors, generateError := registry.Generate(sourceRoot)
	if generateError != nil {
		return "", generateError
	}
	replacements := map[string]string{}
	var failure error
	add := func(name, source string) {
		virtual := filepath.Join(root, goOraclePackage, "adamic_lint_"+name+".go")
		absolute, absolutePathError := filepath.Abs(source)
		if absolutePathError != nil {
			failure = absolutePathError
			return
		}
		replacements[virtual] = absolute
	}
	add("oracle", side)
	add("registry", filepath.Join(sourceRoot, ".generated/registry.go"))
	for _, descriptor := range descriptors {
		add(
			strings.ReplaceAll(descriptor.Slug, "-", "_"),
			filepath.Join(sourceRoot, "rules", descriptor.Slug, "oracle.go"),
		)
	}
	if failure != nil {
		return "", failure
	}
	overlay, encodeError := json.Marshal(map[string]any{"Replace": replacements})
	if encodeError != nil {
		return "", encodeError
	}
	path := filepath.Join(directory, "overlay.json")
	if writeError := os.WriteFile(path, overlay, 0o644); writeError != nil {
		return "", writeError
	}
	return path, nil
}

func lintGoSettings() string {
	return build_cache.Tool("go", append([]string{"env"}, toolchain.GoSettings...)...)
}

func jsxTextnodesDescriptor(test *testing.T) registry.Descriptor {
	test.Helper()
	for _, descriptor := range prepareRegistry(test, ".") {
		if descriptor.Name == nativeCanaryRule {
			return descriptor
		}
	}
	test.Fatal("missing JSX textnode canary")
	return registry.Descriptor{}
}

func jsxTextnodesRows(test *testing.T, oracle string) []string {
	test.Helper()
	descriptor := jsxTextnodesDescriptor(test)
	var rows []string
	for _, row := range generated(test) {
		selected := "all"
		fields := strings.Split(row, "\t")
		if len(fields) > 1 && fields[1] != "" {
			selected = fields[1]
		}
		if selected == "all" || selected == descriptor.Name {
			rows = append(rows, row)
		}
	}
	return append(rows, recoveryRows(test, oracle, ownedWitnessRows(test, ".", descriptor))...)
}

type yepestaBundle struct {
	Oracle          string
	Rows, Witnesses []string
}

// InstallSerializationDescriptor writes testdata/serialization's rule.json over no-debugger's in the port copy at
// directory, beside the fixture's rule.a: the fixture's visit takes the index alone, where no-debugger's descriptor
// also hands it the parent, which the fixture never reads.
func InstallSerializationDescriptor(test *testing.T, directory string) {
	test.Helper()
	data, readError := os.ReadFile(filepath.Join("testdata/serialization", "rule.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	target := filepath.Join(directory, "rules/no-debugger/rule.json")
	if writeError := os.WriteFile(target, data, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}
