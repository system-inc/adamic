package oracle

// element_access_numeric_keys.ts is a const table keyed by two enum members and a literal, read only through its
// keys, which lowers by Adamic's ruling (A) on #d1chbm7 (go/compiler/lower/lowering_numeric_keys.go): both backends are
// held to Node's `a b seven` by TestNativeAgreesWithNode.
func init() {
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/element_access_numeric_keys.ts", true, false})
}
