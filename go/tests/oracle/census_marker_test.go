package oracle

func init() {
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/census_never_rest_marker.a", true, false})
}
