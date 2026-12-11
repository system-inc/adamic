package oracle

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/census_boolean_negation.a",
		"go/tests/oracle/testdata/census_boolean_sieve.a",
		"go/tests/oracle/testdata/census_boolean_operators.a",
		"go/tests/oracle/testdata/census_boolean_dead_branch.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, false})
	}
}
