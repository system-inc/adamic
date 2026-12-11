package oracle

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/census_predicate_marker.a",
		"go/tests/oracle/testdata/census_predicate_marker_live.a",
	} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{path, true, false})
	}
}
