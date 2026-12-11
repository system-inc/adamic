package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

func TestNonNullAdamicRefusal(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/admission/lowering-repros/r05/main.a
	for _, fixture := range []struct{ path, position string }{
		{"go/tests/admission/lowering-repros/r05/main.a", ":2:59"},
		{"go/tests/oracle/testdata/non_null_refused/initialized.a", ":73:16"},
	} {
		test.Run(fixture.path, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, fixture.path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, path)
			var refused *lower.Refused
			want := path +
				fixture.position +
				": Adamic 0.1 refuses the non-null assertion !; write ?? panic('why it can't be missing'), or narrow and handle the missing case"
			if !errors.As(loweredError, &refused) || !strings.HasSuffix(loweredError.Error(), want) {
				test.Fatalf("got %v, want %q", loweredError, want)
			}
		})
	}
}
