package oracle

import (
	"path/filepath"
	"testing"
)

func TestBoxedRestSpread(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"p1", "p2", "p3", "p4", "p5", "p6", "h02", "h03",
		"extra-push", "extra-forward-twice", "extra-function",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join("testdata", "boxed_rest_spread", name+".a"))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNode(test, path)
			got, binary := natively(test, program)
			for name, run := range map[string]run{
				"sanitized": got, "release": released(test, program), "JavaScript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(truth, run); difference != "" {
					test.Errorf(
						"%s: %s; Node %q, got %q; stderr %q",
						name,
						difference,
						truth.stdout,
						run.stdout,
						run.stderr,
					)
				}
			}
			if leaked := leaks(test, program, binary); leaked != "" {
				test.Fatal(leaked)
			}
		})
	}
}
