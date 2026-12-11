package oracle

import (
	"path/filepath"
	"testing"
)

// A shorthand { __proto__ } makes an own key named __proto__ in JavaScript, never the prototype, so the
// JavaScript backend writes it computed (objectKey, go/compiler/javascript/javascript.go) and each program
// here agrees with Node on both backends, natively under the leak check (#pyak7te, Adamic's ruling: fix
// the backend, don't refuse the program). The quoted key it wrote before set the prototype, and
// Object.keys then stopped with exit 70 on the JavaScript backend alone.
func TestShorthandProtoIsAnOwnKey(test *testing.T) {
	test.Parallel()
	for name, stdout := range map[string]string{
		"shorthand":    "__proto__,own\n",
		"inline_plain": "__proto__,own\n",
		"inline":       "__proto__,own\n",
		"then_clean":   "__proto__,own\na,z\n",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/proto_shorthand", name+".ts"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || string(truth.stdout) != stdout {
				test.Fatalf(
					"Node must print %q: exit %d, stdout %q, stderr %q",
					stdout,
					truth.exitCode,
					truth.stdout,
					truth.stderr,
				)
			}
			backend := onJavaScriptBackend(test, program)
			if diff := disagreement(truth, backend); diff != "" {
				test.Fatalf(
					"javascript: %s; backend stdout %q stderr %q exit %d",
					diff,
					backend.stdout,
					backend.stderr,
					backend.exitCode,
				)
			}
			actual, leaked, comparable := nativelyCheckingLeaks(test, program, true)
			if leaked != "" {
				test.Fatalf("leaks: %s", leaked)
			}
			if comparable {
				if diff := disagreement(truth, actual); diff != "" {
					test.Fatalf(
						"native: %s; stdout %q stderr %q exit %d",
						diff,
						actual.stdout,
						actual.stderr,
						actual.exitCode,
					)
				}
			}
		})
	}
}
