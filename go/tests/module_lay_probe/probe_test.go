// Package module_lay_probe is a scaffold for Loom's #n971r38, never merged: it imports a public module that no job
// image carries, so a sealed job builds it only when Loom lays the commit's modules from the proxy.
package module_lay_probe

import (
	"testing"

	"github.com/dustin/go-humanize"
)

func TestAModuleTheImageLacksBuilds(test *testing.T) {
	test.Parallel()
	if got := humanize.Bytes(1500); got != "1.5 kB" {
		test.Fatalf("humanize.Bytes(1500) = %q, want 1.5 kB", got)
	}
}
