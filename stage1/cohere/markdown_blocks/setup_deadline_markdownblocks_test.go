package markdown_blocks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/child_guard"
)

// Shared preparation has no deadline; the unit runner still bounds the process.
func markdownLayoutSetupContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(parent)
}

func markdownLayoutProductRoot(test *testing.T) string {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return root
}

func TestMarkdownLayoutSetupHasNoDeadline(test *testing.T) {
	test.Parallel()
	setupContext, cancel := markdownLayoutSetupContext(context.Background())
	defer cancel()
	if deadline, ok := setupContext.Deadline(); ok {
		test.Fatalf("setup has deadline %v", deadline)
	}
	// The same process-group command path used by shards honors its work context.
	work, stop := context.WithTimeout(setupContext, 25*time.Millisecond)
	defer stop()
	binary, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	command := tableLayoutCommand(work, binary, "-test.run=^TestMarkdownLayoutDeadlineWorker$", "-test.timeout=0")
	command.Env = append(os.Environ(), "ADAMIC_MARKDOWN_LAYOUT_DEADLINE_WORKER=1")
	if stdout, stderr, captureError := child_guard.Capture(work, command); captureError == nil {
		test.Fatalf("work deadline did not stop child: %s%s", stdout, stderr)
	}
	if !errors.Is(work.Err(), context.DeadlineExceeded) {
		test.Fatalf("work ended with %v", work.Err())
	}
	if setupContext.Err() != nil {
		test.Fatalf("work deadline canceled setup: %v", setupContext.Err())
	}
}

func TestMarkdownLayoutDeadlineWorker(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_MARKDOWN_LAYOUT_DEADLINE_WORKER") == "1" {
		time.Sleep(time.Hour)
		test.Fatal("the work deadline, 25 ms, never stopped this child")
	}
}

func TestProduct_MarkdownQuoteLowered(test *testing.T) {
	test.Parallel()
	quoteLayoutBuildProduct(test, markdownLayoutProductRoot(test), "lowered")
}

func TestProduct_MarkdownQuoteNativeTrue(test *testing.T) {
	test.Parallel()
	products := quoteLayoutBuildProduct(test, markdownLayoutProductRoot(test), "lowered")
	quoteLayoutNativeProduct(test, products, true)
}

func TestProduct_MarkdownQuoteNativeFalse(test *testing.T) {
	test.Parallel()
	products := quoteLayoutBuildProduct(test, markdownLayoutProductRoot(test), "lowered")
	quoteLayoutNativeProduct(test, products, false)
}

func TestProduct_MarkdownStructureLowered(test *testing.T) {
	test.Parallel()
	structureLayoutBuildProduct(test, markdownLayoutProductRoot(test), "lowered")
}

func TestProduct_MarkdownStructureNative(test *testing.T) {
	test.Parallel()
	structureLayoutBuildProduct(test, markdownLayoutProductRoot(test), "native")
}

func TestProduct_MarkdownTableLowered(test *testing.T) {
	test.Parallel()
	tableLayoutBuildProduct(test, "lowered")
}

func TestProduct_MarkdownTableNativeTrue(test *testing.T) {
	test.Parallel()
	tableLayoutBuildProduct(test, "native-true")
}

func TestProduct_MarkdownTableNativeFalse(test *testing.T) {
	test.Parallel()
	tableLayoutBuildProduct(test, "native-false")
}

func TestProduct_MarkdownWhitespaceLowered(test *testing.T) {
	test.Parallel()
	setupContext, cancel := markdownLayoutSetupContext(test.Context())
	defer cancel()
	whitespaceLayoutBuildProduct(test, setupContext, markdownLayoutProductRoot(test), "list_probe.ts", "lowered")
}

func TestProduct_MarkdownWhitespaceNativeTrue(test *testing.T) {
	test.Parallel()
	setupContext, cancel := markdownLayoutSetupContext(test.Context())
	defer cancel()
	products := whitespaceLayoutBuildProduct(
		test,
		setupContext,
		markdownLayoutProductRoot(test),
		"list_probe.ts",
		"lowered",
	)
	whitespaceLayoutNativeProduct(test, setupContext, products, true)
}

func TestProduct_MarkdownWhitespaceNativeFalse(test *testing.T) {
	test.Parallel()
	setupContext, cancel := markdownLayoutSetupContext(test.Context())
	defer cancel()
	products := whitespaceLayoutBuildProduct(
		test,
		setupContext,
		markdownLayoutProductRoot(test),
		"list_probe.ts",
		"lowered",
	)
	whitespaceLayoutNativeProduct(test, setupContext, products, false)
}

func TestProduct_MarkdownWhitespacePolicyLowered(test *testing.T) {
	test.Parallel()
	setupContext, cancel := markdownLayoutSetupContext(test.Context())
	defer cancel()
	whitespaceLayoutBuildProduct(test, setupContext, markdownLayoutProductRoot(test), "whitespace_probe.ts", "lowered")
}
func TestProduct_MarkdownWhitespacePolicyNative(test *testing.T) {
	test.Parallel()
	setupContext, cancel := markdownLayoutSetupContext(test.Context())
	defer cancel()
	whitespaceLayoutPolicySetup(test, setupContext)
}
func TestProduct_MarkdownWhitespaceManifest(test *testing.T) {
	test.Parallel()
	whitespaceLayoutReadyProducts(test)
}
