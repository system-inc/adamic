package oracle

import (
	"path/filepath"
	"testing"
)

func init() {
	for _, name := range []string{"delete", "foreach", "effects", "result"} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{
			"internal/oracle/testdata/library_optional_receiver_" + name + ".a", true, false,
		})
	}
}

// A selectable behavioral pin for the argument-before-guard production mutant.
// The fixture families also hold all four witnesses to native, JavaScript and `WASI`.
func TestOptionalReceiverArgumentEffects(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "internal/oracle/testdata/library_optional_receiver_effects.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	truth := onNode(test, path)
	actual, leaked, comparable := nativelyCheckingLeaks(test, program, true)
	if leaked != "" {
		test.Errorf("leaks: %s", leaked)
	}
	if !comparable {
		test.Fatal("native observation unavailable")
	}
	for name, got := range map[string]run{"native": actual, "JavaScript": onJavaScriptBackend(test, program)} {
		if difference := disagreement(truth, got); difference != "" {
			test.Errorf(
				"%s: %s; Node stdout=%q; backend stdout=%q stderr=%q",
				name,
				difference,
				truth.stdout,
				got.stdout,
				got.stderr,
			)
		}
	}
}
