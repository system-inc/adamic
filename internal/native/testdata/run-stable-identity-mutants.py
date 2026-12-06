"""Bounded identity mutants, using Go overlays without editing production sources.
Source the cloud toolchain environment, then run this file. Logs stay under /tmp.
Each product's identity check is also held by its own empty-cache mutation.
"""
from pathlib import Path
import json
import os
import subprocess
import tempfile

root = Path(__file__).resolve().parents[3]
mutants = [
 ("import-equals-route", "../lower/lowering_source_identity.go", "specifier = reference.AsExternalModuleReference().Expression", "specifier = nil", "TestStableImportEqualsRefusal", "./internal/lower"),
 ("module-basename-collapse", "../lower/lowering_source_identity.go", "return lowering.sourceModules[module]", "return filepath.Base(filename)", "TestStableCFromDifferentCheckoutsAndWorkingDirectories"),
 ("module-entry-directory", "../lower/lowering_source_identity.go", "return lowering.sourceModules[module]", 'relative, _ := filepath.Rel(filepath.Dir(lowering.program.FileName(lowering.program.Files()[0])), filename); return filepath.ToSlash(relative)', "TestStableCFromDifferentCheckoutsAndWorkingDirectories"),
 ("checked-predicate-semantic-key", "emitter_names.go", 'key += nativeEmitter.semanticKey(reflect.ValueOf(function.Body), visiting)', 'if !strings.Contains(function.Name, "_predicate_check") { key += nativeEmitter.semanticKey(reflect.ValueOf(function.Body), visiting) }', "TestStableSameNamedCheckedPredicates"),
 ("heap-witness-reader", "../../stage1/cohere/lint/compiler_stage1_combined_sanitizer_witness_test.go", "adamic_function_[A-Za-z0-9_]*bitwiseOperator_[a-f0-9]{32}", "adamic_function_[0-9]+_bitwiseOperator", "TestStableCompilerAgreementHeapWitnessReader", "./stage1/cohere/lint"),
 ("calling-class", "../lower/lowering_source_identity.go", "lowering.classType != nil && lowering.declaredInCurrentClass(node)", "lowering.classType != nil", "TestStableGenericCallbackIgnoresCallingClass"),
 ("function-ordinal", "emitter_names.go", 'stableName(\n\t\t"adamic_function",\n\t\tnativeEmitter.sourceReadable(index),\n\t\tnativeEmitter.functionKey(index, map[int]bool{}),\n\t)', 'fmt.Sprintf("adamic_function_%d", index)', "TestStableUnitsSurviveMiddleDeclaration"),
 ("module", "emitter_names.go", 'strconv.Quote(source.Module)', 'strconv.Quote("")', "TestSourceNamesDoNotMove"),
 ("specialization", "emitter_names.go", 'strconv.Quote(source.Specialization)', 'strconv.Quote("")', "TestGenericSpecializationsHaveSourceIdentity"),
 ("role", "emitter_names.go", 'strconv.Quote(source.Role)', 'strconv.Quote("")', "TestGeneratedRolesDoNotCollide"),
 ("shape-ordinal", "emitter_objects.go", 'stableName("adamic_shape", "layout", key)', 'fmt.Sprintf("adamic_shape_%d", len(nativeEmitter.shapes))', "TestStableShapeIdentity"),
 ("literal", "emitter_names.go", 'stableName("adamic_string", "literal", value)', 'stableName("adamic_string", "literal", "")', "TestStableLiteralIdentity"),
 ("class-ordinal", "emitter_names.go", 'stableName(\n\t\t"adamic_class",\n\t\tnativeEmitter.program.Classes[index-1].Name,\n\t\tnativeEmitter.classKey(index, map[int]bool{}),\n\t)', 'fmt.Sprintf("adamic_class_%d", index)', "TestStableClassIdentity"),
 ("regexp-ordinal", "emitter_regexp.go", 'stableName("adamic_regex", "bytecode", fmt.Sprintf("%q/%q", program.Pattern, program.Flags))', 'stableName("adamic_regex", "bytecode", fmt.Sprintf("%q/%q/%d", program.Pattern, program.Flags, index))', "TestRegexpSymbolsDoNotMove"),
 ("temporary-reset", "emitter.go", 'nativeEmitter.temporaries = 0', '// mutant: keep the preceding body counter', "TestStableCacheOwnersAndCounters"),
 ("cache-reset", "emitter.go", 'nativeEmitter.caches = 0', '// mutant: keep the preceding cache counter', "TestStableCacheOwnersAndCounters"),
 ("cache-owner", "emitter_objects.go", 'owner = nativeEmitter.functionName(nativeEmitter.functionIndex)', 'owner = "main"', "TestStableCacheOwnersAndCounters"),
 ("helper-ordinal", "emitter_names.go", 'key := function.Name + fmt.Sprint(function.Closure, function.Returns)', 'key := function.Name + fmt.Sprint(function.Closure, function.Returns, index)', "TestMethodAdaptersShareStableDefinition"),
 ("regexp-literal-rewrite", "emitter_regexp.go", 'return out.String()', 'return strings.ReplaceAll(source, old, name)', "TestRegexpSymbolsDoNotMove"),
 ("lossy-escaping", "emitter_names.go", 'hex.EncodeToString(digest[:16])', 'hex.EncodeToString(digest[:0])', "TestStableIdentifierBoundsAndEscaping"),
 ("schema-ordinal", "emitter_names.go", 'name := stableName(prefix, "data", key)', 'name := nativeEmitter.temporary()', "TestStableSchemaIdentity"),
 ("accessor-ordinal", "emitter_names.go", 'return "#accessor:" + nativeEmitter.functionName(function)', 'return "#accessor:" + fmt.Sprint(function)', "TestSourceNamesDoNotMove"),
 ("async-product", "../lower/lowering_functions.go", 'function.Source = lowering.functionSource(declaration)', 'function.Source = lowering.functionSource(declaration); if function.Async { function.Source = ir.SourceIdentity{} }', "TestProduct_StableIdentityAsyncMethods"),
 ("record-product", "../lower/lowering_locals.go", 'lowering.result.Locals[local].Source = lowering.sourceIdentity(node)', 'lowering.result.Locals[local].Source = lowering.sourceIdentity(node); if lowering.result.Locals[local].Name == "alias" { lowering.result.Locals[local].Source = ir.SourceIdentity{} }', "TestProduct_StableIdentityEntriesRecordAlias"),

 ("comparator-counter", "emitter_names.go", 'name := stableName(prefix, "data", key)', 'name := stableName(prefix, "data", key + fmt.Sprint(nativeEmitter.temporaries))', "TestStableClosureComparatorIdentity"),
 ("wasi-reader", "wasm_test.go", 'adamic_function_[A-Za-z0-9_]*handleRequest_[a-f0-9]{32}', 'adamic_function_[0-9]+_handleRequest', "TestStableRequestHandlerIdentity"),
 ("region-facts", "emitter.go", 'nativeEmitter.regionValues = map[string]bool{}', '// mutant: retain previous-body region facts', "TestStableCacheOwnersAndCounters"),

 ("local-ordinal", "emitter_names.go", 'key := owner + "/" + local.Name + "/" + strconv.Itoa(occurrence)', 'key := owner + "/" + local.Name + "/" + strconv.Itoa(occurrence) + "/" + strconv.Itoa(index)', "TestSourceNamesDoNotMove"),
 ("global-ordinal", "emitter_names.go", 'key = sourceKey(local.Source) + "/" + local.Name', 'key = strconv.Itoa(index)', "TestSourceNamesDoNotMove"),
 # Synchronous mains use outlined initializers; hold their shipping module reset.
 ("module-counter", "emitter_outline.go", 'if module, ok := starts[index]; ok {\n\t\t\tnativeEmitter.resetCounters()', 'if module, ok := starts[index]; ok {', "TestSourceNamesDoNotMove"),

 ("declaration-ancestry", "emitter_names.go", 'fmt.Sprintf("%q", source.Declaration)', 'fmt.Sprintf("%q", []string{})', "TestStableDeclarationAncestry"),
 ("async-helper-ordinal", "emitter_async_ordinary.go", 'identity := stableName("fn", nativeEmitter.sourceReadable(index), nativeEmitter.functionKey(index, map[int]bool{}))', 'identity := fmt.Sprint(index)', "TestStableUnitsSurviveMiddleDeclaration"),
 ("decoder-counter", "emitter_library_json_decode.go", 'fmt.Sprintf("%#v", schema)', 'fmt.Sprintf("%#v/%d", schema, nativeEmitter.temporaries)', "TestStableDecoderAndCallableDescriptors"),
 ("callable-counter", "emitter_view_unions_callable_producers.go", 'fmt.Sprintf("%v/%d/%q/%v", parameters, result, name, members)', 'fmt.Sprintf("%v/%d/%q/%v/%d", parameters, result, name, members, nativeEmitter.temporaries)', "TestStableDecoderAndCallableDescriptors"),
]
# These controls hold emitted definitions, independently of translation-unit layout.
mutants += [
 ("predicate-wrapper-ordinal", "../lower/lowering_predicates_checked.go", 'fmt.Sprintf("%s_predicate_check", name)', 'fmt.Sprintf("%s_predicate_check_%d", name, wrapper)', "TestStablePredicateHelperUnits"),
]
# unit-filename-ordinal moves with the deferred unit-layout change: filenames are
# deliberately ordinal sixteen-function groups in this naming-only batch.
selected = os.environ.get("ADAMIC_IDENTITY_MUTANTS", "")
if selected:
 mutants = [m for m in mutants if m[0] in selected.split(",")]
directory = Path(tempfile.mkdtemp(prefix="stable-identity-mutants-"))
for mutant in mutants:
 name, relative, old, new, test = mutant[:5]
 package = mutant[5] if len(mutant) > 5 else "./internal/native"
 source = (root / "internal/native" / relative).resolve()
 original = source.read_text()
 assert original.count(old) == 1, (name, "stale mutation")
 changed = directory / (name + ".go")
 changed.write_text(original.replace(old, new))
 overlay = directory / (name + ".json")
 overlay.write_text(json.dumps({"Replace": {str(source): str(changed)}}))
 log = directory / (name + ".log")
 env = dict(os.environ, GOMAXPROCS="4", GOCACHEPROG="", ADAMIC_GOCACHE_OFF="1")
 if name.endswith("-product"):
  env["ADAMIC_BUILD_CACHE_DIR"] = str(directory / (name + "-cache"))
 with log.open("w") as output:
  result = subprocess.run(["go", "test", "-p", "1", "-overlay", str(overlay), package, "-run", "^"+test+"$", "-count=1", "-v", "-timeout", "55s"], cwd=root, env=env, stdout=output, stderr=subprocess.STDOUT, timeout=58)
 text = log.read_text()
 assert result.returncode == 1 and "--- FAIL: "+test in text and "[build failed]" not in text and "clang failed" not in text, (name, text)
 print(f"{name}: caught by {test}; {log}", flush=True)
print(f"{len(mutants)} identity mutants caught; production source unchanged")
