package build_cache

import (
	"os"
	"testing"
)

func TestSettleProbeNestedLabels(test *testing.T) {
	look := func(name string) { _, _ = os.Stat(name) }
	labelled("1", func() {
		look("probe-a")
		labelled("2", func() { look("probe-b") })
		look("probe-c")
		done := make(chan bool)
		go func() { look("probe-d"); close(done) }()
		<-done
	})
	look("probe-e")
}
