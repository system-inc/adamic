package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Scaffold, never for main: each narrowing_array_demand fixture as Node, lowering, sanitized native and the
// JavaScript backend see it, logged, nothing asserted.
func TestGa8Road3Probe(t *testing.T) {
	directory := filepath.Join(repository, "internal/oracle/testdata/narrowing_array_demand")
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".ts") {
			continue
		}
		t.Run(entry.Name(), func(t *testing.T) {
			path := filepath.Join(directory, entry.Name())
			node := onNode(t, path)
			t.Logf("R3 %s node: exit %d stdout %q stderr %.300q", entry.Name(), node.exitCode, node.stdout, node.stderr)
			program, err := lowered(t, path)
			if err != nil {
				t.Logf("R3 %s lower: stops: %v", entry.Name(), err)
				return
			}
			sanitized, _ := nativelyUncached(t, program)
			t.Logf("R3 %s native: exit %d stdout %q stderr %.600q", entry.Name(), sanitized.exitCode, sanitized.stdout, sanitized.stderr)
			script := onJavaScriptBackend(t, program)
			t.Logf("R3 %s javascript: exit %d stdout %q stderr %.600q", entry.Name(), script.exitCode, script.stdout, script.stderr)
		})
	}
}
