package oracle

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/047cb0d_n_element_plain.a",
		"go/tests/oracle/testdata/047cb0d_n_element.a",
		"go/tests/oracle/testdata/047cb0d_n_element_method.a",
		"go/tests/oracle/testdata/047cb0d_n_param.a",
		"go/tests/oracle/testdata/047cb0d_n_numparam.a",
		"go/tests/oracle/testdata/047cb0d_n_coalesce.a",
		"go/tests/oracle/testdata/047cb0d_n_typeof.a",
		"go/tests/oracle/testdata/047cb0d_n_template.a",
		"go/tests/oracle/testdata/047cb0d_n_optional.a",
		"go/tests/oracle/testdata/047cb0d_n_arrayindex.a",
		"go/tests/oracle/testdata/047cb0d_n_paren.a",
		"go/tests/oracle/testdata/047cb0d_n_conditional.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, false})
	}
}
