#!/usr/bin/env python3
"""Mutate real enumeration, keep complete logs, and restore each implementation."""
from pathlib import Path
import os
import subprocess
import sys

repository = Path(__file__).resolve().parents[4]
logs = Path("/tmp/entries-provenance-mutants")
logs.mkdir(exist_ok=True)
mutants = [
 ("javascript-drop-readiness", "go/compiler/javascript/emitter_entries_provenance.go", "adamicFieldReadiness.get(object)?.has(key) ? undefined : object[key]", "object[key]", 1, "^TestEntriesRuntimeReadiness$", "exit codes differ"),
 ("native-drop-readiness", "go/compiler/native_runtime/c/library_object.c", "adamic_object_initialized(object)[cache.index] ? adamic_dynamic_property(&object->heap, name) : NULL", "adamic_dynamic_property(&object->heap, name)", 1, "^TestEntriesRuntimeReadiness$", "exit codes differ"),
 ("lowering-unproven-as-proven", "go/compiler/lower/lowering_library_object.go", "call.Checked = !lowering.enumerationProven(written[0], element, 0)", "call.Checked = false", 1, "^TestEntriesProvenance$/entries_checked_misfit$", "exit codes differ"),
 ("native-drop-key", "go/compiler/native_runtime/c/library_object.c", "for (size_t at = 0; at < object->shape->count; at++)", "for (size_t at = 1; at < object->shape->count; at++)", 2, "^TestEntriesProvenance$/entries_(proven|checked_fit)$", "stdout differs"),
 ("javascript-drop-key", "go/compiler/javascript/emitter_entries_provenance.go", "Object.keys(object)", "Object.keys(object).slice(1)", 1, "^TestEntriesProvenance$/entries_checked_fit$", "stdout differs"),
 ("lowering-record-unproven-as-proven", "go/compiler/lower/lowering_library_object.go", "call.Checked = !lowering.enumerationProven(written[0], element, 0)", "call.Checked = false", 1, "^TestEntriesProvenance$/entries_record_misfit$", "exit codes differ"),
 ("native-drop-record-keys", "go/compiler/native_runtime/c/class_features.c", "if (adamic_record_is(object)) { return adamic_record_keys(object); }", "/* mutant: omit record enumeration */", 1, "^TestEntriesProvenance$/entries_record_alias$", "stdout differs"),
 ("lowering-drop-record-representation", "go/compiler/lower/readiness.go", "walk(program.Main, markRecord)", "/* mutant: omit record representation */", 1, "^TestEntriesProvenance$/entries_record_alias$", "exit codes differ"),
 ("lowering-drop-indexed-origin-boundary", "go/compiler/lower/lowering_entries_records.go", "if receiver == nil ||\n\t\t!lowering.entriesStringIndexed(receiver) ||\n\t\tlowering.entriesLiteralOrigin(receiver, 0) != nil {", "if receiver == nil || receiver != nil {", 1, "^TestEntriesRecordBoundaries$/closed_const_literal_origin$", "want explicit NotYet"),
 ("lowering-drop-indexed-read-boundary", "go/compiler/lower/lowering_property.go", "== nil &&\n\t\tlowering.entriesProgramHasRecords() {", "== nil &&\n\t\tfalse {", 1, "^TestEntriesRecordBoundaries$/indexed_record_field_read$", "want explicit NotYet"),
 ("lowering-drop-record-spread-boundary", "go/compiler/lower/object.go", "if literal.Spread != nil {", "if literal.Spread != nil && !literal.Record {", 1, "^TestEntriesRecordBoundaries$/spread_into_record_storage$", "want explicit NotYet"),
]
if len(sys.argv) > 1:
 mutants = [mutant for mutant in mutants if mutant[0] in sys.argv[1:]]
 if len(mutants) != len(sys.argv[1:]):
  raise SystemExit("unknown or duplicate mutant selection")
environment = dict(os.environ, ADAMIC_GATE_UNCACHED="1")
for name, relative, before, after, count, selection, catcher in mutants:
 path = repository / relative
 original = path.read_text()
 if original.count(before) < count:
  raise SystemExit(f"{name}: mutation site missing")
 try:
  path.write_text(original.replace(before, after, count))
  log = logs / (name + ".log")
  with log.open("w") as output:
   result = subprocess.run(["go", "test", "./go/compiler/lower" if selection.startswith("^TestEntriesRecordBoundaries") else "./go/tests/oracle", "-run", selection, "-count=1", "-v"], cwd=repository, env=environment, stdout=output, stderr=subprocess.STDOUT)
  evidence = log.read_text()
  if result.returncode == 0 or catcher not in evidence or "clang:" in evidence or "build failed" in evidence:
   raise SystemExit(f"{name}: not caught by {catcher}; see {log}")
  print(f"{name}: caught by {catcher}; {log}")
 finally:
  path.write_text(original)
