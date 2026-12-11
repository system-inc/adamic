package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

func init() {
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{"go/tests/oracle/testdata/scout_nullable_objects.a", true, false})
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{"go/tests/oracle/testdata/scout_nullable_object_stale_field.a", true, true})
}

func init() {
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{"go/tests/oracle/testdata/scout_nullable_object_null_field.a", true, false})
}

func init() {
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{"go/tests/oracle/testdata/scout_nullable_object_stale_local.a", true, true})
}

func TestNullableObjectMapKeepsArrayStorageViewNotYet(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/scout_nullable_storage_refused/array_callback.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	node := onNode(test, path)
	if node.exitCode != 0 || string(node.stdout) != "null\n" || len(node.stderr) != 0 {
		test.Fatalf("Node: exit=%d stdout=%q stderr=%q", node.exitCode, node.stdout, node.stderr)
	}
	_, loweredError := lowered(test, path)
	var pending *lower.NotYet
	if !errors.As(loweredError, &pending) ||
		!strings.Contains(loweredError.Error(), "sharing nullable object storage with different null/undefined tags") {
		test.Fatalf("want shared-storage NotYet, got %v", loweredError)
	}
}

// A search adapts only its callback's value parameter, so an array parameter
// viewing the receiver's storage with different nullable tags still stops.
func TestNullableObjectSearchKeepsArrayStorageViewNotYet(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/scout_nullable_storage_refused/search_callback.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	node := onNode(test, path)
	if node.exitCode != 0 || string(node.stdout) != "0\n" || len(node.stderr) != 0 {
		test.Fatalf("Node: exit=%d stdout=%q stderr=%q", node.exitCode, node.stdout, node.stderr)
	}
	_, loweredError := lowered(test, path)
	var pending *lower.NotYet
	if !errors.As(loweredError, &pending) ||
		!strings.Contains(loweredError.Error(), "sharing nullable object storage with different null/undefined tags") {
		test.Fatalf("want shared-storage NotYet, got %v", loweredError)
	}
}
