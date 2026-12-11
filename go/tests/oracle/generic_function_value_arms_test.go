package oracle

func init() {
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{"go/tests/oracle/testdata/generic_function_value_arms.a", true, false})
}
