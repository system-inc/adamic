package oracle

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

func init() {
	for _, name := range []string{
		"01_token_range.a",
		"02_node_range.a",
		"03_jsdoc_range.a",
		"04_parse_tree_mask.a",
		"05_local_export_flags.a",
		"09_symbol_exclusion_mask.a",
		"10_string_enum.a",
		"12_diagnostic_reverse_lookup.a",
		"13_regex_map_keys.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"go/tests/typescript/fixtures/enums/" + name, true, false})
	}
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/enums_names.a", true, false})
	// Reads: go/tests/typescript/fixtures/enums/07_regex_array_map.a
	fixtures = append(fixtures, struct {
		path            string
		lowers, checked bool
	}{
		"go/tests/typescript/fixtures/enums/07_regex_array_map.a", true, true,
	})
}

// Keep the original upstream contracts intact. These boundaries require source adaptation,
// rather than turning off the checker or treating mutable enum containers as covariant.
func TestStage3EnumBoundaries(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, rule string
		checker    bool
	}{
		{"06_set_node_flags.a", "invariant-mutable", false},
		{"08_debug_format_enum.a", "TS2532", true},
		{"11_format_syntax_kind.a", "TS2532", true},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/typescript/fixtures/enums", probe.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loadError := load.Load([]string{path})
			boundaryError := loadError
			if boundaryError == nil {
				_, boundaryError = lower.Lower(context.Background(), program)
			}
			var refused *lower.Refused
			var checked *load.CheckError
			if (probe.checker && !errors.As(boundaryError, &checked)) ||
				(!probe.checker && !errors.As(boundaryError, &refused)) ||
				boundaryError == nil ||
				!strings.Contains(boundaryError.Error(), probe.rule) {
				test.Fatalf("want boundary %s, got %v", probe.rule, boundaryError)
			}
		})
	}
}

// The reverse map's first write is past the end of an empty array: both backends stop there, where Node grows it.
// Mutant (array_set_bounds.mutant.md): the inline adamic_array_set without its bounds check.
func TestStage3EnumSparseArrayBoundary(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/typescript/fixtures/enums/07_regex_array_map.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	want := run{stderr: []byte("adamic: panic: index 1 is outside an array of length 0\n"), exitCode: 70}
	native, _ := natively(test, program)
	for name, result := range map[string]run{"native": native, "javascript": onJavaScriptBackend(test, program)} {
		if difference := disagreement(want, result); difference != "" {
			test.Errorf("%s: %s; %+v", name, difference, result)
		}
	}
	if node := onNode(test, path); node.exitCode != 0 {
		test.Fatalf("Node must grow its sparse array: %+v", node)
	}
}

// Integer reverse keys stay sorted, while forward member names retain declaration order.
// This mutant finishes normally; only the independent source observation catches its ordering.
func TestEnumNameEnumerationMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/enums_names.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	changed := false
	for _, statement := range program.Main {
		declaration, ok := statement.(ir.Declare)
		if !ok || program.Locals[declaration.Local].Name != "Names" {
			continue
		}
		literal, ok := declaration.Value.(ir.ObjectLiteral)
		if !ok {
			continue
		}
		first, second := -1, -1
		for index, field := range literal.Fields {
			if field.Name == "Zero" {
				first = index
			}
			if field.Name == "One" {
				second = index
			}
		}
		if first >= 0 && second >= 0 {
			literal.Fields[first], literal.Fields[second] = literal.Fields[second], literal.Fields[first]
			changed = true
		}
	}
	if !changed {
		test.Fatal("mutant changed no enum fields")
	}
	mutant, _ := natively(test, program)
	if mutant.exitCode != 0 || len(mutant.stderr) != 0 {
		test.Fatalf("mutant must finish cleanly: %+v", mutant)
	}
	if difference := disagreement(onNode(test, path), mutant); difference != "stdout differs" {
		test.Fatalf("want Node stdout catch, got %q", difference)
	}
}
