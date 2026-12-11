package native

// go/compiler/native_runtime/c/case_tables.h is Unicode's case mappings for the version Node carries, and
// generate_case_tables writes it; TestCaseTablesMatchNodesUnicode says when Node has moved on.
//go:generate go run ./generate_case_tables
//go:generate go run ./generate_normalize_tables
