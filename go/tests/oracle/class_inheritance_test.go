package oracle

// The shared oracle runs this fixture against source Node, generated JavaScript, native release,
// ASan/UBSan and the leak check. Register separately to avoid changing oracle_test.go's fixture list.
func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/class_features_static.a",
		"go/tests/oracle/testdata/class_features_static_private.a",
		"go/tests/oracle/testdata/class_features_private.a",
		"go/tests/oracle/testdata/class_features_accessors.a",
		"go/tests/oracle/testdata/class_features_twice.a",
		"go/tests/oracle/testdata/class_features_retained.a",
		"go/tests/oracle/testdata/class_features_distinct.a",
		"go/tests/oracle/testdata/class_inheritance.a",
		"go/tests/oracle/testdata/class_inheritance_exceptions.a",
		"go/tests/oracle/testdata/class_inheritance_order.a",
		"go/tests/oracle/testdata/class_identity.a",
		"go/tests/oracle/testdata/class_inheritance_memory.a",
		"go/tests/oracle/testdata/class_inheritance_generic.a",
		"go/tests/oracle/testdata/class_inheritance_interface.a",
		"go/tests/oracle/testdata/class_private_generic.a",
		"go/tests/oracle/testdata/class_private_members.a",
		"go/tests/oracle/testdata/class_inheritance_conditional.a",
		"go/tests/oracle/testdata/class_super_closure.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, false})
	}
}
