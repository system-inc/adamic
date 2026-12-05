package markdown_blocks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/markdown_blocks/oracles"
)

func TestProduct_MarkdownTextLowered(test *testing.T) {
	test.Parallel()
	textBuildProduct(test, markdownLayoutProductRoot(test), "lowered")
}

func TestProduct_MarkdownTextNativeSanitized(test *testing.T) {
	test.Parallel()
	textBuildProduct(test, markdownLayoutProductRoot(test), "sanitized")
}

func TestProduct_MarkdownTextNativeRelease(test *testing.T) {
	test.Parallel()
	textBuildProduct(test, markdownLayoutProductRoot(test), "release")
}

func TestProduct_MarkdownMalformedEventsLowered(test *testing.T) {
	test.Parallel()
	setupContext, cancel := markdownLayoutSetupContext(test.Context())
	defer cancel()
	malformedEventsBuildProduct(
		test,
		setupContext,
		filepath.Join(markdownLayoutProductRoot(test), "stage1/cohere/markdown_blocks/testdata/mdast_probe.ts"),
		true,
	)
}
func TestProduct_MarkdownMalformedEventsNative(test *testing.T) {
	test.Parallel()
	setupContext, cancel := markdownLayoutSetupContext(test.Context())
	defer cancel()
	malformedEventsBuildProduct(
		test,
		setupContext,
		filepath.Join(markdownLayoutProductRoot(test), "stage1/cohere/markdown_blocks/testdata/mdast_probe.ts"),
		false,
	)
}

// Both product declarations and independently selected shards fetch these recipes.
func pilotGoProduct(test *testing.T, family string) string {
	test.Helper()
	return oracles.PilotGoProduct(test, family)
}

func pilotLoweredProduct(test *testing.T, family string) string {
	test.Helper()
	root := markdownLayoutProductRoot(test)
	flags := []string{}
	for _, name := range []string{
		"ADAMIC_CLOSURE_CONVENTION",
		"ADAMIC_CANONICAL_CLOSURES",
		"ADAMIC_CLOSURE_RECEIVERS",
		"ADAMIC_REGEXP_REPLACE_CALLBACK",
		"ADAMIC_NODE_HOST",
	} {
		flags = append(flags, name+"="+os.Getenv(name))
	}
	return build_cache.Product(test, build_cache.Inputs{
		Name:      "markdownblocks-pilot-" + family + "-lowered",
		Files:     whitespaceLayoutBuildFiles(),
		Flags:     flags,
		Toolchain: []string{build_cache.Tool("go", "version")},
	}, func(dir string) error {
		program, loweredResultError := loweredResult(
			filepath.Join(root, "stage1/cohere/markdown_blocks/testdata", family+"_probe.ts"),
		)
		if loweredResultError != nil {
			return loweredResultError
		}
		if writeError := os.WriteFile(
			filepath.Join(dir, "program.c"),
			[]byte(native.C(program)),
			0o644,
		); writeError != nil {
			return writeError
		}
		return os.WriteFile(filepath.Join(dir, "program.mjs"), []byte(javascript.JavaScript(program)), 0o644)
	})
}

func pilotNativeProduct(test *testing.T, family string, sanitize bool) string {
	test.Helper()
	return pilotNativeProductFromLowered(test, family, pilotLoweredProduct(test, family), sanitize)
}

func pilotNativeProductFromLowered(test *testing.T, family, lowered string, sanitize bool) string {
	test.Helper()
	source, readError := os.ReadFile(filepath.Join(lowered, "program.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	options := native_runtime.Options{Sanitize: sanitize}
	flags := append(native_runtime.Flags(options), fmt.Sprintf("source=%x", sha256.Sum256(source)))
	for _, name := range []string{"ADAMIC_NATIVE_SPLIT"} {
		flags = append(flags, name+"="+os.Getenv(name))
	}
	dir := build_cache.Product(test, build_cache.Inputs{
		Name:      fmt.Sprintf("markdownblocks-pilot-%s-native-%t", family, sanitize),
		Files:     []string{"internal/native", "internal/native_runtime"},
		Flags:     flags,
		Toolchain: []string{build_cache.Tool("go", "version"), build_cache.CompilerReport("clang")},
	}, func(dir string) error {
		setupContext, cancel := markdownLayoutSetupContext(test.Context())
		defer cancel()
		return whitespaceLayoutNativeBuild(setupContext, string(source), filepath.Join(dir, "port"), options)
	})
	return filepath.Join(dir, "port")
}

type pilotProducts struct{ main, goBinary, backend, sanitized, release string }

func pilotProductsReady(test *testing.T, family string) pilotProducts {
	lowered := pilotLoweredProduct(test, family)
	return pilotProducts{
		main: filepath.Join(
			markdownLayoutProductRoot(test),
			"stage1/cohere/markdown_blocks/testdata",
			family+"_probe.ts",
		),
		goBinary:  pilotGoProduct(test, family),
		backend:   filepath.Join(lowered, "program.mjs"),
		sanitized: pilotNativeProductFromLowered(test, family, lowered, true),
		release:   pilotNativeProductFromLowered(test, family, lowered, false),
	}
}

var identifierProductsOnce sync.Once
var identifierProductsShared pilotProducts

func identifierProductsReady(test *testing.T) pilotProducts {
	identifierProductsOnce.Do(func() { identifierProductsShared = pilotProductsReady(test, "identifier") })
	if identifierProductsShared.goBinary == "" {
		test.Fatal("identifier preparation failed")
	}
	return identifierProductsShared
}

type tokenizerEventSetup struct {
	products  pilotProducts
	inputs    [][]uint16
	names     []string
	files     int
	shards    [][]int
	fullBatch []byte
	fullWant  run
	answers   [][]byte
	// forkRows is the cases the fork's recording answers (numericForkRows), and forkAsked the same rows as a set, so a
	// shard finds its own among them.
	forkRows  []int
	forkAsked map[int]bool
	slots     chan struct{}
}

var tokenizerEventSetupOnce sync.Once
var tokenizerEventShared tokenizerEventSetup

func tokenizerEventReady(test *testing.T) tokenizerEventSetup {
	test.Helper()
	tokenizerEventSetupOnce.Do(func() {
		configureMarkdownMemory(test)
		markdownMemory.acquire(4)
		defer markdownMemory.release(4)
		_, inputs, names, files := tokenizerEventLiveEnumeration(test)
		shards := tokenizerEventShards(tokenizerEventKeys(names))
		validateTokenizerEventUnion(test, len(inputs), shards)
		products := pilotProductsReady(test, "events")
		batch := numericBatch(inputs)
		want := run{stdout: tokenizerEventAnswers(test, products.goBinary, batch)}
		answers := bytes.Split(bytes.TrimSuffix(want.stdout, []byte("\n")), []byte("\n"))
		if len(answers) != len(inputs) {
			test.Fatalf("Go oracle rows %d, want %d", len(answers), len(inputs))
		}
		forkRows := numericForkRows(test, names)
		forkAsked := make(map[int]bool, len(forkRows))
		for _, row := range forkRows {
			forkAsked[row] = true
		}
		tokenizerEventShared = tokenizerEventSetup{
			products:  products,
			inputs:    inputs,
			names:     names,
			files:     files,
			shards:    shards,
			fullBatch: batch,
			fullWant:  want,
			answers:   answers,
			forkRows:  forkRows,
			forkAsked: forkAsked,
			slots:     make(chan struct{}, 4),
		}
	})
	if tokenizerEventShared.products.goBinary == "" {
		test.Fatal("tokenizer preparation failed")
	}
	return tokenizerEventShared
}

// The full-corpus Go answers are a product keyed by the oracle binary's bytes and the whole numeric batch's, so
// the first shard compares against Go's answers without rerunning Go on all 79000 cases, which cost it about 19 s
// of one core. Every shard still runs actual Go on its own cases. The full-corpus oracle uses temporary transport;
// mutant shards copy the batch.
func tokenizerEventAnswers(test *testing.T, binary string, batch []byte) []byte {
	test.Helper()
	return oracles.TokenizerEventAnswers(test, binary, batch)
}

// Child cancellation kills the process group; the caller owns the work deadline. Output is read through
// child_guard.Capture for tableLayoutExecute's reason: a WaitDelay could fail a run that had finished.
func pilotExecuteResult(
	callerContext context.Context,
	environment []string,
	name string,
	arguments ...string,
) (run, error) {
	command := tableLayoutCommand(callerContext, name, arguments...)
	if environment != nil {
		command.Env = append(os.Environ(), environment...)
	}
	stdout, stderr, captureError := child_guard.Capture(callerContext, command)
	if callerContext.Err() != nil {
		return run{}, callerContext.Err()
	}
	var exitError *exec.ExitError
	if captureError != nil && !errors.As(captureError, &exitError) {
		return run{}, captureError
	}
	return run{stdout, stderr, command.ProcessState.ExitCode()}, nil
}

func TestProduct_MarkdownIdentifierLowered(test *testing.T) {
	test.Parallel()
	pilotLoweredProduct(test, "identifier")
}

func TestProduct_MarkdownIdentifierNativeSanitized(test *testing.T) {
	test.Parallel()
	pilotNativeProduct(test, "identifier", true)
}

func TestProduct_MarkdownIdentifierNativeRelease(test *testing.T) {
	test.Parallel()
	pilotNativeProduct(test, "identifier", false)
}

func TestProduct_TokenizerEventsLowered(test *testing.T) {
	test.Parallel()
	pilotLoweredProduct(test, "events")
}

func TestProduct_TokenizerEventsNativeSanitized(test *testing.T) {
	test.Parallel()
	pilotNativeProduct(test, "events", true)
}

func TestProduct_TokenizerEventsNativeRelease(test *testing.T) {
	test.Parallel()
	pilotNativeProduct(test, "events", false)
}
