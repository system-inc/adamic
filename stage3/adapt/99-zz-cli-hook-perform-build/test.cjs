"use strict";

const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const path = require("node:path");
const ts = require("typescript");

assert.equal(ts.version, "6.0.3");
assert.equal(process.argv.length, 3, "usage: node test.cjs <tree>");
const tree = path.resolve(process.argv[2]);
const base = "refs/stage3/99-zz-cli-hook-perform-build";
const relative = "src/compiler/executeCommandLine.ts";
const git = (...args) => execFileSync("git", ["-C", tree, ...args], { encoding: "utf8" });
const from = side => git("show", `${base}-${side}:${relative}`);
const normalize = text => text.replaceAll("\r\n", "\n");
const text = node => normalize(node.getText());

function parse(input) {
    const source = ts.createSourceFile(relative, input, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    const owner = source.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === "performBuild");
    return {
        source,
        statements: owner.body.statements.find(node =>
            ts.isIfStatement(node) && text(node.expression) === "buildOptions.watch").thenStatement.statements,
    };
}

function descendants(root, predicate) {
    const matches = [];
    function visit(node) {
        if (predicate(node)) matches.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return matches;
}

function variable(statements, name) {
    const candidates = statements.filter(node => ts.isVariableStatement(node) &&
        node.declarationList.declarations.length === 1 &&
        node.declarationList.declarations[0].name.getText() === name);
    assert.equal(candidates.length, 1, name);
    return candidates[0];
}

function initializer(statement) {
    return statement.declarationList.declarations[0].initializer;
}

const before = parse(from("before"));
const after = parse(from("after"));
const oldHost = variable(before.statements, "buildHost");
const newHost = variable(after.statements, "buildHost");
const oldBuilder = variable(before.statements, "builder");
const newBuilder = after.statements.find(node => ts.isExpressionStatement(node) &&
    ts.isBinaryExpression(node.expression) && node.expression.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
    text(node.expression.left) === "builder");
const oldWrite = before.statements[before.statements.indexOf(oldBuilder) - 1];
const oldArrow = oldWrite.expression.right;
const newCall = initializer(newHost);
const newArrow = newCall.arguments[3];
const original = "onWatchStatusChange?.(d, newLine, options, errorCount);";
const stockWindow = [
    "buildHost.jsDocParsingMode = defaultJSDocParsingMode;",
    "const solutionPerformance = enableSolutionPerformance(sys, buildOptions);",
    "updateSolutionBuilderHost(sys, cb, buildHost, solutionPerformance);",
    'const buildHostView: { readonly onWatchStatusChange?: (typeof buildHost)["onWatchStatusChange"] } = buildHost;',
    "const onWatchStatusChange = buildHostView.onWatchStatusChange;",
    "let reportBuildStatistics = false;",
];
const revisedRead = "onWatchStatusChange = originalWatchStatus.onWatchStatusChange;";
const bindings = [
    "let onWatchStatusChange: ReturnType<typeof createWatchStatusReporter> | undefined;",
    "let reportBuildStatistics: boolean;",
    "let solutionPerformance: SolutionPerformance | undefined;",
    "let builder: SolutionBuilder<EmitAndSemanticDiagnosticsBuilderProgram>;",
];

let failures = 0;
function row(name, check) {
    try {
        check();
        console.log(`PASS ${name}`);
    } catch (error) {
        failures++;
        console.error(`FAIL ${name}\n${error.message}`);
    }
}

row("wrapper is the constructor reporter and the post-construction write is gone", () => {
    assert(ts.isCallExpression(newCall) && ts.isArrowFunction(newArrow));
    assert.equal(text(newCall.expression), "createDefaultSolutionBuilderWithWatchHost");
    assert.equal(newCall.arguments.length, 4);
    assert.deepEqual(newCall.arguments.slice(0, 3).map(text), ["sys", "reportDiagnostic", "reportSolutionBuilderStatus"]);
    assert(ts.isBinaryExpression(oldWrite.expression) && ts.isArrowFunction(oldArrow));
    assert.equal(text(oldWrite.expression.left), "buildHost.onWatchStatusChange");
    assert.equal(descendants(after.source, node => ts.isBinaryExpression(node) &&
        node.operatorToken.kind === ts.SyntaxKind.EqualsToken && text(node.left) === "buildHost.onWatchStatusChange").length, 0);
});

row("original reporter created once and read once at the stock point", () => {
    const start = after.statements.indexOf(newHost);
    const status = after.statements[start - 2];
    const holder = after.statements[start - 1];
    assert.equal(text(status), "const reportSolutionBuilderStatus = createBuilderStatusReporter(sys, shouldBePretty(sys, buildOptions));");
    assert.equal(text(holder), `const originalWatchStatus: { readonly onWatchStatusChange?: ReturnType<typeof createWatchStatusReporter>; } = {
            onWatchStatusChange: createWatchStatusReporter(sys, buildOptions),
        };`);
    const reads = descendants(after.source, node => ts.isPropertyAccessExpression(node) &&
        text(node) === "originalWatchStatus.onWatchStatusChange");
    assert.equal(reads.length, 1, "saved reporter read count");
    assert.equal(text(after.statements[start + 4]), revisedRead);
    assert.equal(reads[0], after.statements[start + 4].expression.right);
    assert.equal(descendants(after.source, node => ts.isIdentifier(node) && node.text === "originalWatchStatus").length, 2);
});

row("stock-first unbound call and statistics body are preserved", () => {
    assert.equal(text(oldArrow.body.statements[0]), original);
    const withoutIndent = node => text(node).replace(/^ +/gm, "");
    assert.deepEqual(newArrow.body.statements.map(withoutIndent), oldArrow.body.statements.map(withoutIndent));
    assert.deepEqual(newArrow.parameters.map(text), oldArrow.parameters.map(text));
});

row("both callback bodies have zero this reads", () => {
    for (const arrow of [oldArrow, newArrow]) {
        assert.equal(descendants(arrow.body, node => node.kind === ts.SyntaxKind.ThisKeyword).length, 0);
    }
});

row("every statement in the stock and revised construction windows is pinned", () => {
    assert.deepEqual(before.statements.slice(before.statements.indexOf(oldHost) + 1, before.statements.indexOf(oldWrite)).map(text), stockWindow);
    const start = after.statements.indexOf(newHost);
    assert.deepEqual(after.statements.slice(start - 6, start - 2).map(text), bindings);
    assert.deepEqual(after.statements.slice(start + 1, after.statements.indexOf(newBuilder)).map(text), [
        stockWindow[0],
        "solutionPerformance = enableSolutionPerformance(sys, buildOptions);",
        stockWindow[2],
        revisedRead,
        "reportBuildStatistics = false;",
    ]);
    assert.equal(text(newBuilder.expression.right), text(initializer(oldBuilder)));
});

row("file bytes outside the hook block and every other source file are identical", () => {
    assert.equal(git("diff", "--name-only", base + "-before", base + "-after"), relative + "\n");
    const firstNew = after.statements[after.statements.indexOf(newHost) - 6];
    assert.equal(after.source.text.slice(0, firstNew.getStart()), before.source.text.slice(0, oldHost.getStart()));
    assert.equal(after.source.text.slice(newBuilder.end), before.source.text.slice(oldBuilder.end));
});

row("public source declarations and checked-in typescript.d.ts are byte-identical", () => {
    for (const file of ["src/compiler/tsbuildPublic.ts", "src/compiler/watchPublic.ts", "tests/baselines/reference/api/typescript.d.ts"]) {
        assert.equal(git("rev-parse", `${base}-before:${file}`), git("rev-parse", `${base}-after:${file}`), file);
    }
    const exports = source => source.statements.filter(node =>
        ts.isExportDeclaration(node) || ts.isExportAssignment(node) ||
        node.modifiers?.some(modifier => modifier.kind === ts.SyntaxKind.ExportKeyword)).map(node => node.getFullText());
    assert.deepEqual(exports(after.source), exports(before.source));
});

process.exitCode = failures ? 1 : 0;
