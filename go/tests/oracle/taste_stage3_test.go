package oracle

// Preserve the real source fixtures. Unsupported entries remain in the manifest
// and observation report; these entries must match source Node in both backends.
// This package's tests read stage3's fixtures across their directories, here, in host_status_test.go,
// assignment_proofs_test.go and checked_views_v2_migration_test.go, so they declare them whole.
// Reads: go/tests/typescript/fixtures/*
func init() {
	for _, name := range []string{
		"01_diagnostic_code.a", "03_diagnostic_file.a", "04_jsx_runtime.a",
		"05_this_type.a", "07_compact.a", "09_literal_cache.a",
		"10_global_import_meta.a", "12_symbol_links.a",
		"14_relative_complement.a", "15_barrel.a", "16_scan_exclamation.a",
		"18_named_export.a", "19_deprecated_flags.a", "20_jsdoc_terminate.a",
		"22_assignment_once.a", "23_labels_finally.a", "24_proportional_conditions.a",
	} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/typescript/fixtures/taste/" + name, true, false})
	}
	// Writes an optional field to a node a literal made without it, which waits on optional presence.
	// Reads: go/tests/typescript/fixtures/taste/17_binder_flow.a
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{"go/tests/typescript/fixtures/taste/17_binder_flow.a", false, false})
	// 13_void_callback.a reads a void callback's result, which H2 refuses for good (#x2gt39p), so it has no
	// Node agreement to hold; stage3's TestFixturesTaste holds its refusal.
}
