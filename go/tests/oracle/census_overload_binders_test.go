package oracle

func init() {
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{"go/tests/oracle/testdata/census_overload_binders.a", true, false})
}
