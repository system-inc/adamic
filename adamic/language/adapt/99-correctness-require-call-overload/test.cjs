'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const { adapt } = require('./adapt.cjs');
const [pin] = require('./owners.json');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/' + path.basename(__dirname);
const read = (side) =>
    execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${pin.file}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
const before = read('before');
const after = read('after');
assert.equal(before.split(pin.before).length, 2, 'expected exactly one before pin');
assert.equal(after, before.replace(pin.before, pin.after), 'snapshot changed outside the overload');
assert.equal(
    execFileSync('git', ['-C', tree, 'diff', '--name-only', ref + '-before', ref + '-after'], {
        encoding: 'utf8',
    }).trim(),
    pin.file,
);

const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-require-call-'));
const file = path.join(scratch, pin.file);
try {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, before);
    assert.deepEqual(adapt(scratch), { files: 1, writes: 1, owners: 1, javascriptChanging: false });
    assert.equal(fs.readFileSync(file, 'utf8'), after);
    const mtime = fs.statSync(file, { bigint: true }).mtimeNs;
    assert.deepEqual(adapt(scratch), { files: 0, writes: 0, owners: 0, javascriptChanging: false });
    assert.equal(fs.statSync(file, { bigint: true }).mtimeNs, mtime);
    assert.equal(fs.readFileSync(file, 'utf8'), after);
    console.log('PASS exact snapshot and no-write replay');

    const newline = before.includes('\r\n') ? '\r\n' : '\n';
    const moved = before.replace(pin.before + newline, '') + newline + pin.before + newline;
    const half = pin.before.replace('expression: Identifier; ', '');
    for(const [name, input, error] of [
        ['second match', before + newline + pin.before + newline, /duplicate literal-true overload/],
        ['moved text', moved, /moved literal-true overload/],
        ['half-applied overload', before.replace(pin.before, half), /half-applied overload/],
        ['mixed line endings', before + (newline === '\n' ? '\r\n' : '\n'), /mixed line endings/],
    ]) {
        assert.notEqual(input, before);
        fs.writeFileSync(file, input);
        const inputMtime = fs.statSync(file, { bigint: true }).mtimeNs;
        assert.throws(() => adapt(scratch), error);
        assert.equal(fs.readFileSync(file, 'utf8'), input);
        assert.equal(fs.statSync(file, { bigint: true }).mtimeNs, inputMtime);
        console.log('PASS refuses ' + name);
    }

    const js = (text) =>
        ts.transpileModule(text, {
            fileName: pin.file,
            compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
        }).outputText;
    const original = Buffer.from(js(before));
    assert(original.length > 0 && original.equals(Buffer.from(js(after))));
    console.log(`PASS byte-identical JavaScript (${original.length} bytes)`);

    const dts = (text) =>
        ts.transpileDeclaration(text, {
            fileName: pin.file,
            compilerOptions: { stripInternal: true },
        });
    const control = dts(before);
    const candidate = dts(after);
    assert.deepEqual(control.diagnostics, []);
    assert.deepEqual(candidate.diagnostics, []);
    assert(control.outputText.length > 0 && control.outputText === candidate.outputText);
    console.log('PASS unchanged stripInternal declarations');
}
finally {
    fs.rmSync(scratch, { recursive: true, force: true });
}
