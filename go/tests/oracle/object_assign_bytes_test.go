package oracle

import "testing"

const objectAssignBytesFixture = "go/tests/oracle/testdata/library_object_assign_bytes.a"

func init() {
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{objectAssignBytesFixture, true, false})
}

// String references print from their non-null pointer even before the byte-copy
// fix. The runtime-only null and sentinel cases live in go/compiler/native.
func TestObjectAssignBytesAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, backend := range []struct {
		name  string
		index int
	}{{"native", 0}, {"javascript", 2}} {
		test.Run(backend.name, func(test *testing.T) {
			test.Parallel()
			fixtureAgreesOnBackend(test, objectAssignBytesFixture, backend.index)
		})
	}
}
