'use strict';
const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const ref = 'refs/stage3/99-seats-fam2-readonly-concatenate';
const files = ['checker.ts', 'core.ts', 'utilities.ts'];
function snapshot(side) {
    return Object.fromEntries(
        files.map((file) => [
            file,
            execFileSync('git', ['-C', process.argv[2], 'show', `${ref}-${side}:src/compiler/${file}`], {
                encoding: 'utf8',
                maxBuffer: 10_000_000,
            }),
        ]),
    );
}
function parse(text) {
    const source = ts.createSourceFile('checker.ts', text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    return source;
}
function visit(root, predicate) {
    const matches = [];
    function walk(node) {
        if(predicate(node)) matches.push(node);
        ts.forEachChild(node, walk);
    }
    walk(root);
    return matches;
}
function one(matches, label) {
    assert.equal(matches.length, 1, label);
    return matches[0];
}
function binding(source, owner, name) {
    const fn = one(
        visit(source, (node) => ts.isFunctionDeclaration(node) && node.name?.text === owner),
        owner,
    );
    return one(
        visit(fn.body, (node) => ts.isVariableDeclaration(node) && node.name.getText(source) === name),
        name,
    );
}
function apply(input) {
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-concatenate-'));
    try {
        const root = path.join(scratch, 'src/compiler');
        fs.mkdirSync(root, { recursive: true });
        for(const file of files) fs.writeFileSync(path.join(root, file), input[file]);
        const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), scratch], {
            encoding: 'utf8',
            timeout: 60000,
        });
        if(result.error) throw result.error;
        return {
            result,
            output: Object.fromEntries(files.map((file) => [file, fs.readFileSync(path.join(root, file), 'utf8')])),
        };
    }
    finally {
        fs.rmSync(scratch, { recursive: true, force: true });
    }
}
const before = snapshot('before');
const after = snapshot('after');
const upstream = parse(before['checker.ts']);
const adapted = parse(after['checker.ts']);
const applied = apply(before);
const actual = parse(applied.output['checker.ts']);
let failed = 0;
function row(label, check) {
    try {
        check();
        console.log(`PASS ${label}`);
    }
    catch(error) {
        failed++;
        console.log(`FAIL ${label}: ${error.message.split('\n')[0]}`);
    }
}
const sites = [
    [
        '14227:68',
        'expandSignatureParametersWithTupleMembers',
        'restParams',
        'readonly Symbol[]',
        'concatenate(sig.parameters.slice(0, restIndex), restParams)',
    ],
    [
        '49764:63',
        'getDiagnosticsWorker',
        'semanticDiagnostics',
        'readonly DiagnosticWithLocation[]',
        'concatenate(deferredGlobalDiagnostics, semanticDiagnostics)',
    ],
    [
        '49770:62',
        'getDiagnosticsWorker',
        'semanticDiagnostics',
        'readonly DiagnosticWithLocation[]',
        'concatenate(currentGlobalDiagnostics, semanticDiagnostics)',
    ],
];
for(const [site, owner, name, type, call] of sites) {
    row(`site ${site}`, () => {
        assert.equal(applied.result.status, 0, applied.result.stderr);
        assert.equal(binding(upstream, owner, name).type, undefined);
        for(const source of [upstream, adapted, actual]) {
            one(
                visit(source, (node) => ts.isCallExpression(node) && node.getText(source) === call),
                call,
            );
            if(source !== upstream) assert.equal(binding(source, owner, name).type?.getText(source), type);
        }
    });
}
row('only two annotations differ', () => {
    const edits = sites.slice(0, 2).map(([, owner, name, type]) => ({
        at: binding(upstream, owner, name).name.end,
        text: ': ' + type,
    }));
    let expected = before['checker.ts'];
    for(const { at, text } of edits.sort((a, b) => b.at - a.at)) {
        expected = expected.slice(0, at) + text + expected.slice(at);
    }
    assert(expected === after['checker.ts'], 'unexpected snapshot edit');
    assert(applied.output['checker.ts'] === expected, 'unexpected fresh edit');
    for(const file of files.slice(1)) {
        assert(before[file] === after[file] && before[file] === applied.output[file], file);
    }
});
function refuse(source, file, text, message) {
    const input = { ...source, [file]: text };
    const { result, output } = apply(input);
    assert.notEqual(result.status, 0, 'expected refusal');
    assert(result.stderr.includes(message), result.stderr);
    for(const name of files) assert(input[name] === output[name], `refusal changed ${name}`);
}
row('replay refuses', () => refuse(after, 'checker.ts', after['checker.ts'], 'unexpected pinned text'));
row('drifted statement refuses', () => {
    const text = before['checker.ts'].replace('const restParams = map(', 'const restParams =  map(');
    assert(text !== before['checker.ts']);
    refuse(
        before,
        'checker.ts',
        text,
        'unexpected pinned text in createTypeChecker/getExpandedParameters/expandSignatureParametersWithTupleMembers',
    );
});
row('mixed and bare CR refuse', () => {
    const text = before['checker.ts'];
    const crlf = text.replace(/\r?\n/g, '\r\n');
    for(const drift of [crlf.replace('\r\n', '\n'), crlf.replace('\r\n', '\r')]) {
        refuse(before, 'checker.ts', drift, 'mixed or bare CR line endings in checker.ts');
    }
});
if(failed) process.exitCode = 1;
