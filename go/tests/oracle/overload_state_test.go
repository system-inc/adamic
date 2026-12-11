package oracle

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/overload_mutate_map.a",
		"go/tests/oracle/testdata/overload_mutate_map_skipping_new.a",
		"go/tests/oracle/testdata/overload_resolve_type_names.a",
		"go/tests/oracle/testdata/overload_sort_deduplicate.a",
	} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{path, true, false})
	}
}
