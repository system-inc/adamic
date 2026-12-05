'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { plan } = require('./adapt.cjs');
assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');

const tree = path.resolve(process.argv[2]);
const stem = 'refs/stage3/99-seats-yt4k145-nonempty-diagnostic-tuples';
const file = 'src/compiler/checker.ts';
function snapshot(suffix) {
    return execFileSync('git', ['-C', tree, 'show', stem + suffix + ':' + file], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
}
const before = snapshot('-before');
const after = snapshot('-after');
const eol = before.includes('\r\n') ? '\r\n' : '\n';
const oldStatement = [
    'const diagnostics = nonSimpleParameters.map((parameter, index) => (',
    '                        index === 0 ? createDiagnosticForNode(parameter, Diagnostics.Non_simple_parameter_declared_here) : createDiagnosticForNode(parameter, Diagnostics.and_here)',
    '                    )) as [DiagnosticWithLocation, ...DiagnosticWithLocation[]];',
].join(eol);
const newStatement = [
    'const diagnostics = nonSimpleParameters.map((parameter, index) => (',
    '                        index === 0 ? createDiagnosticForNode(parameter, Diagnostics.Non_simple_parameter_declared_here) : createDiagnosticForNode(parameter, Diagnostics.and_here)',
    '                    ));',
].join(eol);
let failures = 0;
function row(name, body) {
    try {
        body();
        console.log('PASS ' + name);
    }
    catch(error) {
        failures++;
        console.log('FAIL ' + name + ': ' + error.message.split('\n')[0]);
    }
}
function emit(source) {
    return ts.transpileModule(source, {
        fileName: file,
        compilerOptions: {
            target: ts.ScriptTarget.ES2022,
            module: ts.ModuleKind.CommonJS,
            newLine: ts.NewLineKind.LineFeed,
        },
    }).outputText;
}
row('N2 before statement', () => assert.equal(before.split(oldStatement).length - 1, 1));
row('N2 after statement', () => assert.equal(after.split(newStatement).length - 1, 1));
row('only N2 replaced', () => assert(after === before.replace(oldStatement, newStatement)));
row('replay', () => {
    const replay = plan(after);
    assert.equal(replay.edits, 0);
    assert(replay.text === after);
});
function n2Statement(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    const statements = [];
    function visit(node, owner) {
        if(ts.isFunctionDeclaration(node)) owner = node.name?.text;
        if(
            owner === 'checkGrammarForUseStrictSimpleParameterList' &&
            ts.isVariableStatement(node) &&
            node.declarationList.declarations.some(
                (decl) => ts.isIdentifier(decl.name) && decl.name.text === 'diagnostics',
            )
        ) {
            statements.push(node.getText(source));
        }
        ts.forEachChild(node, (child) => visit(child, owner));
    }
    visit(source);
    assert.equal(statements.length, 1);
    return statements[0];
}
row('N2 statement JavaScript identical', () => assert.equal(emit(n2Statement(before)), emit(n2Statement(after))));
row('whole-file JavaScript identical', () => assert(emit(before) === emit(after)));
row('N2 statement drift refused', () => {
    const broken = before.replace(oldStatement, oldStatement.replace('index === 0', 'index === 1'));
    assert.notEqual(broken, before);
    assert.throws(() => plan(broken), /N2 diagnostics statement drift/);
});
row('N2 consumer drift refused', () => {
    const call =
        'addRelatedInfo(error(useStrictDirective, Diagnostics.use_strict_directive_cannot_be_used_with_non_simple_parameter_list), ...diagnostics);';
    const broken = before.replace(call, call.replace('...diagnostics', '...diagnosticx'));
    assert.notEqual(broken, before);
    assert.throws(() => plan(broken), /N2 addRelatedInfo consumer drift/);
});
if(failures) process.exitCode = 1;
