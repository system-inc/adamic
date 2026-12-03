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
			path, err := filepath.Abs(filepath.Join("testdata", "boxed_rest_spread", name+".a"))
			if err != nil {
				test.Fatal(err)
			}
			program, err := lowered(test, path)
			if err != nil {
				test.Fatal(err)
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
