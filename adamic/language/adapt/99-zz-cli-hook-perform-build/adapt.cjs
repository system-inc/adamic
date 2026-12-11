'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const relative = 'src/compiler/executeCommandLine.ts';
const host = `const buildHost = createDefaultSolutionBuilderWithWatchHost(
            sys,
            reportDiagnostic,
            createBuilderStatusReporter(sys, shouldBePretty(sys, buildOptions)),
            createWatchStatusReporter(sys, buildOptions),
        );`;
const window = [
    'buildHost.jsDocParsingMode = defaultJSDocParsingMode;',
    'const solutionPerformance = enableSolutionPerformance(sys, buildOptions);',
    'updateSolutionBuilderHost(sys, cb, buildHost, solutionPerformance);',
    'const buildHostView: { readonly onWatchStatusChange?: (typeof buildHost)["onWatchStatusChange"] } = buildHost;',
    'const onWatchStatusChange = buildHostView.onWatchStatusChange;',
    'let reportBuildStatistics = false;',
];
const originalCall = 'onWatchStatusChange?.(d, newLine, options, errorCount);';
const statistics = `if (
                reportBuildStatistics && (
                    d.code === Diagnostics.Found_0_errors_Watching_for_file_changes.code ||
                    d.code === Diagnostics.Found_1_error_Watching_for_file_changes.code
                )
            ) {
                reportSolutionBuilderTimes(builder, solutionPerformance);
            }`;
const arrow = (first, second) => `(d, newLine, options, errorCount) => {
            ${first}
            ${second}
        }`;
const write = `buildHost.onWatchStatusChange = ${arrow(originalCall, statistics)};`;
const read = 'onWatchStatusChange = originalWatchStatus.onWatchStatusChange;';
const ready = 'reportBuildStatistics = false;';
const builderCall = 'createSolutionBuilderWithWatch(buildHost, projects, buildOptions, watchOptions);';
const replacement = [
    'let onWatchStatusChange: ReturnType<typeof createWatchStatusReporter> | undefined;',
    'let reportBuildStatistics: boolean;',
    'let solutionPerformance: SolutionPerformance | undefined;',
    'let builder: SolutionBuilder<EmitAndSemanticDiagnosticsBuilderProgram>;',
    'const reportSolutionBuilderStatus = createBuilderStatusReporter(sys, shouldBePretty(sys, buildOptions));',
    `const originalWatchStatus: { readonly onWatchStatusChange?: ReturnType<typeof createWatchStatusReporter>; } = {
            onWatchStatusChange: createWatchStatusReporter(sys, buildOptions),
        };`,
    `const buildHost = createDefaultSolutionBuilderWithWatchHost(
            sys,
            reportDiagnostic,
            reportSolutionBuilderStatus,
            ${arrow(originalCall, statistics).replaceAll('\n', '\n    ')},
        );`,
    window[0],
    'solutionPerformance = enableSolutionPerformance(sys, buildOptions);',
    window[2],
    read,
    ready,
    `builder = ${builderCall}`,
].join('\n        ');

function adapt(tree) {
    const filename = path.join(tree, relative);
    const text = fs.readFileSync(filename, 'utf8');
    const source = ts.createSourceFile(filename, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    const owners = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'performBuild',
    );
    assert.equal(owners.length, 1, 'performBuild');
    const branches = owners[0].body.statements.filter(
        (node) => ts.isIfStatement(node) && node.expression.getText(source) === 'buildOptions.watch',
    );
    assert.equal(branches.length, 1, 'performBuild watch branch');
    assert(ts.isBlock(branches[0].thenStatement));
    const statements = branches[0].thenStatement.statements;
    const normalize = (value) => value.replaceAll('\r\n', '\n');
    const texts = statements.map((node) => normalize(node.getText(source)));
    const first = texts.indexOf(host);
    assert.equal(first, 1, 'watch host construction');
    const last = first + window.length + 2;
    assert.deepEqual(
        texts.slice(first, last + 1),
        [host, ...window, write, `const builder = ${builderCall}`],
        'construction, full window, write and builder call',
    );
    assert.equal(texts[last + 1], 'builder.build();');
    assert.deepEqual(
        statements.slice(first, last + 1).map((node) => node.kind),
        [
            ts.SyntaxKind.VariableStatement,
            ts.SyntaxKind.ExpressionStatement,
            ts.SyntaxKind.VariableStatement,
            ts.SyntaxKind.ExpressionStatement,
            ts.SyntaxKind.VariableStatement,
            ts.SyntaxKind.VariableStatement,
            ts.SyntaxKind.VariableStatement,
            ts.SyntaxKind.ExpressionStatement,
            ts.SyntaxKind.VariableStatement,
        ],
    );
    const assignment = statements[last - 1].expression;
    assert(ts.isBinaryExpression(assignment) && ts.isArrowFunction(assignment.right));
    function rejectThis(node) {
        assert.notEqual(node.kind, ts.SyntaxKind.ThisKeyword, 'watch status callback reads this');
        ts.forEachChild(node, rejectThis);
    }
    rejectThis(assignment.right.body);
    const start = statements[first].getStart(source);
    const end = statements[last].end;
    const newline = text.includes('\r\n') ? '\r\n' : '\n';
    const result = text.slice(0, start) + replacement.replaceAll('\n', newline) + text.slice(end);
    assert.equal(ts.createSourceFile(filename, result, ts.ScriptTarget.Latest, true).parseDiagnostics.length, 0);
    fs.writeFileSync(filename, result);
}
module.exports = { adapt };
if(require.main === module) {
    assert.equal(ts.version, '6.0.3');
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');
    adapt(process.argv[2]);
}
