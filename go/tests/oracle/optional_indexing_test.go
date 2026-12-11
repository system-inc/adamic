package oracle

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/optional_indexing_array.a",
		"go/tests/oracle/testdata/optional_indexing_string.a",
		"go/tests/oracle/testdata/optional_indexing_string_gap.a",
		"go/tests/oracle/testdata/optional_indexing_typed_array.a",
		"go/tests/oracle/testdata/optional_indexing_map.a",
		"go/tests/oracle/testdata/optional_indexing_chain.a",
		"go/tests/oracle/testdata/optional_aside_throw.a",
	} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{path, true, false})
	}
}
