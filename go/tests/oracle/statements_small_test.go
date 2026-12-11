package oracle

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/statements_small_prefix.a",
		"go/tests/oracle/testdata/statements_small_parameters.a",
		"go/tests/oracle/testdata/statements_small_throw.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, false})
	}
}
