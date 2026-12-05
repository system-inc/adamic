package oracle

import (
	"path/filepath"
	"testing"
)

func TestDetachableMethodDestructuringAgrees(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"arrow", "method-bind", "fixed-bind", "getter", "generic-arrow",
		"assignment", "renamed", "class-arrow", "shared-arrow", "sys-wrapped", "write-fresh-parameter",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join("testdata", "method_destructuring", name+".ts"))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			want := onNode(test, path)
			if want.exitCode != 0 || len(want.stdout) == 0 {
				test.Fatalf("Node did not make an observation: %#v", want)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			for backend, got := range map[string]run{
				"JavaScript": onJavaScriptBackend(test, program),
				"native":     released(test, program),
			} {
				if diff := disagreement(want, got); diff != "" {
					test.Errorf("%s: %s", backend, diff)
				}
			}
		})
	}
}
