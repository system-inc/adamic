package oracle

func init() {
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/element_access_boolean.a", true, false})
}
