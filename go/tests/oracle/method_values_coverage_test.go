package oracle

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/method_coverage_alias_order.a",
		"go/tests/oracle/testdata/method_coverage_array_mutations.a",
		"go/tests/oracle/testdata/method_coverage_array_values.a",
		"go/tests/oracle/testdata/method_coverage_bound_strings.a",
		"go/tests/oracle/testdata/method_coverage_codes.a",
		"go/tests/oracle/testdata/method_coverage_conversions.a",
		"go/tests/oracle/testdata/method_coverage_empty_alias_tdz.a",
		"go/tests/oracle/testdata/method_coverage_format_failure.a",
		"go/tests/oracle/testdata/method_coverage_map_parsers.a",
		"go/tests/oracle/testdata/method_coverage_map_strings.a",
		"go/tests/oracle/testdata/method_coverage_math.a",
		"go/tests/oracle/testdata/method_coverage_number_formats.a",
		"go/tests/oracle/testdata/method_coverage_number_statics.a",
		"go/tests/oracle/testdata/method_coverage_object_descriptors.a",
		"go/tests/oracle/testdata/method_coverage_object_statics.a",
		"go/tests/oracle/testdata/method_coverage_object_tags.a",
		"go/tests/oracle/testdata/method_coverage_receiver_order.a",
		"go/tests/oracle/testdata/method_coverage_string_at.a",
		"go/tests/oracle/testdata/method_coverage_string_charat.a",
		"go/tests/oracle/testdata/method_coverage_string_charcodeat.a",
		"go/tests/oracle/testdata/method_coverage_string_codepointat.a",
		"go/tests/oracle/testdata/method_coverage_string_concat.a",
		"go/tests/oracle/testdata/method_coverage_string_endswith.a",
		"go/tests/oracle/testdata/method_coverage_string_includes.a",
		"go/tests/oracle/testdata/method_coverage_string_indexof.a",
		"go/tests/oracle/testdata/method_coverage_string_lastindexof.a",
		"go/tests/oracle/testdata/method_coverage_string_normalize.a",
		"go/tests/oracle/testdata/method_coverage_string_overloads.a",
		"go/tests/oracle/testdata/method_coverage_string_padend.a",
		"go/tests/oracle/testdata/method_coverage_string_padstart.a",
		"go/tests/oracle/testdata/method_coverage_string_repeat.a",
		"go/tests/oracle/testdata/method_coverage_string_slice.a",
		"go/tests/oracle/testdata/method_coverage_string_startswith.a",
		"go/tests/oracle/testdata/method_coverage_string_substring.a",
		"go/tests/oracle/testdata/method_coverage_string_tolowercase.a",
		"go/tests/oracle/testdata/method_coverage_string_tostring.a",
		"go/tests/oracle/testdata/method_coverage_string_touppercase.a",
		"go/tests/oracle/testdata/method_coverage_string_trim.a",
		"go/tests/oracle/testdata/method_coverage_string_trimend.a",
		"go/tests/oracle/testdata/method_coverage_string_trimstart.a",
		"go/tests/oracle/testdata/method_coverage_string_valueof.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, false})
	}
}
