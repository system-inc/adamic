package type_aware

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/toolchain"
)

// Products live for the package, never for the first test that requests them.
// Main does not yet carry internal/native/testbuildcache. This small keyed
// store follows lint's shared helper; builders return errors, never call Fatal
// inside Once, and publish only completed immutable products.
var productDirectory string
var products sync.Map

type product struct {
	once       sync.Once
	value      string
	buildError error
}

// Not parallel: package-wide build product directory.
func TestMain(suite *testing.M) {
	directory, temporaryDirectoryError := os.MkdirTemp("", "typeaware-products-")
	if temporaryDirectoryError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, temporaryDirectoryError)
		os.Exit(1)
	}
	productDirectory = directory
	code := suite.Run()
	if removeError := os.RemoveAll(directory); removeError != nil {
		// Ignored: exit 1 below already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, removeError)
		code = 1
	}
	os.Exit(code)
}

func sharedProduct(key string, build func(string) (string, error)) (string, error) {
	stored, _ := products.LoadOrStore(key, &product{})
	entry, isProduct := stored.(*product)
	if !isProduct {
		// Invariant: sharedProduct is the only writer of products, and it stores only *product.
		panic(fmt.Sprintf("products holds a %T for %s, not a product", stored, key))
	}
	entry.once.Do(func() {
		directory, temporaryDirectoryError := os.MkdirTemp(productDirectory, "product-")
		if temporaryDirectoryError != nil {
			entry.buildError = temporaryDirectoryError
			return
		}
		entry.value, entry.buildError = build(directory)
	})
	return entry.value, entry.buildError
}

// Shared commands write their logs beside the product. Failed builders return
// their diagnostics to every waiter instead of leaving an empty cached path.
func buildProduct(test *testing.T, name string, command *exec.Cmd, directory string) error {
	test.Helper()
	stdout, createError := os.Create(filepath.Join(directory, "build.stdout"))
	if createError != nil {
		return createError
	}
	// Ignored: the build writes through its own copy of the descriptor, and a failure's log is read back by name, so
	// closing this copy can lose nothing.
	defer stdout.Close()
	stderr, createError := os.Create(filepath.Join(directory, "build.stderr"))
	if createError != nil {
		return createError
	}
	// Ignored: as stdout's, the build's own descriptor holds what it wrote, and the log is read back by name.
	defer stderr.Close()
	started := time.Now()
	typeAwareRunBuildCommandError := typeAwareRunBuildCommand(typeAwareCommandWithOutput(command, stdout, stderr))
	test.Logf("phase command %s %.6fs", name, time.Since(started).Seconds())
	if typeAwareRunBuildCommandError != nil {
		out, readError := os.ReadFile(stdout.Name())
		if readError != nil {
			return fmt.Errorf("%s: %w (its stdout unread: %w)", name, typeAwareRunBuildCommandError, readError)
		}
		report, readError := os.ReadFile(stderr.Name())
		if readError != nil {
			return fmt.Errorf(
				"%s: %w\n%s\n(its stderr unread: %w)",
				name,
				typeAwareRunBuildCommandError,
				out,
				readError,
			)
		}
		return fmt.Errorf("%s: %w\n%s\n%s", name, typeAwareRunBuildCommandError, out, report)
	}
	return nil
}

func (typeawareHarness *harness) stage0() string {
	typeawareHarness.test.Helper()
	path, cachedTypeAwareProductError := cachedTypeAwareProduct("stage0", func(directory string) (string, error) {
		binary := filepath.Join(directory, "adamic")
		command := toolchain.CommandIn(
			typeawareHarness.repository,
			"go",
			append(append([]string{"build"}, build_cache.ReproducibleGoFlags()...), "-o", binary, "./cmd/adamic")...,
		)
		return binary, buildProduct(typeawareHarness.test, "stage0", command, directory)
	})
	if cachedTypeAwareProductError != nil {
		typeawareHarness.test.Fatal(cachedTypeAwareProductError)
	}
	return path
}

// Check publication, key isolation and error propagation under the concurrency
// used by the mutants. These are build products, never cached oracle verdicts.
func TestSharedProductPublication(test *testing.T) {
	test.Parallel()
	key := test.Name() + test.TempDir()
	var lock sync.Mutex
	builds := 0
	var wait sync.WaitGroup
	answers := make(chan string, 16)
	for range 16 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			answer, sharedProductError := sharedProduct(key+" good", func(directory string) (string, error) {
				lock.Lock()
				builds++
				lock.Unlock()
				path := filepath.Join(directory, "ready")
				return path, os.WriteFile(path, []byte("complete"), 0o644)
			})
			if sharedProductError != nil {
				test.Error(sharedProductError)
				return
			}
			data, readError := os.ReadFile(answer)
			if readError != nil || string(data) != "complete" {
				test.Errorf("incomplete product: %q, %v", data, readError)
			}
			answers <- answer
		}()
	}
	wait.Wait()
	close(answers)
	if builds != 1 {
		test.Fatalf("built shared product %d times", builds)
	}
	var first string
	for answer := range answers {
		if first == "" {
			first = answer
		}
		if answer != first {
			test.Fatal("waiters received different products")
		}
	}
	other, sharedProductError := sharedProduct(
		key+" other",
		func(directory string) (string, error) { return directory, nil },
	)
	if sharedProductError != nil || other == first {
		test.Fatalf("different keys shared a product: %s, %v", other, sharedProductError)
	}
	for range 2 {
		_, sharedProductError := sharedProduct(
			key+" failed",
			func(_ string) (string, error) { return "", fmt.Errorf("broken build") },
		)
		if sharedProductError == nil || sharedProductError.Error() != "broken build" {
			test.Fatalf("lost build failure: %v", sharedProductError)
		}
	}
}

// testing's parent elapsed time excludes time waiting for parallel children.
// Cleanup runs after all children, so this records the complete suite wall time.
// It is an observation, not a deadline or a performance assertion.
func traceGroup(test *testing.T) {
	test.Helper()
	started := time.Now()
	test.Cleanup(func() { test.Logf("phase group %s %.6fs", test.Name(), time.Since(started).Seconds()) })
}
