package lint

import (
	"testing"
	"time"
)

func TestEmittedJavaScriptMismatch(test *testing.T) {
	test.Parallel()
	emittedMismatchUnion(test)
}

// Independently selectable preparation check; shards use the same once themselves.
func TestEmittedJavaScriptMismatch_Setup(test *testing.T) {
	test.Parallel()
	started := time.Now()
	emittedMismatchSetup(test)
	test.Logf("TestEmittedJavaScriptMismatch (setup): %.3fs", time.Since(started).Seconds())
}

func TestCompleteSuggestionSerialization(test *testing.T) {
	test.Parallel()
	completeSuggestionUnion(test)
}

func TestSuggestionAlongsideAutomaticFix(test *testing.T) {
	test.Parallel()
	suggestionAlongsideUnion(test)
}
