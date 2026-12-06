package oracle

import (
	"path/filepath"
	"testing"
)

// A getter-backed member read through a structural view's readonly field runs the getter, as Node does:
// finishAccessors rewrites every read of an accessor name into its dispatcher (class_accessors.go), so the view
// #rv75m9k's road B puts over tsc's NodeFactory reads what tsc reads. Natively and on the JavaScript backend, each
// read makes a fresh closure. Mutant: noteAccessorNames records no name, and the native row reads the getter's slot
// instead of running it.
func TestGetterReadThroughView(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/getter_view/factory.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("a getter-backed member read through a view must lower: %v", loweredError)
	}
	node := onNode(test, path)
	if node.exitCode != 0 || string(node.stdout) != "12\n13\nfactory\n" {
		test.Fatalf("Node: %+v", node)
	}
	native, _ := natively(test, program)
	for backend, got := range map[string]run{"native": native, "javascript": onJavaScriptBackend(test, program)} {
		if difference := disagreement(node, got); difference != "" {
			test.Fatalf("%s disagrees with Node: %s", backend, difference)
		}
	}
}
