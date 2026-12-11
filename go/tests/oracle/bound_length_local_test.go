package oracle

import (
	"errors"
	"github.com/system-inc/adamic/go/compiler/lower"
	"path/filepath"
	"testing"
)

func TestBoundLengthLocalAgrees(test *testing.T) {
	test.Parallel()
	optionalReceiverAgrees(test, "bound_length_local.a")
}
func TestBoundLengthLocalKeepsRefusals(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, what string }{
		{"class_method", "a bound function's length (bound length metadata)"},
		{"own_method", "a bound function's length (bound length metadata)"},
		{"erased_rebind", "a bound function's length (bound length metadata)"},
		{"name", "a bound function's name (bound name metadata)"},
		{"rest", "bind of a rest-parameter function"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/bound_length_refused", row.name+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, path)
			var yet *lower.NotYet
			if !errors.As(loweredError, &yet) || yet.What != row.what {
				test.Fatalf("want %q, got %v", row.what, loweredError)
			}
		})
	}
}

// These historical stop fixtures now agree; keep their paths so the admission
// delta also measures their transition from the base's refusal.
func TestBoundLengthFormerRefusalsAgree(test *testing.T) {
	test.Parallel()
	for _, fixture := range []string{"length.a", "typeof_length.a"} {
		test.Run(fixture, func(test *testing.T) {
			test.Parallel()
			optionalReceiverAgrees(test, "bind_refused/"+fixture)
		})
	}
}
