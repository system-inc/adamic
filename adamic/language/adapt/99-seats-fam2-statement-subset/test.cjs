'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/' + path.basename(__dirname);
const files = [
    'src/compiler/checker.ts',
    'src/compiler/core.ts',
    'src/compiler/factory/nodeFactory.ts',
    'src/compiler/debug.ts',
    'src/compiler/types.ts',
];
const relative = files[0];
const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-statement-subset-'));
const fixture = path.join(scratch, 'fixture');
const target = path.join(fixture, relative);

function gitText(...args) {
    const file = path.join(scratch, 'git-output');
    const fd = fs.openSync(file, 'w');
    try {
        execFileSync('git', ['-C', tree, ...args], { stdio: ['ignore', fd, 'inherit'] });
    }
    finally {
        fs.closeSync(fd);
    }
    return fs.readFileSync(file, 'utf8');
}

function binding(text) {
    const source = ts.createSourceFile(relative, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    const found = [];
    function visit(node) {
        if(ts.isVariableDeclaration(node) && node.name.getText(source) === 'exportModifierStripped') {
            found.push(node);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(found.length, 1);
    return found[0];
}

function apply(sources) {
    for(const file of files) {
        const dest = path.join(fixture, file);
        fs.mkdirSync(path.dirname(dest), { recursive: true });
        fs.writeFileSync(dest, sources.get(file));
    }
    const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), fixture], {
        encoding: 'utf8',
        timeout: 60000,
    });
    if(result.error) throw result.error;
    return { ...result, text: fs.readFileSync(target, 'utf8') };
}

function refusal(sources, reason) {
    const result = apply(sources);
    assert.equal(result.status, 1, result.stderr);
    assert(result.stderr.split('\n').includes(`Error: ${reason}`), result.stderr);
    assert(result.text === sources.get(relative), 'refusal wrote checker.ts');
}

let failed = 0;
function row(name, check) {
    try {
        check();
        console.log('PASS ' + name);
    }
    catch(error) {
        failed++;
        console.error('FAIL ' + name + ': ' + error.message.split('\n')[0]);
    }
}

try {
    const snapshots = (side) => new Map(files.map((file) => [file, gitText('show', `${ref}-${side}:${file}`)]));
    const before = snapshots('before');
    const after = snapshots('after');
    const original = before.get(relative);
    const adapted = after.get(relative);
    const old = binding(original);
    const next = binding(adapted);
    const variant = (file, text) => new Map(before).set(file, text);
    row('family 2 statement subset', () => {
        assert.equal(old.type, undefined);
        assert.equal(next.type.getText(), 'readonly Statement[]');
        assert.equal(next.initializer.getText(), old.initializer.getText());
        const held = next.initializer.whenTrue.arguments[0];
        assert(ts.isAsExpression(held));
        assert.equal(held.getText(), 'defaultReplaced as Extract<HasModifiers, Statement>[]');
        const result = apply(before);
        assert.equal(result.status, 0, result.stderr);
        assert(result.text === adapted, 'replayed bytes differ from after ref');
    });
    row('single annotation bytes', () => {
        assert.equal(gitText('diff', '--name-only', ref + '-before', ref + '-after').trim(), relative);
        const offset = old.name.end;
        assert(adapted === original.slice(0, offset) + ': readonly Statement[]' + original.slice(offset));
    });
    row('refuse replay', () => refusal(after, 'family 2 statement already adapted'));
    row('refuse drifted statement', () => {
        const start = old.initializer.getStart();
        const end = old.initializer.end;
        const drifted =
            original.slice(0, start) +
            old.initializer.getText().replace('every(', 'every(/* drift */ ') +
            original.slice(end);
        refusal(variant(relative, drifted), 'family 2 target statement drift');
    });
    row('refuse changed writer', () => {
        const file = files[1];
        const map = before.get(file);
        const push = 'result.push(f(array[i]!, i));';
        assert(map.includes(push));
        refusal(variant(file, map.replace(push, push + ' ' + push)), 'family 2 map writer path drift');
    });
    row('refuse mixed newline styles', () => {
        const newline = original.includes('\r\n') ? '\n' : '\r\n';
        refusal(variant(relative, original.replace(/\r?\n/, newline)), 'family 2 mixed or bare CR line endings');
    });
    row('refuse bare CR', () => {
        refusal(variant(relative, original.replace(/\r?\n/, '\r')), 'family 2 mixed or bare CR line endings');
    });
}
finally {
    fs.rmSync(scratch, { recursive: true, force: true });
}
process.exitCode = Number(failed !== 0);
