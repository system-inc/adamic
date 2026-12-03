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
			path, err := filepath.Abs(filepath.Join("testdata", "method_destructuring", name+".ts"))
			if err != nil {
				test.Fatal(err)
			}
			want := onNode(test, path)
			if want.exitCode != 0 || len(want.stdout) == 0 {
				test.Fatalf("Node did not make an observation: %#v", want)
			}
			program, err := lowered(test, path)
			if err != nil {
				test.Fatal(err)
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
