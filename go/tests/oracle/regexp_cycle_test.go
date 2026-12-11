package oracle

func init() {
	// Reads: go/internal/fresh/testdata/regexp_tree.ts
	for _, path := range []string{
		"go/internal/fresh/testdata/regexp_tree.ts",
		"go/tests/oracle/testdata/regexp_cycle_fields.a",
		"go/tests/oracle/testdata/regexp_cycle_collections.a",
		"go/tests/oracle/testdata/regexp_cycle_closures.a",
		"go/tests/oracle/testdata/regexp_cycle_weak.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, false})
	}
}
