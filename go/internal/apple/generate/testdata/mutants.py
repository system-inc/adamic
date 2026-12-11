# Not parallel: edits implementation files and restores each in finally.
from pathlib import Path
import json
import subprocess

mutants = [
    ("declaration-kind-collision-hidden", "go/internal/apple/generate/generator.go",
     "old != nil && old.declaration.Kind != declaration.Kind {", "old != nil && old.declaration.Kind != declaration.Kind && false {", "TestDeclarationKindCollision"),
    ("consumed-parameter-borrowed", "go/internal/apple/generate/generator_emit.go",
     'if has(parameter, "NSConsumedAttr") || has(parameter, "CFConsumedAttr") {', 'if (has(parameter, "NSConsumedAttr") || has(parameter, "CFConsumedAttr")) && false {', "TestPatterns"),
    ("manual-release-bound", "go/internal/apple/generate/generator_emit.go",
     'if kind != naming.CFunction &&\n\t\t(node.Name == "retain" || node.Name == "release" || node.Name == "autorelease" || node.Name == "dealloc") {',
     'if kind != naming.CFunction && false &&\n\t\t(node.Name == "retain" || node.Name == "release" || node.Name == "autorelease" || node.Name == "dealloc") {', "TestPatterns"),
    ("consumed-receiver-borrowed", "go/internal/apple/generate/generator_emit.go",
     'if has(node, "NSConsumesSelfAttr") && !constructor {', 'if has(node, "NSConsumesSelfAttr") && !constructor && false {', "TestPatterns"),
    ("retained-c-string-ownership-lost", "go/internal/apple/generate/generator_emit.go",
     'if result.cType == "id" && has(node, "NSReturnsRetainedAttr") {', 'if result.cType == "id" && has(node, "NSReturnsRetainedAttr") && false {', "TestCompilerLowersGeneratedModules"),
    ("written-struct-canonicalization-dropped", "go/internal/apple/generate/generator_emit.go",
     'if native.tag == "rectangle" {', 'if native.tag == "rectangle" && false {', "TestWrittenTagTypeSpellings"),
    ("import-name-collision-accepted", "go/internal/apple/generate/generator_emit.go",
     "if generator.importError != nil {", "if generator.importError != nil && false {", "TestImportNameCollision"),
    ("optional-protocol-method-promised", "go/internal/apple/generate/generator.go",
     "return optional > required, nil", "return optional > required && false, nil", "TestPatterns"),
    ("implemented-type-unchecked", "go/internal/apple/generate/generator_protocol.go",
     'body := " return 0; "', 'body := " return 0; "\n\t\t\tif result == "BOOL" {\n\t\t\t\tresult = "long"\n\t\t\t}', "TestHeaderWitness"),
    ("folded-names-shared", "go/internal/apple/generate/generator_protocol.go",
     "if len(selectors[name]) > 1 {", "if len(selectors[name]) > 1 && false {", "TestPatterns"),
    ("leaf-ignores-descendants", "go/internal/apple/generate/generator_leaves.go",
     "references = append(references, own[descendant]...)", "_ = descendant", "TestPatterns"),
    ("leaf-ignores-mutators", "go/internal/apple/generate/generator_leaves.go",
     'reads := method.Instance &&\n\t\t\t\tcleanType(method.Result.Qual) != "void" &&\n\t\t\t\t!mutatorName(method.Name) &&\n\t\t\t\t!strings.HasPrefix(method.Name, "init")',
     'reads := method.Instance && !strings.HasPrefix(method.Name, "init")', "TestPatterns"),
    ("leaf-ignores-initializers", "go/internal/apple/generate/generator_leaves.go",
     ' &&\n\t\t\t\t!strings.HasPrefix(method.Name, "init")', '', "TestPatterns"),
    ("deprecation-ignored", "go/internal/apple/generate/generator.go",
     "deprecated = deprecated || generator.deprecatedIn(text, child.Begin.File)", "_ = generator.deprecatedIn", "TestPatterns"),
    ("handed-blocks-not-followed", "go/compiler/lower/cycle_finder.go",
     "\t\t\tfor _, handed := range finder.lowering.appleHanded {\n\t\t\t\tnodes = append(nodes, cycleNode{proven: handed})\n\t\t\t}\n", "", "TestDelegateRefusals"),
    ("one-parameter-nullability-dropped", "go/internal/apple/generate/generator_emit.go",
     "natives = append(natives, native)",
     'if node.Name == "takeText:" { native.tag = "string"; native.adamic = "string" }\n\t\tnatives = append(natives, native)', "TestPatterns"),
    ("options-emitted-as-enum", "go/internal/apple/generate/generator.go",
     'tag = "options"', 'tag = "enum"', "TestPatterns"),
    ("unavailable-method-kept", "go/internal/apple/generate/generator_emit.go",
     'if gone != "" {\n\t\treturn declaration, naming.Output{}, nil, nativeType{}, gone, nil',
     'if gone != "" && false {\n\t\treturn declaration, naming.Output{}, nil, nativeType{}, gone, nil', "TestPatterns"),
    ("file-delta-one-declaration-late", "go/internal/apple/generate/ast_stream.go",
     "return parsed, nil", "parsed.Location.File = stream.file\n\treturn parsed, nil", "TestDocumentOrderFileDelta"),
    ("nondeterministic-module-order", "go/internal/apple/generate/generator.go",
     "sort.Strings(keys)", "sort.Strings(append([]string{}, keys...))", "TestCanonicalModuleOrder"),
    ("global-prefix-dropped", "go/internal/apple/naming/globals.go",
     'return normalize(framework, true) + name', 'return name', "naming:TestGlobalNameBijection"),
    ("whole-ast-buffered", "go/internal/apple/generate/ast_stream.go",
     'stream := &astStream{decoder: json.NewDecoder(input)}',
     'data, readError := io.ReadAll(input); if readError != nil {return readError}; stream := &astStream{decoder: json.NewDecoder(bytes.NewReader(data))}', "TestStreamVisitsBeforeEof"),
]
results = []
for name, filename, old, new, test in mutants:
    path = Path(filename)
    original = path.read_bytes()
    source = original.decode()
    if source.count(old) != 1:
        raise RuntimeError((name, "mutation anchor count", source.count(old)))
    try:
        source = source.replace(old, new, 1)
        if name == "whole-ast-buffered":
            source = source.replace('import (', 'import (\n "bytes"', 1)
        path.write_text(source)
        package = "./go/internal/apple/generate"
        if test.startswith("naming:"):
            package = "./go/internal/apple/naming"
            test = test.split(":", 1)[1]
        log = Path("/tmp/apple-generator-mutant-" + name + ".log")
        with log.open("w") as output:
            result = subprocess.run(["go", "test", package, "-count=1", "-run", "^" + test + "$"], stdout=output, stderr=subprocess.STDOUT)
        failures = [line.strip() for line in log.read_text().splitlines() if "--- FAIL:" in line]
        if result.returncode == 0 or not failures:
            raise RuntimeError((name, "survived or failed to build", log.read_text()))
        results.append(dict(mutant=name, test=test, exit=result.returncode, failures=failures, log=str(log)))
        print(name, "caught by", test, "exit", result.returncode, flush=True)
    finally:
        path.write_bytes(original)
Path("/tmp/apple-generator-mutants.json").write_text(json.dumps(results, indent=2) + "\n")
