#!/usr/bin/env python3
"""Run independent lowering mutants, restoring every source before continuing."""
import os
from pathlib import Path
import subprocess
import sys

root = Path(__file__).resolve().parents[4]
logs = Path("/tmp/statements-small-mutants")
logs.mkdir(exist_ok=True)
mutants = [
    ("prefix-write", "go/compiler/lower/lowering_postfix_value.go", "lowering.result.Functions[index].Body = append(body, ir.Return{Value: value})", "lowering.result.Functions[index].Body = []ir.Statement{ir.Return{Value: value}}; _ = body", "TestNativeAgreesWithNode/go/tests/oracle/testdata/statements_small_prefix", "stdout"),
    ("prefix-result", "go/compiler/lower/lowering_postfix_value.go", "lowering.result.Functions[index].Body = append(body, ir.Return{Value: value})", "lowering.result.Functions[index].Body = append(body, ir.Return{Value: ir.Binary{Operator: ir.Subtract, Left: value, Right: ir.NumberConstant{Value: 1}}})", "TestNativeAgreesWithNode/go/tests/oracle/testdata/statements_small_prefix", "stdout"),
]
mutants.extend([
    ("nonnull-check", "go/compiler/lower/lowering_assignments.go", "current, nonNullValueError := lowering.nonNullValue(assertion, current)", "current, nonNullValueError := lowering.nonNullValue(assertion, current); current = ir.NumberConstant{Value: 0}", "TestStatementsSmallTypeScriptIncrement/missing", "exit codes differ"),
    ("nonnull-write", "go/compiler/lower/lowering_assignments.go", "Value:  fit(updated, of),\n\t\t\t\tClass:  lowering.classOf(target),", "Value:  fit(updated.Left, of),\n\t\t\t\tClass:  lowering.classOf(target),", "TestStatementsSmallTypeScriptIncrement/nonnull", "stdout differs"),
    ("nonnull-receiver", "go/compiler/lower/lowering_assignments.go", "ir.Declare{Local: held, Value: object},", "ir.Evaluate{Value: object}, ir.Declare{Local: held, Value: object},", "TestStatementsSmallTypeScriptIncrement/nonnull", "stdout differs"),
    ("throw-identity", "go/compiler/lower/lowering_exceptions.go", "return []ir.Statement{ir.Throw{Value: value}}, nil", 'return []ir.Statement{ir.Throw{Value: ir.MakeError{Message: ir.Property{Object: value, Name: "message", Of: ir.String}}}}, nil', "TestNativeAgreesWithNode/go/tests/oracle/testdata/statements_small_throw", "stdout"),
    ("error-provenance", "go/compiler/lower/lowering_exceptions.go", "&&\n\t\tmadeError(thrown)", "&&\n\t\ttrue", "TestStatementsSmallRulings/structural_error", "stdout differs"),
    ("parameter-order", "go/compiler/lower/lowering_functions.go", "(defaultIndex == len(defaults) || patterns[patternIndex].incoming < defaults[defaultIndex].incoming)", "true", "TestNativeAgreesWithNode/go/tests/oracle/testdata/statements_small_parameters", "stdout"),
    ("template-object", "go/compiler/lower/lowering_expression.go", 'return nil, lowering.notYet(\n\t\t\t\t\tspan,\n\t\t\t\t\t"a template interpolating an object, an array, a map, a function or undefined",\n\t\t\t\t)', 'value = ir.StringConstant{Index: lowering.constant("[object Object]")}', "TestStatementsSmallRulings/template", "want preserved stop"),
    ("nonnull-refusal", "go/compiler/lower/refusals.go", 'ast.KindNonNullExpression: {\n\t\t"the non-null assertion !",\n\t\t"write ?? panic(\'why it can\'t be missing\'), or narrow and handle the missing case",\n\t},', '', "TestStatementsSmallRulings/nonnull", "want preserved stop"),
    ("initializing-capture", "go/compiler/lower/lowering_locals.go", 'l.unlowerable = l.notYet(name, "a function value that captures the variable its own initializer declares")', '_ = name', "TestStatementsSmallRulings/capture", "want preserved stop"),
])
if len(sys.argv) > 1:
    mutants = [mutant for mutant in mutants if mutant[0] in sys.argv[1:]]
for name, relative, original, replacement, pattern, catcher in mutants:
    path = root / relative
    clean = path.read_text()
    assert clean.count(original) == 1, name
    try:
        path.write_text(clean.replace(original, replacement))
        with (logs / (name + ".log")).open("w") as log:
            result = subprocess.run(["go", "test", "./go/tests/oracle", "-run", pattern, "-count=1", "-timeout", "10m"], cwd=root, env=dict(os.environ, ADAMIC_GATE_UNCACHED="1"), stdout=log, stderr=subprocess.STDOUT)
        output = (logs / (name + ".log")).read_text()
        assert result.returncode != 0 and catcher in output and "FAIL" in output, name + ": intended assertion did not catch it"
        print(name + ": caught by " + catcher)
    finally:
        path.write_text(clean)
