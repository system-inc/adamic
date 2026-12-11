package oracle

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/census_optional_values_system.a",
		"go/tests/oracle/testdata/census_optional_values_forms.a",
		"go/tests/oracle/testdata/census_optional_values_receivers.a",
		"go/tests/oracle/testdata/census_optional_values_padding.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, false})
	}
}
