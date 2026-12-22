// Package oracle holds Adamic's differential test: every fixture runs twice, from source on Node and
// as a native binary stage 0 built, and the two must agree byte for byte on stdout and stderr and
// exactly on the exit code. A disagreement is a miscompile until proven otherwise.
package oracle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// repository is the repository's root, from this package's directory.
const repository = "../../.."

// fixtures is every program the oracle knows, and whether stage 0 lowers it yet. A program that
// doesn't lower yet must still be refused loudly, with where and what, so all of them are run every
// time and the list says exactly how far stage 0 has come. Each program is loaded with its imports, so
// 07_modules/main.ts reads geometry.ts beside it, and request.a reads module.a.
// Reads: go/command/adamic/testdata/*
// Reads: go/command/adamic/testdata/wasi/request.a
// Reads: go/compiler/load/testdata/*
// Reads: go/compiler/load/testdata/0.1/compile/01_hello.ts
// Reads: go/compiler/load/testdata/0.1/compile/02_fizzbuzz.ts
// Reads: go/compiler/load/testdata/0.1/compile/03_shapes.ts
// Reads: go/compiler/load/testdata/0.1/compile/04_closures.ts
// Reads: go/compiler/load/testdata/0.1/compile/05_wordcount.ts
// Reads: go/compiler/load/testdata/0.1/compile/06_stack.ts
// Reads: go/compiler/load/testdata/0.1/compile/07_modules/main.ts
// Reads: go/compiler/load/testdata/0.1/compile/08_results.ts
// Reads: go/compiler/load/testdata/0.1/compile/09_tree.ts
// Reads: go/compiler/load/testdata/0.1/compile/10_unicode.ts
// Reads: go/tests/typescript/host/fs_directory.a
var fixtures = []struct {
	path   string
	lowers bool

	// checked is a program whose inserted check fires: there, Node running the source doesn't have
	// the check, so the native binary is held to the JavaScript backend, which does.
	checked bool
}{
	{"go/tests/oracle/testdata/date_iso_string.a", true, false},
	{"go/tests/oracle/testdata/array_slice_bounds.a", true, false},
	{"go/tests/oracle/testdata/array_union.a", true, false},
	{"go/tests/oracle/testdata/node_inspector_doomed.a", true, false},
	{"go/tests/oracle/testdata/inspector_bare_let.a", true, false},
	{"go/tests/oracle/testdata/inspector_doomed_let.a", true, false},
	{"go/tests/oracle/testdata/process_optional_present_read.a", true, false},
	{"go/tests/oracle/testdata/release_fma.a", true, false},
	{"go/tests/oracle/testdata/async_catch_return.a", true, false},
	{"go/tests/oracle/testdata/async_catches.a", true, false},
	{"go/tests/oracle/testdata/async_closures.a", true, false},
	{"go/tests/oracle/testdata/async_conditions.a", true, false},
	{"go/tests/oracle/testdata/async_control.a", true, false},
	{"go/tests/oracle/testdata/async_escaped_capture.a", true, false},
	{"go/tests/oracle/testdata/async_frame_capture_safe.a", true, false},
	{"go/tests/oracle/testdata/async_fresh_holder.a", true, false},
	{"go/tests/oracle/testdata/async_live_values.a", true, false},
	{"go/tests/oracle/testdata/async_methods.a", true, false},
	{"go/tests/oracle/testdata/async_mutation.a", true, false},
	{"go/tests/oracle/testdata/async_operand_order.a", true, false},
	{"go/tests/oracle/testdata/async_promise_expression.a", true, false},
	{"go/tests/oracle/testdata/async_receiver.a", true, false},
	{"go/tests/oracle/testdata/async_snapshots.a", true, false},
	{"go/tests/oracle/testdata/async_void_value.a", true, false},
	{"go/tests/oracle/testdata/async_refused/async_refuse_arrow_thenable.a", false, false},
	{"go/tests/oracle/testdata/async_refused/async_refuse_frame_capture_cycle.a", false, false},
	{"go/tests/oracle/testdata/async_loop_body_capture.a", true, false},
	{"go/tests/oracle/testdata/async_refused/async_refuse_return_thenable.a", false, false},
	{"go/tests/oracle/testdata/views_deep_chain.ts", true, false},
	{"go/tests/oracle/testdata/moves/accepted/objects.a", true, false},
	{"go/tests/oracle/testdata/moves/accepted/cleanup.a", true, false},
	{"go/tests/oracle/testdata/string_views_lifetime.a", true, false},
	{"go/tests/oracle/testdata/string_views_holders.a", true, false},
	{"go/tests/oracle/testdata/string_views_throw.a", true, false},
	{"go/tests/oracle/testdata/string_views_loops.a", true, false},
	{"go/tests/oracle/testdata/string_views_policy.a", true, false},
	{"go/tests/oracle/testdata/string_views_methods.a", true, false},
	{"go/tests/oracle/testdata/string_views_characters.a", true, false},
	{"go/tests/oracle/testdata/string_views_calls.a", true, false},
	{"go/tests/oracle/testdata/string_views_surrogates.a", true, false},
	{"go/tests/oracle/testdata/non_null.ts", true, false},
	{"go/tests/oracle/testdata/non_null_map.ts", true, true},
	{"go/tests/oracle/testdata/non_null_catch.ts", true, true},
	{"go/tests/oracle/testdata/non_null_field.ts", true, true},
	{"go/tests/oracle/testdata/non_null_capture.ts", true, true},
	{"go/tests/oracle/testdata/non_null_array.ts", true, true},
	{"go/tests/oracle/testdata/non_null_union.ts", true, true},
	{"go/tests/oracle/testdata/non_null_boolean.ts", true, true},
	{"go/tests/oracle/testdata/non_null_null.ts", true, true},
	{"go/tests/oracle/testdata/typeof_null.a", true, false},
	{"go/tests/oracle/testdata/route_targets_callbacks.a", true, false},
	{"go/tests/oracle/testdata/route_targets_virtual_fresh.a", true, false},
	{"go/tests/oracle/testdata/route_targets_unknown.a", true, false},
	{"go/tests/oracle/testdata/route_targets_bound_method.a", true, false},
	{"go/tests/oracle/testdata/route_targets_recursive.a", true, false},
	{"go/tests/oracle/testdata/route_targets_try_loop.a", true, false},
	{"go/tests/oracle/testdata/route_targets_accessor.a", true, false},
	{"go/tests/oracle/testdata/route_targets_sort_values.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_named_keys.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_named_keys.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_keys.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_keys.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_keep.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_keep.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_objects.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_objects.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_closures.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_closures.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_numbers.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_numbers.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_arrays.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_arrays.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_named_more.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_named_more.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_named_objects.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_named_objects.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_named_closures.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_named_closures.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_fnexpr.a", true, false},
	{"go/tests/oracle/testdata/set_foreach_fnexpr.a", true, false},
	{"go/tests/oracle/testdata/map_foreach_named_numbers.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_guards.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_callbacks.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_exclusions.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_spread.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_scope.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_depths.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_values.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_return.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_method.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_finally.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_parents.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_coverage_bounded.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_override.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_unknown.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_argument.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_walk.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_listener.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_write.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_reassigned.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_capture.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_captured_root.a", true, false},
	{"go/tests/oracle/testdata/borrow_chain_store.a", true, false},
	{"go/tests/oracle/testdata/call_targets_element.a", true, false},
	{"go/tests/oracle/testdata/call_targets_region.a", true, false},
	{"go/tests/oracle/testdata/call_targets_reuse.a", true, false},
	{"go/tests/oracle/testdata/call_targets_closure.a", true, false},
	{"go/tests/oracle/testdata/call_targets_sort.a", true, false},
	{"go/tests/oracle/testdata/input_spread_local.a", true, false},
	{"go/tests/oracle/testdata/input_spread_ordinary.a", true, false},
	{"go/tests/oracle/testdata/library_object_keys.a", true, false},
	{"go/tests/oracle/testdata/library_object_is.a", true, false},
	{"go/tests/oracle/testdata/library_object_has_own.a", true, false},
	{"go/tests/oracle/testdata/library_object_assign.a", true, false},
	{"go/tests/oracle/testdata/library_object_freeze.a", true, false},
	{"go/tests/oracle/testdata/library_object_freeze_write.a", true, false},
	{"go/tests/oracle/testdata/library_object_order.a", true, false},
	{"go/tests/oracle/testdata/library_object_assign_fields.a", true, false},
	{"go/tests/oracle/testdata/library_object_freeze_alias.a", true, false},
	{"go/tests/oracle/testdata/library_object_freeze_assign.a", true, false},
	{"go/tests/oracle/testdata/library_object_same.a", true, false},
	{"go/tests/oracle/testdata/library_object_own.a", true, false},
	{"dedication/dedication.a", true, false},
	{"go/command/adamic/testdata/wasi/request.a", true, false},
	// October 6 coverage: deeper dispatch, field order, ownership and subclass holders.
	{"go/tests/oracle/testdata/class_oct6_deep.a", true, false},
	{"go/tests/oracle/testdata/class_oct6_parameters.a", true, false},
	{"go/tests/oracle/testdata/class_oct6_release.a", true, false},
	{"go/tests/oracle/testdata/class_oct6_subclass_holder.a", true, false},

	{"go/tests/oracle/testdata/library_array_join.a", true, false},
	{"go/tests/oracle/testdata/library_array_iterators.a", true, false},
	{"go/tests/oracle/testdata/library_array_metadata.a", true, false},
	{"go/tests/oracle/testdata/library_array_with.a", true, false},
	{"go/tests/oracle/testdata/library_array_flat_map.a", true, false},
	{"go/tests/oracle/testdata/library_array_flat.a", true, false},
	{"go/tests/oracle/testdata/library_array_spliced.a", true, false},
	{"go/tests/oracle/testdata/library_array_copy_within.a", true, false},
	{"go/tests/oracle/testdata/library_array_search.a", true, false},
	{"go/tests/oracle/testdata/library_array_copy.a", true, false},
	{"go/tests/oracle/testdata/library_array_find_last.a", true, false},
	{"go/tests/oracle/testdata/json_stringify_scalars.a", true, false},
	{"go/tests/oracle/testdata/json_stringify_values.a", true, false},
	{"go/tests/oracle/testdata/json_stringify_options.a", true, false},
	{"go/tests/oracle/testdata/json_stringify_escapes.a", true, false},
	{"go/tests/oracle/testdata/json_stringify_numbers.a", true, false},
	{"go/tests/oracle/testdata/json_stringify_undefined.a", true, false},
	{"go/tests/oracle/testdata/json_stringify_indent.a", true, false},
	{"go/tests/oracle/testdata/json_stringify_keys.a", true, false},
	{"go/tests/oracle/testdata/json_stringify_replacer.a", true, false},
	{"go/tests/oracle/testdata/json_objects_literal.a", true, false},
	{"go/tests/oracle/testdata/json_objects_class.a", true, false},
	{"go/tests/oracle/testdata/json_objects_nested.a", true, false},
	{"go/tests/oracle/testdata/json_objects_optional.a", true, false},
	{"go/tests/oracle/testdata/json_objects_view_order.a", true, false},
	{"go/tests/oracle/testdata/json_objects_hidden.a", true, false},
	{"go/tests/oracle/testdata/json_objects_nullish.a", true, false},
	{"go/tests/oracle/testdata/json_objects_functions.a", true, false},
	{"go/tests/oracle/testdata/json_objects_nonfinite.a", true, false},
	{"go/tests/oracle/testdata/json_objects_decoded.a", true, false},
	{"go/tests/oracle/testdata/json_objects_null_variable.a", true, false},
	{"go/tests/oracle/testdata/json_objects_undefined_variable.a", true, false},
	{"go/tests/oracle/testdata/json_objects_logical_and_null.a", true, false},
	{"go/tests/oracle/testdata/json_objects_logical_coalesce_undefined.a", true, false},
	{"go/tests/oracle/testdata/library_function_expressions.a", true, false},
	{"go/tests/oracle/testdata/library_fnexpr_recurse.a", true, false},
	{"go/tests/oracle/testdata/library_fnexpr_store.a", true, false},
	{"go/tests/oracle/testdata/library_fnexpr_loops.a", true, false},
	{"go/tests/oracle/testdata/library_for_in.a", true, false},
	{"go/tests/oracle/testdata/library_for_in_keys.a", true, false},
	{"go/tests/oracle/testdata/library_for_in_live.a", true, false},
	{"go/tests/oracle/testdata/library_globals.a", true, false},
	{"go/tests/oracle/testdata/library_globals_typeof.a", true, false},
	{"go/compiler/load/testdata/0.1/compile/01_hello.ts", true, false},
	{"go/compiler/load/testdata/0.1/compile/02_fizzbuzz.ts", true, false},
	{"go/compiler/load/testdata/0.1/compile/03_shapes.ts", true, false},
	{"go/compiler/load/testdata/0.1/compile/04_closures.ts", true, false},
	{"go/compiler/load/testdata/0.1/compile/05_wordcount.ts", true, false},
	{"go/compiler/load/testdata/0.1/compile/06_stack.ts", true, false},
	{"go/compiler/load/testdata/0.1/compile/07_modules/main.ts", true, false},
	{"go/compiler/load/testdata/0.1/compile/08_results.ts", true, false},
	{"go/compiler/load/testdata/0.1/compile/09_tree.ts", true, false},
	{"go/compiler/load/testdata/0.1/compile/10_unicode.ts", true, false},
	{"go/tests/oracle/testdata/strings.a", true, false},
	{"go/tests/oracle/testdata/string_build_caches.a", true, false},
	{"go/tests/oracle/testdata/string_build_padding.a", true, false},
	{"go/tests/oracle/testdata/string_build_join.a", true, false},
	{"go/tests/oracle/testdata/string_build_repeat.a", true, false},
	{"go/tests/oracle/testdata/string_build_cached_reads.a", true, false},
	{"go/tests/oracle/testdata/string_build_boundaries.a", true, false},
	{"go/tests/oracle/testdata/string_build_calls.a", true, false},
	{"go/tests/oracle/testdata/numbers.a", true, false},
	{"go/tests/oracle/testdata/bitwise_sweep.a", true, false},
	{"go/tests/oracle/testdata/loops.a", true, false},
	{"go/tests/oracle/testdata/booleans.a", true, false},
	{"go/tests/oracle/testdata/shadowing.a", true, false},
	{"go/tests/oracle/testdata/functions.a", true, false},
	{"go/tests/oracle/testdata/effects.a", true, false},
	{"go/tests/oracle/testdata/dead_zone.a", true, false},
	{"go/tests/oracle/testdata/objects.a", true, false},
	{"go/tests/oracle/testdata/modules/main.a", true, false},
	{"go/tests/oracle/testdata/panic.a", true, false},
	{"go/tests/oracle/testdata/maps_and_text.a", true, false},
	{"go/tests/oracle/testdata/lone_surrogates.a", true, false},
	{"go/tests/oracle/testdata/sorting.a", true, false},
	{"go/tests/oracle/testdata/classes.a", true, false},
	{"go/tests/oracle/testdata/closures.a", true, false},
	// A local console is the program's, and lowering it as the prelude's would print what the program
	// never asked to print.
	{"go/tests/oracle/testdata/local_console.a", true, false},
	{"go/tests/oracle/testdata/indexing.a", true, false},
	{"go/tests/oracle/testdata/writes.a", true, false},
	{"go/tests/oracle/testdata/writes_past_end.a", true, true},
	{"go/tests/oracle/testdata/casts.ts", true, false},
	{"go/tests/oracle/testdata/cast_fails.ts", true, true},
	{"go/tests/oracle/testdata/updates.a", true, false},
	{"go/tests/oracle/testdata/read_order.a", true, false},
	{"go/tests/oracle/testdata/string_index.a", true, false},
	{"go/tests/oracle/testdata/visits.a", true, false},
	{"go/tests/oracle/testdata/searches.a", true, false},
	{"go/tests/oracle/testdata/spreads.a", true, false},
	{"go/tests/oracle/testdata/maybe_numbers.a", true, false},
	{"go/tests/oracle/testdata/defaults.a", true, false},
	{"go/tests/oracle/testdata/search_halves.a", true, false},
	{"go/tests/oracle/testdata/runtime_last_index_of.a", true, false},
	{"go/tests/oracle/testdata/lint_runtime_release_chain.a", true, false},
	{"go/tests/oracle/testdata/lint_runtime_release_shared.a", true, false},
	{"go/tests/oracle/testdata/lint_runtime_search_boundaries.a", true, false},
	{"go/tests/oracle/testdata/lint_runtime_search_calls.a", true, false},
	{"go/tests/oracle/testdata/lint_runtime_equal_headers.a", true, false},
	{"go/tests/oracle/testdata/strings_more.a", true, false},
	{"go/tests/oracle/testdata/number_parsing.a", true, false},
	{"go/tests/oracle/testdata/library_math_number_math.a", true, false},
	{"go/tests/oracle/testdata/library_math_number_convert.a", true, false},
	{"go/tests/oracle/testdata/library_math_number_prototype.a", true, false},
	// Every Math function ported from V8, printed in full, so a last bit that differs from Node shows.
	{"go/tests/oracle/testdata/navigation.a", true, false},
	{"go/tests/oracle/testdata/number_formats.a", true, false},
	{"go/tests/oracle/testdata/precision_range.a", true, false},
	{"go/tests/oracle/testdata/radixes.a", true, false},
	{"go/tests/oracle/testdata/radix_range.a", true, false},
	{"go/tests/oracle/testdata/optional_numbers.a", true, false},
	{"go/tests/oracle/testdata/map_iteration.a", true, false},
	{"go/tests/oracle/testdata/sorts.a", true, false},
	{"go/tests/oracle/testdata/sort_releases.a", true, false},
	{"go/tests/oracle/testdata/timsort.a", true, false},
	{"go/tests/oracle/testdata/unused_parameters.a", true, false},
	{"go/tests/oracle/testdata/map_shrinks.a", true, true},
	{"go/tests/oracle/testdata/find_shrinks.a", true, true},
	{"go/tests/oracle/testdata/find_index_shrinks.a", true, true},
	{"go/tests/oracle/testdata/self_assignments.a", true, false},
	{"go/tests/oracle/testdata/method_closures.a", true, false},
	{"go/tests/oracle/testdata/splice_empty.a", true, false},
	// A narrowing outlives a call that assigns the variable again: what was narrowed away is checked.
	{"go/tests/oracle/testdata/narrowed_reads.a", true, false},
	{"go/tests/oracle/testdata/narrowed_writes.a", true, false},
	{"go/tests/oracle/testdata/narrowed_methods.a", true, false},
	{"go/tests/oracle/testdata/narrowed_fields.a", true, false},
	{"go/tests/oracle/testdata/narrowed_numbers.a", true, true},
	{"go/tests/oracle/testdata/narrowed_compared.a", true, false},
	// The same sorts at the top level, where only the globals' release at exit lets the leak check see.
	{"go/tests/oracle/testdata/sort_top_level.a", true, false},
	{"go/tests/oracle/testdata/splices.a", true, false},
	{"go/tests/oracle/testdata/fills.a", true, false},
	{"go/tests/oracle/testdata/fill_length.a", true, false},
	{"go/tests/oracle/testdata/array_from.a", true, false},
	{"go/tests/oracle/testdata/array_from_length.a", true, false},
	{"go/tests/oracle/testdata/array_from_undefined.a", true, false},
	{"go/tests/oracle/testdata/weak_parent.a", true, false},
	{"go/tests/oracle/testdata/doubly_linked.a", true, false},
	// The cycle finder's relaxation for fresh writes: a parser pushing fresh children into the node it
	// parses, and every other kind of write it proves (fresh_test.go holds the probes it refuses).
	{"go/tests/oracle/testdata/fresh_parser.a", true, false},
	{"go/tests/oracle/testdata/fresh_writes.a", true, false},
	// The holder proof across calls: a helper's push judged where it's called.
	{"go/tests/oracle/testdata/fresh_calls.a", true, false},
	{"go/tests/oracle/testdata/weak_narrowed.a", true, false},
	{"go/tests/oracle/testdata/exceptions.a", true, false},
	{"go/tests/oracle/testdata/exceptions_uncaught.a", true, false},
	{"go/tests/oracle/testdata/exceptions_empty.a", true, false},
	{"go/tests/oracle/testdata/closures_throw.a", true, false},
	{"go/tests/oracle/testdata/closures_throw_uncaught.a", true, false},
	{"go/tests/oracle/testdata/finally_leaves.a", true, false},
	{"go/tests/oracle/testdata/reuse_foreach_global.a", true, false},
	{"go/tests/oracle/testdata/param_assigned_in_try.a", true, false},
	{"go/tests/oracle/testdata/named_function_values.a", true, false},
	{"go/tests/oracle/testdata/void_discards_value.a", true, false},
	{"go/tests/oracle/testdata/void_discards_canonical.a", true, false},
	{"go/tests/oracle/testdata/panic_in_try.a", true, false},
	{"go/tests/oracle/testdata/panic_never_caught_catch.a", true, false},
	{"go/tests/oracle/testdata/panic_never_caught_finally.a", true, false},
	{"go/tests/oracle/testdata/panic_never_caught_catch_finally.a", true, false},
	{"go/tests/oracle/testdata/panic_never_caught_finally_return.a", true, false},
	{"go/tests/oracle/testdata/invariance_readonly.a", true, false},
	{"go/tests/oracle/testdata/tuples_kept.a", true, false},
	{"go/tests/oracle/testdata/undefined_keys.a", true, false},
	{"go/tests/oracle/testdata/undefined_strings.a", true, false},
	{"go/tests/oracle/testdata/maybe_booleans.a", true, false},
	{"go/tests/oracle/testdata/maybe_boolean_panic.a", true, false},
	{"go/tests/oracle/testdata/unions.a", true, false},
	{"go/tests/oracle/testdata/maybe_number_slots.a", true, false},
	{"go/tests/oracle/testdata/case_mapping.a", true, false},
	{"go/tests/oracle/testdata/undefined_elements.a", true, false},
	{"go/tests/oracle/testdata/map_zero_keys.a", true, false},
	{"go/tests/oracle/testdata/string_limits.a", true, false},
	{"go/tests/oracle/testdata/string_too_long.a", true, false},
	{"go/tests/oracle/testdata/pad_too_long.a", true, false},
	{"go/tests/oracle/testdata/stack_overflow.a", true, false},
	{"go/tests/oracle/testdata/adversarial_order.a", true, false},
	{"go/tests/oracle/testdata/adversarial_exits.a", true, false},
	{"go/tests/oracle/testdata/adversarial_iteration.a", true, false},
	{"go/tests/oracle/testdata/number_edges.a", true, false},
	{"go/tests/oracle/testdata/long_chain.a", true, false},
	{"go/tests/oracle/testdata/write_after_shrink.a", true, true},
	{"go/tests/oracle/testdata/normalize.a", true, false},
	{"go/tests/oracle/testdata/normalize_form.a", true, false},
	{"go/tests/oracle/testdata/string_positions.a", true, false},
	{"go/tests/oracle/testdata/long_literals.a", true, false},
	{"go/tests/oracle/testdata/class_layouts.a", true, false},
	{"go/tests/oracle/testdata/field_access_paths.a", true, false},
	{"go/tests/oracle/testdata/nbody_field_values.a", true, false},
	{"go/tests/oracle/testdata/nbody_slot_kinds.a", true, false},
	{"go/tests/oracle/testdata/nbody_runtime_fields.a", true, false},
	{"go/tests/oracle/testdata/nbody_narrowed_receiver.a", true, false},
	{"go/tests/oracle/testdata/nbody_base_writes.a", true, false},
	{"go/tests/oracle/testdata/nbody_collection_fields.a", true, false},
	{"go/tests/oracle/testdata/nbody_write_read_order.a", true, false},
	{"go/tests/oracle/testdata/nbody_static_collision.a", true, false},
	{"go/tests/oracle/testdata/nbody_optional_references.a", true, false},
	{"go/tests/oracle/testdata/nbody_spread_fields.a", true, false},
	{"go/tests/oracle/testdata/field_write_paths.a", true, false},
	{"go/tests/oracle/testdata/inherited_static_field_read.a", true, false},
	{"go/tests/oracle/testdata/ascii_scan.a", true, false},
	{"go/tests/oracle/testdata/size_class_churn.a", true, false},
	// Borrowed parameters: a reassigned one has to stay owned, and so does a closure's, which map hands
	// an element it may overwrite. Each breaks under ASan if it's borrowed.
	{"go/tests/oracle/testdata/borrow_reassigned.a", true, false},
	// A narrowed read (ir.Defined) of a global, a field and a captured variable, lent to a call whose
	// later argument writes the place it was read from (integration's reading of aa17d3c).
	{"go/tests/oracle/testdata/borrow_defined_lent.a", true, false},
	{"go/tests/oracle/testdata/borrow_defined_lent_field.a", true, false},
	{"go/tests/oracle/testdata/writes_in_try.a", true, false},
	{"go/tests/oracle/testdata/class_as_interface.a", true, false},
	{"go/tests/oracle/testdata/optional_class_method.a", true, false},
	{"go/tests/oracle/testdata/set_undefined.a", true, false},
	{"go/tests/oracle/testdata/borrow_map_overwrite.a", true, false},
	// A spread is read before its fields' values, as JavaScript reads it.
	{"go/tests/oracle/testdata/spread_snapshot.a", true, false},
	// Reuse in place: taken only where nothing can tell, and where something could, never.
	{"go/tests/oracle/testdata/reuse.a", true, false},
	// Reuse for arrays: a map in place, a spread appended to, a splice with nothing to return.
	{"go/tests/oracle/testdata/reuse_arrays.a", true, false},
	// Reviewer R's probes of integration 5, each a way reuse in place was once seen: a borrowed
	// parameter moved on, a global moved out while another argument reads it, and a value a Weak
	// reaches taken over, during the spread and after it.
	{"go/tests/oracle/testdata/reuse_forward.a", true, false},
	{"go/tests/oracle/testdata/reuse_global_sibling.a", true, false},
	{"go/tests/oracle/testdata/reuse_weak_during_spread.a", true, false},
	{"go/tests/oracle/testdata/reuse_weak_after_reuse.a", true, false},
	// Regions: a statement's fresh values let go of together, and every way one could escape kept off it.
	{"go/tests/oracle/testdata/regions.a", true, false},
	{"go/tests/oracle/testdata/region_end.a", true, false},
	{"go/tests/oracle/testdata/regions_big.a", true, false},
	{"go/tests/oracle/testdata/regions_escapes.a", true, false},
	{"go/tests/oracle/testdata/regions_paths.a", true, false},
	{"go/tests/oracle/testdata/regions_spread_fresh.a", true, false},
	{"go/tests/oracle/testdata/map_union_value_string_false.a", true, false},
	{"go/tests/oracle/testdata/map_union_value_string_number.a", true, false},
	{"go/tests/oracle/testdata/map_union_value_source_file.a", true, false},
	{"go/tests/oracle/testdata/map_union_value_resolved_project.a", true, false},
	{"go/tests/oracle/testdata/map_union_value_filesystem_entries.a", true, false},
	{"go/tests/oracle/testdata/map_union_value_host_file_info.a", true, false},
	{"go/tests/oracle/testdata/map_union_value_visit_result.a", true, false},
	{"go/tests/oracle/testdata/map_union_value_paths.a", true, false},
	{"go/tests/oracle/testdata/map_union_value_contextual_array.a", true, false},
	// Reviewer R's round 8: a throw out of a statement with a region ends the region on its way out.
	{"go/tests/oracle/testdata/regions_throw.a", true, false},
	// A constructor whose object a closure captures, kept in a global (integration's reading of
	// fa49e43): the object outlives its statement, so no region.
	{"go/tests/oracle/testdata/regions_constructor_capture.a", true, false},
	// A variable borrowed from an array, beside every way the array could lose the element while it lives.
	{"go/tests/oracle/testdata/borrow_element.a", true, false},
	{"go/tests/oracle/testdata/borrow_loop.a", true, false},
	{"go/tests/oracle/testdata/borrow_loop_calls.a", true, false},
	{"go/tests/oracle/testdata/borrow_global_call.a", true, false},
	{"go/tests/oracle/testdata/borrow_element_throw.a", true, false},
	{"go/tests/oracle/testdata/borrow_element_virtual_store.a", true, false},
	// A variable borrowed from an array, then the array moved into a consumed parameter of a
	// function that only reads it, through a virtual call and through super (integration's reading
	// of aa17d3c): the array is never moved while something borrows from it.
	{"go/tests/oracle/testdata/borrow_element_virtual_move.a", true, false},
	{"go/tests/oracle/testdata/borrow_element_super_move.a", true, false},
	// Reviewer R's round 7: a throw between a move or an in-place spread and a catch that reads what
	// was moved or spread.
	{"go/tests/oracle/testdata/move_throw.a", true, false},
	// An assignment that throws never gives its variable a value, so the statement before it can't
	// take that variable's old value while a catch, a finally or the code after a swallowing catch
	// reads it; and a field or element write whose value throws.
	{"go/tests/oracle/testdata/throw_keeps_old_value.a", true, false},
	{"go/tests/oracle/testdata/throw_keeps_old_value_variants.a", true, false},
	{"go/tests/oracle/testdata/throw_in_writes.a", true, false},
	{"go/tests/oracle/testdata/throw_global_move.a", true, false},
	// Reviewer R's round 8b: a spread of a value that may be undefined is {} with the literal's fields.
	{"go/tests/oracle/testdata/spread_undefined.a", true, false},
	// A read lent without a count, beside a call that reassigns what was read.
	{"go/tests/oracle/testdata/lent_reads.a", true, false},
	// Output beyond native's stdout buffer, and the points where it must be flushed (adamic.c).
	{"go/tests/oracle/testdata/large_output.a", true, false},
	{"go/tests/oracle/testdata/output_then_panic.a", true, false},
	{"go/tests/oracle/testdata/interleaved.a", true, false},
	// sin, cos and tan where reducing by pi / 2 cancels the most bits, as no sweep input does.
	{"go/tests/oracle/testdata/trig_reduction.a", true, false},
	{"go/tests/oracle/testdata/sets.a", true, false},
	{"go/tests/oracle/testdata/set_maybe_numbers.a", true, false},
	{"go/tests/oracle/testdata/library_map_set.a", true, false},
	{"go/tests/oracle/testdata/library_map_set_keys.a", true, false},
	{"go/tests/oracle/testdata/library_map_set_iterators.a", true, false},
	{"go/tests/oracle/testdata/library_map_set_construct.a", true, false},
	{"go/tests/oracle/testdata/library_map_set_group_by.a", true, false},
	{"go/tests/oracle/testdata/weak_set.a", true, false},
	{"go/tests/oracle/testdata/weak_set_regions.a", true, false},
	{"go/tests/oracle/testdata/record_scalar_dynamic_reads.a", true, false},
	{"go/tests/oracle/testdata/maybe_collections.a", true, false},
	{"go/tests/oracle/testdata/weak_map.a", true, false},
	{"go/tests/oracle/testdata/weak_map_regions.a", true, false},
	// Tail calls keep their frames, so recursion runs out of stack as on Node (native.go).
	{"go/tests/oracle/testdata/stack_tail_call.a", true, false},
	{"go/tests/oracle/testdata/stack_forever.a", true, false},
	{"go/tests/oracle/testdata/optional_strings.a", true, false},
	{"go/tests/oracle/testdata/concat_too_long.a", true, false},
	{"go/tests/oracle/testdata/replace_all_large.a", true, false},
	// A file read or written after console.log: what was printed is out first. output_test.go also runs
	// these with both streams on one pipe and stdin answered after the prompt; killed_after_output.a
	// is only there, since it runs until a signal stops it.
	{"go/tests/oracle/testdata/write_stdout_order.a", true, false},
	{"go/tests/oracle/testdata/write_stderr_order.a", true, false},
	{"go/tests/oracle/testdata/prompt_then_read.a", true, false},
	{"go/tests/oracle/testdata/collections.a", true, false},
	{"go/tests/oracle/testdata/gaps.a", true, false},
	// A run of marks longer than any the normalize sweep has, for canonical ordering.
	{"go/tests/oracle/testdata/normalize_long_marks.a", true, false},
	{"go/tests/oracle/testdata/normalize_coverage_quick.a", true, false},
	{"go/tests/oracle/testdata/normalize_coverage_repeat.a", true, false},
	{"go/tests/oracle/testdata/normalize_coverage_stream.a", true, false},
	{"go/tests/oracle/testdata/normalize_coverage_long.a", true, false},
	{"go/tests/oracle/testdata/normalize_coverage_cache.a", true, false},
	{"go/tests/oracle/testdata/normalize_coverage_limit.a", true, false},
	// String() of the powers of two where the closest digits of the shortest length aren't the ones that
	// read back (reviewer R, from the first night's number.c).
	{"go/tests/oracle/testdata/power_of_two_string.a", true, false},
	// Signatures before bodies: calls to functions and methods declared later, mutual recursion, and
	// declared functions as values.
	{"go/tests/oracle/testdata/declared_later.a", true, false},
	// return panic('why'), in functions of each kind of result and in an arrow, where it doesn't run
	// and where it does.
	{"go/tests/oracle/testdata/return_panic.a", true, false},
	{"go/tests/oracle/testdata/return_panic_fires.a", true, false},
	// String.fromCharCode over ToUint16's edges, and String.fromCodePoint, surrogates joined into pairs
	// as JavaScript joins them, and its RangeError.
	{"go/tests/oracle/testdata/from_codes.a", true, false},
	{"go/tests/oracle/testdata/from_code_point_fails.a", true, false},
	// &, |, ^, ~, <<, >> and >>>, swept over every pair of 36 edge values against Node.
	{"go/tests/oracle/testdata/bitwise.a", true, false},
	// Tuples as values: returned, passed, held, destructured and read by index.
	{"go/tests/oracle/testdata/tuple_values.a", true, false},
	// Generic functions per instantiation, undefined where a reference goes, ?.length, and spread
	// arguments.
	{"go/tests/oracle/testdata/generic_functions.a", true, false},
	{"go/tests/oracle/testdata/generic_method_return.a", true, false},
	{"go/tests/oracle/testdata/generic_values.a", true, false},
	{"go/tests/oracle/testdata/undefined_references.a", true, false},
	{"go/tests/oracle/testdata/spread_calls.a", true, false},
	// A string's UTF-8 read in place, and past its end.
	{"go/tests/oracle/testdata/utf8_view.a", true, false},
	{"go/tests/oracle/testdata/utf8_view_fails.a", true, false},
	// indexOf and includes from a position.
	{"go/tests/oracle/testdata/search_from.a", true, false},
	{"go/tests/oracle/testdata/shared_slices.a", true, false},
	{"go/tests/oracle/testdata/string_append.a", true, false},
	{"go/tests/oracle/testdata/shared_slice_append.a", true, false},
	{"go/tests/oracle/testdata/search_from_sweep.a", true, false},
	// Numbers as text around the integer fast path: every power of two and of ten, their neighbors
	// and negatives, -0, and the safe range's edges.
	{"go/tests/oracle/testdata/integer_format.a", true, false},
	// Reuse meeting exceptions, narrowing and lending (integration 7): a throw after a move, a narrowed
	// field emptied in place, and a lent global moved under its borrower.
	{"go/tests/oracle/testdata/reuse_throw.a", true, false},
	{"go/tests/oracle/testdata/reuse_narrowed.a", true, false},
	{"go/tests/oracle/testdata/reuse_lent_global.a", true, false},
	{"go/tests/oracle/testdata/long_field_name.a", true, false},
	{"go/tests/oracle/testdata/aside_throw.a", true, false},
	{"go/tests/oracle/testdata/reuse_comparator_spread.a", true, false},
	{"go/tests/oracle/testdata/reuse_handover_throw.a", true, false},
	{"go/tests/oracle/testdata/reuse_move_before_ready.a", true, false},
	{"go/tests/oracle/testdata/normalize_long.a", true, false},
	{"go/tests/oracle/testdata/pad_infinity.a", true, false},
	{"go/tests/oracle/testdata/repeat_huge.a", true, false},
	{"go/tests/oracle/testdata/reduce_undefined_initial.a", true, false},
	{"go/tests/oracle/testdata/coverage_plain_view.a", true, false},
	{"go/tests/oracle/testdata/coverage_regexp_call.a", false, false},
	{"go/tests/oracle/testdata/coverage_regexp_literal.a", false, false},
	{"go/tests/oracle/testdata/coverage_regexp_new.a", false, false},
	{"go/tests/oracle/testdata/coverage_view_array.a", false, false},
	{"go/tests/oracle/testdata/coverage_view_boolean.a", false, false},
	{"go/tests/oracle/testdata/coverage_view_closure.a", false, false},
	{"go/tests/oracle/testdata/coverage_view_number.a", false, false},
	{"go/tests/oracle/testdata/coverage_view_string.a", false, false},
	{"go/tests/oracle/testdata/memory_examples/list.a", true, false},
	{"go/tests/oracle/testdata/memory_examples/tree.a", true, false},
	{"go/tests/oracle/testdata/memory_examples/closures.a", true, false},
	{"go/tests/oracle/testdata/memory_examples/regions.a", true, false},
	{"go/tests/oracle/testdata/memory_examples/strings.a", true, false},
	{"go/tests/oracle/testdata/uncaught_names.a", true, false},
	{"go/tests/oracle/testdata/uncaught_names_empty.a", true, false},
	{"go/tests/oracle/testdata/coverage_uncaught_custom_empty.a", true, false},
	{"go/tests/oracle/testdata/coverage_uncaught_custom_message.a", true, false},
	{"go/tests/oracle/testdata/coverage_uncaught_default_empty.a", true, false},
	{"go/tests/oracle/testdata/coverage_uncaught_empty_changed.a", true, false},
	{"go/tests/oracle/testdata/coverage_uncaught_no_argument.a", true, false},
	// A method called on a spread's source inside the literal runs code with the source as this
	// (integration's reading of aa17d3c): the source is not only read there, so it isn't reused.
	{"go/tests/oracle/testdata/reuse_spread_method.a", true, false},
	{"go/tests/oracle/testdata/reuse_spread_method_alias.a", true, false},
	// Assignments inside a try (integration 9): a parameter assigned there, a counter assigned there,
	// and a counted loop inside one.
	{"go/tests/oracle/testdata/try_assignments.a", true, false},
	{"go/tests/oracle/testdata/library_string_conversion.a", true, false},
	{"go/tests/oracle/testdata/library_string_prototype.a", true, false},
	{"go/tests/oracle/testdata/library_string_indices.a", true, false},
	{"go/tests/oracle/testdata/library_string_raw.a", true, false},
	{"go/tests/oracle/testdata/library_string_existing.a", true, false},
	// Map and Set visits, SameValueZero keys, ES2025 set arguments, groupBy collisions, and next() after done.
	{"go/tests/oracle/testdata/library_map_set_visit.a", true, false},
	{"go/tests/oracle/testdata/library_map_set_setops.a", true, false},
	{"go/tests/oracle/testdata/library_map_set_zeros.a", true, false},
	{"go/tests/oracle/testdata/library_map_set_groupby_keys.a", true, false},
	{"go/tests/oracle/testdata/library_map_set_next.a", true, false},
	// Object.prototype.hasOwnProperty is on every object's type and not in its shape.
	{"go/tests/oracle/testdata/has_own.a", true, false},
	{"go/tests/oracle/testdata/regexp.a", true, false},
	{"go/tests/oracle/testdata/sweeps/regexp_methods.a", true, false},
	{"go/tests/oracle/testdata/regexp_matchall_nonglobal.a", true, false},
	{"go/tests/oracle/testdata/regexp_replaceall_nonglobal.a", true, false},
	{"go/tests/oracle/testdata/regexp_null_narrowed.a", true, false},
	{"go/tests/oracle/testdata/regexp_replace.a", true, false},
	{"go/tests/oracle/testdata/regexp_split.a", true, false},
	{"go/tests/oracle/testdata/regexp_exec.a", true, false},
	{"go/tests/oracle/testdata/regexp_match.a", true, false},
	{"go/tests/oracle/testdata/regexp_search.a", true, false},
	{"go/tests/oracle/testdata/regexp_unicode.a", true, false},
	{"go/tests/oracle/testdata/regexp_split_pair_pattern.a", true, false},
	// A write through a checked view is checked and boxed under its receiver's key, as its read is
	// (#a3y38ng): into a union slot it reads back, and into a slot whose type can't take it it stops.
	{"go/tests/oracle/testdata/view_write_union_value.ts", true, false},
	{"go/tests/oracle/testdata/view_write_union_declared.ts", true, false},
	{"go/tests/oracle/testdata/view_write_union_boolean.ts", true, false},
	{"go/tests/oracle/testdata/view_write_union_slot.ts", true, true},
	{"go/tests/oracle/testdata/view_write_misfit.ts", true, true},
	// A class keyed by Symbol.iterator beside in on an unknown and a read of it, whose member walks pass over a
	// name that spells no text (#ppgk12h).
	{"go/tests/oracle/testdata/computed_member_names_iterable.ts", true, false},
}

// run is one execution's observable behavior: what the oracle compares.
type run struct {
	stdout   []byte
	stderr   []byte
	exitCode int
}

func execute(test *testing.T, name string, arguments ...string) run {
	test.Helper()
	return executeWith(test, nil, name, arguments...)
}

// executeWith runs a command with environment added to the test's own; a later value for the same
// name wins, so a sanitizer setting here can't be overridden by one inherited from the shell.
func executeWith(test *testing.T, environment []string, name string, arguments ...string) run {
	test.Helper()
	boundedContext, command := bounded(test, name, arguments...)
	if environment != nil {
		command.Env = append(os.Environ(), environment...)
	}
	stdout, stderr, captureError := child_guard.Capture(boundedContext, command)
	var exitError *exec.ExitError
	if captureError != nil && !errors.As(captureError, &exitError) {
		test.Fatalf("running %s: %v", name, captureError)
	}
	result := run{stdout: stdout, stderr: stderr, exitCode: command.ProcessState.ExitCode()}
	rememberRun(test, result)
	return result
}

// bounded is a command that can't outlive its test: it runs in a process group of its own, with no
// time limit of its own, and when the test ends, or test_deadline's teardown comes before go test's
// alarm, the whole group is killed. A fixture that loops, or a child left with nowhere to write, is
// stopped instead of orphaned, and the runner's budget for the unit bounds the wait. A bare name runs
// the program toolchain.Path finds, so the node a run answers with is the one the result cache's
// identity asked for its version; one Path can't find fails as it starts, with Path's error. It
// returns the teardown's context with the command, so a caller that keeps the output runs it with
// child_guard.Capture under the same context, and the output is read to its end rather than cut off
// a fixed time after the exit.
func bounded(test *testing.T, name string, arguments ...string) (context.Context, *exec.Cmd) {
	test.Helper()
	teardownContext := test_deadline.Context(test)
	path, pathError := toolchain.Path(name)
	if pathError != nil {
		path = name
	}
	command := exec.CommandContext(teardownContext, path, arguments...)
	if pathError != nil {
		command.Err = pathError
	}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		return syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
	}
	return teardownContext, command
}

// onNode runs a program's source on Node: the oracle.
func onNode(test *testing.T, path string) run {
	test.Helper()
	return cachedNode(test, path, func() run {
		return executeWith(
			test,
			jsonTypesEnvironment(test, path),
			"node",
			"--disable-warning=ExperimentalWarning",
			filepath.Join(repository, "go", "tests", "oracle", "node", "node.mjs"),
			path,
		)
	})
}

// onJavaScriptBackend runs a lowered program through the JavaScript backend, on Node.
func onJavaScriptBackend(test *testing.T, program *ir.Program) run {
	test.Helper()
	path := filepath.Join(test.TempDir(), "program.mjs")
	if writeError := os.WriteFile(path, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return onNode(test, path)
}

// lowered checks and lowers a program, or returns stage 0's refusal.
func lowered(test *testing.T, path string) (*ir.Program, error) {
	test.Helper()
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	absolute, absolutePathError := filepath.Abs(path)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, file := range program.Files() {
		rememberImports(absolute, file.Text(), program)
	}
	return lower.Lower(context.Background(), program)
}

// natively builds a lowered program under the sanitizers and runs it. It returns the binary too, so
// the leak check on Linux can run the same one again.
//
// On Linux, ASan carries LeakSanitizer and runs it at exit by default. This run is the comparison, and
// a program that panics exits 70 holding what it held, which isn't a leak, so leak detection is off
// here and the leak check is a run of its own. macOS's ASan has no leak detection to turn off.
// released builds a lowered program as a user's build is made, without sanitizers, and runs it.
func released(test *testing.T, program *ir.Program) run {
	if os.Getenv("ADAMIC_GATE_UNCACHED") == "1" {
		identity(test).cache.misses[nativeResults].Add(1)
		return releasedUncached(test, program)
	}
	return cachedNative(test, program, true).Run.run()
}
func natively(test *testing.T, program *ir.Program) (run, string) {
	if os.Getenv("ADAMIC_GATE_UNCACHED") == "1" {
		identity(test).cache.misses[nativeResults].Add(1)
		return nativelyUncached(test, program)
	}
	return cachedNative(test, program, false).Run.run(), ""
}
func leaks(test *testing.T, program *ir.Program, sanitized string) string {
	if os.Getenv("ADAMIC_GATE_UNCACHED") == "1" {
		identity(test).cache.misses[nativeResults].Add(1)
		return leaksUncached(test, program, sanitized)
	}
	return string(cachedNative(test, program, false).LeakReport)
}

func releasedUncached(test *testing.T, program *ir.Program) run {
	test.Helper()
	binary := filepath.Join(test.TempDir(), "release")
	if buildError := native.Build(native.C(program), binary, native_runtime.Options{}); buildError != nil {
		test.Fatal(buildError)
	}
	return execute(test, binary)
}

func nativelyUncached(test *testing.T, program *ir.Program) (run, string) {
	test.Helper()
	binary := filepath.Join(test.TempDir(), "program")
	if buildError := native.Build(
		native.C(program),
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	var environment []string
	if runtime.GOOS == "linux" {
		environment = []string{"ASAN_OPTIONS=detect_leaks=0"}
	}
	return executeWith(test, environment, binary), binary
}

// leaks returns a report of everything a finished program never let go of, or "" when it let go of
// everything. No garbage collector means every reference the compiler hands out has to come back;
// this is where a missing release shows. Only programs Node finishes with exit 0 are asked.
//
// macOS has the counted build, and leaks --atExit run on it; Linux has LeakSanitizer, part of ASan
// there, run on the sanitized binary the comparison already built.
func leaksUncached(test *testing.T, program *ir.Program, sanitized string) string {
	test.Helper()
	return leakChecked(test, native.C(program), sanitized)
}

func leakChecked(test *testing.T, code string, sanitized string) string {
	test.Helper()
	report, checkError := leak_check.Check(leak_check.Program{
		C: code, Sanitized: sanitized, Counted: filepath.Join(test.TempDir(), "counted"),
		Execute: func(environment []string, name string, arguments ...string) leak_check.Run {
			result := executeWith(test, environment, name, arguments...)
			return leak_check.Run{Stdout: result.stdout, Stderr: result.stderr, ExitCode: result.exitCode}
		},
	})
	if checkError != nil {
		test.Fatal(checkError)
	}
	return report
}

// leakRun is an oracle observation as the shared leak check reads it.
func leakRun(result run) leak_check.Run {
	return leak_check.Run{Stdout: result.stdout, Stderr: result.stderr, ExitCode: result.exitCode}
}

// javaScriptNumber is a positive number as JavaScript's String writes it: Infinity, digits with an
// optional fraction, and an optional exponent with its sign (1e+300, 1.5e-7).
const javaScriptNumber = `(?:Infinity|[0-9]+(?:\.[0-9]+)?(?:e[+-][0-9]+)?)`

// timeoutWarningLine is one of the three first lines Node's Timeout writes for a delay it makes 1 ms,
// whole: NaN, a negative number or one past 2^31 - 1, the number as JavaScript's String writes it.
// Each process prints its own id there, Node's and native's (timers_impl.h) and the sanitized and
// release builds' alike, so that id is the one thing two runs can't agree on. Only its digits are
// made a token, and only in a line that is exactly one of the three: the rest of the line, and the
// "Timeout duration was set to 1." and hint lines after it, are compared byte for byte. A general
// "(node:<digits>) ...Warning" pattern would let any warning through, a misspelled one among them.
// Adamic's ruling on #995spev (Nov 7, option (b)), under Language's condition that nothing but the
// pid token is normalized (#zhgmbwz).
var timeoutWarningLine = regexp.MustCompile(
	`(?m)^(\(node:)[0-9]+(\) (?:TimeoutNaNWarning: NaN is not a number|TimeoutNegativeWarning: -` +
		javaScriptNumber +
		` is a negative number|TimeoutOverflowWarning: ` +
		javaScriptNumber +
		` does not fit into a 32-bit signed integer)\.)$`,
)

// stderrCompared is stderr as disagreement compares it: each timeout warning line's process id made
// one token.
func stderrCompared(stderr []byte) []byte {
	return timeoutWarningLine.ReplaceAll(stderr, []byte("${1}pid${2}"))
}

// disagreement says how two runs differ, or "" when they don't. A run that met a first-link trap is never an
// agreement, whatever the other did: a program lowered in trap mode is measurement (lower's
// Options.FirstLinkTraps), and two that trap alike would otherwise agree. This is no whole seal: many of the
// oracle's tests compare a run's exit and stdout themselves, never through here (graph_regions_test.go,
// heap_quiet_test.go and function_rulings_main_test.go among them), and only TestFirstLinkTrapsOptionHasOneDoor
// keeps trap mode out of the lowering they run.
func disagreement(oracle run, native run) string {
	switch {
	case bytes.Contains(oracle.stderr, []byte("adamic: first-link trap:")) ||
		bytes.Contains(native.stderr, []byte("adamic: first-link trap:")):
		return "a run met a first-link trap, which is never a pass"
	case oracle.exitCode != native.exitCode:
		return "exit codes differ"
	case !bytes.Equal(oracle.stdout, native.stdout):
		return "stdout differs"
	case !bytes.Equal(stderrCompared(oracle.stderr), stderrCompared(native.stderr)):
		return "stderr differs"
	}
	return ""
}

// TestNativeAgreesWithNode is a family (families_test.go): TestNativeAgreesWithNode_000 and on each run the fixtures
// their shard owns, each as a subtest named by its path.
func runNativeAgreesShard(test *testing.T, shard int) {
	test.Helper()
	_, probing := familyProbe("TestNativeAgreesWithNode")
	for _, index := range familyCases(test, "TestNativeAgreesWithNode", shard, fixturePaths()) {
		fixture := fixtures[index]
		test.Run(fixture.path, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, fixture.path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if refusedAdamicNonNullFixture(fixture.path) {
				assertAdamicNonNullRefusal(test, loweredError)
				return
			}
			if runtimeBoundaryViewFixture(fixture.path) {
				assertRuntimeBoundaryViewRefusal(test, loweredError)
				return
			}
			if assertAsyncWitnessRefusal(test, fixture.path, path, loweredError) {
				return
			}
			if !fixture.lowers && promiseIntoVoidFixture(fixture.path) {
				assertPromiseIntoVoidRefusal(test, loweredError)
				return
			}
			if !fixture.lowers {
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) {
					test.Fatalf("want stage 0 to refuse with where and what, got %v", loweredError)
				}
				test.Logf("not yet: %v", notYet)
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			if probing {
				// TestFamiliesCatchAPlantedCase's mutant: TestTheOracleCatchesOneByte's byte, after lowering.
				program.Strings[0] += "!"
			}
			oracle, backend := onNode(test, path), onJavaScriptBackend(test, program)
			// A program that panicked stopped where it stood, as Node's does, so what it held then
			// isn't a leak; every program that finishes must have let go of everything.
			native, leaked, comparable := nativelyCheckingLeaks(test, program, !fixture.checked && oracle.exitCode == 0)
			if leaked != "" {
				test.Errorf("leaks:\n%s", leaked)
			}
			if !comparable {
				return
			}
			// The build a user gets (clang -O2, no sanitizers, heap values from the size-class
			// allocator rather than malloc) must say exactly what the sanitized one did.
			if released := released(test, program); disagreement(native, released) != "" {
				test.Errorf(
					"the release build: %s\nsanitized: exit %d, stdout %q, stderr %q\nrelease:   exit %d, stdout %q, stderr %q",
					disagreement(native, released),
					native.exitCode,
					native.stdout,
					native.stderr,
					released.exitCode,
					released.stdout,
					released.stderr,
				)
			}
			if fixture.checked {
				// The check fires, so the source on Node goes on where Adamic stops: hold native to the
				// backend that carries the same check, and make sure the check really did fire.
				if difference := backendDisagreement(fixture.path, backend, native); difference != "" {
					test.Errorf(
						"%s\nbackend: exit %d, stdout %q, stderr %q\nnative:  exit %d, stdout %q, stderr %q",
						difference,
						backend.exitCode,
						backend.stdout,
						backend.stderr,
						native.exitCode,
						native.stdout,
						native.stderr,
					)
				}
				if native.exitCode != 70 || oracle.exitCode == 70 {
					test.Errorf(
						"want the inserted check to fire natively (exit 70) where the source on Node runs on: native %d, Node %d",
						native.exitCode,
						oracle.exitCode,
					)
				}
				return
			}
			// A ruled fixture that pins Node's side holds each side to its own pinned outcome
			// (testdata/backend_divergences.json); any other is held to the source byte for byte.
			if difference := sourceDisagreement(fixture.path, oracle, native, false); difference != "" {
				test.Errorf(
					"%s\nnode:   exit %d, stdout %q, stderr %q\nnative: exit %d, stdout %q, stderr %q",
					difference,
					oracle.exitCode,
					oracle.stdout,
					oracle.stderr,
					native.exitCode,
					native.stdout,
					native.stderr,
				)
			}
			// The JavaScript backend runs the same IR the native one compiled, with nothing of C, so
			// where it differs from the source the fault is in lowering.
			if difference := sourceDisagreement(fixture.path, oracle, backend, true); difference != "" {
				test.Errorf(
					"JavaScript backend: %s\nnode:    exit %d, stdout %q, stderr %q\nbackend: exit %d, stdout %q, stderr %q",
					difference,
					oracle.exitCode,
					oracle.stdout,
					oracle.stderr,
					backend.exitCode,
					backend.stdout,
					backend.stderr,
				)
			}
		})
	}
}

// nativelyCheckingLeaks is natively, and leaks when checkLeaks is set, in one run where it can be. On Linux, uncached,
// a program run with LeakSanitizer on behaves as it does with it off when it leaks nothing (the same stdout, stderr
// and exit), so the comparison run serves the leak check too, instead of a second run of the same binary: the heaviest
// fixtures spent half their time in that second run (normalize_coverage_long.a, 9.5 s of 20 alone on one core). When
// it does leak, LeakSanitizer ends the program with exit 1 and its report, and the program's buffered stdout is lost,
// so that run isn't comparable and the leak is the failure; the report keeps whatever the program wrote to stderr.
func nativelyCheckingLeaks(
	test *testing.T,
	program *ir.Program,
	checkLeaks bool,
) (result run, leaked string, comparable bool) {
	test.Helper()
	if !checkLeaks || runtime.GOOS != "linux" || os.Getenv("ADAMIC_GATE_UNCACHED") != "1" {
		result, sanitized := natively(test, program)
		if checkLeaks {
			leaked = leaks(test, program, sanitized)
		}
		return result, leaked, true
	}
	// The two observations natively and leaks would each count, made by one run.
	identity(test).cache.misses[nativeResults].Add(2)
	binary := filepath.Join(test.TempDir(), "program")
	if buildError := native.Build(
		native.C(program),
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	result = executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=1"}, binary)
	if bytes.Contains(result.stderr, []byte("ERROR: LeakSanitizer")) {
		return result, fmt.Sprintf(
			"LeakSanitizer ended the run, so its output wasn't compared: exit %d\n%s",
			result.exitCode,
			result.stderr,
		), false
	}
	return result, "", true
}

// The oracle has to be able to fail. One byte added to the dedication's string, after lowering, must
// read as a disagreement.
func TestTheOracleCatchesOneByte(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "dedication", "dedication.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	program.Strings[0] += "!"
	native, _ := natively(test, program)
	if difference := disagreement(onNode(test, path), native); difference != "stdout differs" {
		test.Errorf("got %q, want the mutant caught as \"stdout differs\"", difference)
	}
}
