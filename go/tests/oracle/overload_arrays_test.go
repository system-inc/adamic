package oracle

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/overload_array_to_map.a",
		"go/tests/oracle/testdata/overload_inference_contracts.a",
		"go/tests/oracle/testdata/overload_array_to_multimap.a",
		"go/tests/oracle/testdata/overload_array_to_numeric_map.a",
	} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{path, true, false})
	}
}
