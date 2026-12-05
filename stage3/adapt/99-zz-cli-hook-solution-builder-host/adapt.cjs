'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const pins = require('./pins.json');

assert.equal(ts.version, '6.0.3');
const cliFile = 'src/compiler/executeCommandLine.ts';
const hostFile = 'src/compiler/tsbuildPublic.ts';
const twins = ['createDefaultSolutionBuilderWithWatchHost', 'createDefaultSolutionBuilderHost'];
const watchClose = '            },\n        );\n        buildHost.jsDocParsingMode';
const syncArgument = '        createReportErrorSummary(sys, buildOptions),\n';
const nonWatchConstruction = '    const buildHost = createDefaultSolutionBuilderHost(';
const performance = 'const solutionPerformance = enableSolutionPerformance';
const hookWrite = `buildHost.afterProgramEmitAndDiagnostics = program => {
        reportStatistics(sys, program.getProgram(), solutionPerformance);
        cb(program);
    };`;
const hook = hookWrite.slice('buildHost.afterProgramEmitAndDiagnostics = '.length, -1);
const argument = (indent) =>
    hook
        .split('\n')
        .map((line, i) => indent + (i === 0 ? line : line.slice(4)))
        .join('\n') + ',\n';
const normalize = (text) => text.replaceAll('\r\n', '\n');

function replaceOnce(text, from, to) {
    assert.equal(text.split(from).length, 2, from);
    return text.replace(from, () => to);
}
function parse(file, text) {
    const parsed = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.deepEqual(parsed.parseDiagnostics, [], file);
    return parsed;
}
function declaration(source, name) {
    const matches = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === name && node.body,
    );
    assert.equal(matches.length, 1, name);
    return matches[0];
}
function replaceNodes(source, replacements) {
    let text = source.text;
    for(const [node, changed] of replacements.sort(([a], [b]) => b.getStart() - a.getStart())) {
        text =
            text.slice(0, node.getStart()) +
            changed.replaceAll('\n', source.text.includes('\r\n') ? '\r\n' : '\n') +
            text.slice(node.end);
    }
    parse(source.fileName, text);
    return text;
}
function edit(cliText, hostText) {
    const cli = parse(cliFile, cliText);
    const api = parse(hostFile, hostText);
    const build = declaration(cli, 'performBuild');
    const update = declaration(cli, 'updateSolutionBuilderHost');
    const buildText = normalize(build.getText());
    const updateText = normalize(update.getText());
    assert.equal(buildText, pins.performBuild);
    assert.equal(updateText, pins.updateSolutionBuilderHost);
    assert.equal(normalize(declaration(cli, 'updateCreateProgram').getText()), pins.updateCreateProgram);
    let changed = replaceOnce(
        buildText,
        watchClose,
        '            },\n' + argument('            ') + '        );\n        buildHost.jsDocParsingMode',
    );
    changed = replaceOnce(
        changed,
        nonWatchConstruction,
        '    let solutionPerformance: SolutionPerformance | undefined;\n' + nonWatchConstruction,
    );
    changed = replaceOnce(changed, syncArgument, syncArgument + argument('        '));
    changed = replaceOnce(changed, performance, 'solutionPerformance = enableSolutionPerformance');
    const updater = replaceOnce(updateText, '\n    ' + hookWrite, '');
    const revisedCli = replaceNodes(cli, [
        [build, changed],
        [update, updater],
    ]);
    const hosts = twins.map((name) => {
        const node = declaration(api, name);
        const text = normalize(node.getText());
        assert.equal(text, pins[name]);
        assert(
            ts.getJSDocTags(node).some((tag) => tag.tagName.text === 'internal'),
            name,
        );
        const returned = node.body.statements.at(-1);
        assert(ts.isReturnStatement(returned) && ts.isObjectLiteralExpression(returned.expression));
        const literal = normalize(returned.getText());
        const lastEntry = normalize(returned.expression.properties.at(-1).getText());
        const tail = '        ' + lastEntry + ',\n    };';
        const entries =
            'jsDocParsingMode: JSDocParsingMode.ParseForTypeErrors,\n            afterProgramEmitAndDiagnostics,';
        const extended = replaceOnce(
            literal,
            tail,
            '        ' + lastEntry + ',\n        ' + entries.replace('\n            ', '\n        ') + '\n    };',
        );
        const revisedReturn =
            'if (afterProgramEmitAndDiagnostics !== undefined) {\n        ' +
            extended.replaceAll('\n', '\n    ') +
            '\n    }\n    ' +
            literal;
        const parameter = normalize(node.parameters.at(-1).getText()) + ',\n';
        return [
            node,
            replaceOnce(
                replaceOnce(text, literal, revisedReturn),
                parameter,
                parameter +
                    '    afterProgramEmitAndDiagnostics?: (program: EmitAndSemanticDiagnosticsBuilderProgram) => void,\n',
            ),
        ];
    });
    const hostImport = api.statements.find(ts.isImportDeclaration);
    assert.equal(normalize(hostImport.getText()), pins.hostImport);
    const revisedHosts = replaceNodes(api, [
        ...hosts,
        [hostImport, replaceOnce(pins.hostImport, '    identity,\n', '    identity,\n    JSDocParsingMode,\n')],
    ]);
    return [revisedCli, revisedHosts];
}

if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');
    const tree = process.argv[2];
    const files = [cliFile, hostFile].map((name) => path.join(tree, name));
    const output = edit(...files.map((file) => fs.readFileSync(file, 'utf8')));
    files.forEach((file, i) => fs.writeFileSync(file, output[i]));
}
module.exports = { edit };
