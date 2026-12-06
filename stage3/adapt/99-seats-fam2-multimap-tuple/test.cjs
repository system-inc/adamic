'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const test = require('node:test');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const tree = process.argv[2];
const ref = 'refs/stage3/' + path.basename(__dirname);
const checker = 'src/compiler/checker.ts';
const core = 'src/compiler/core.ts';
const utilities = 'src/compiler/utilities.ts';
const before = 'multiMapAddValue(seenNames, typeNode.typeName.escapedText, [type, result.length - 1]);';
const after =
    'multiMapAddValue<__String, [Type, number]>(seenNames, typeNode.typeName.escapedText, [type, result.length - 1]);';

function snapshot(side) {
    return Object.fromEntries(
        [checker, core, utilities].map((file) => [
            file,
            execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${file}`], {
                encoding: 'utf8',
                maxBuffer: 8 * 1024 * 1024,
            }),
        ]),
    );
}

const original = snapshot('before');
const adapted = snapshot('after');

function changed(file, oldText, newText) {
    assert.equal(original[file].split(oldText).length, 2, 'one scratch mutation anchor');
    return { ...original, [file]: original[file].replace(oldText, newText) };
}

test('site 1 family 2: explicit tuple and no other change', () => {
    assert.equal(original[checker].split(before).length, 2);
    assert.equal(adapted[checker].split(after).length, 2, 'typed call occurs once in after');
    assert.equal(adapted[checker], original[checker].replace(before, after));
    assert.equal(adapted[core], original[core]);
    assert.equal(adapted[utilities], original[utilities]);
    assert.equal(plan(original), adapted[checker]);
});

test('second apply refuses', () => {
    assert.throws(() => plan(adapted), /mapToTypeNodes tuple call: already adapted/);
});

test('changed statement refuses', () => {
    assert.throws(
        () => plan(changed(checker, before, before.replace('length - 1', 'length - 2'))),
        /mapToTypeNodes tuple call: statement drift/,
    );
});

test('second map writer or alias refuses', () => {
    assert.throws(
        () => plan(changed(checker, before, before + ' seenNames.clear();')),
        /seenNames: alias or writer drift/,
    );
});

test('changed helper writer refuses', () => {
    assert.throws(
        () => plan(changed(core, 'map.set(key, values = [value]);', 'map.set(key, values = []);')),
        /multiMapAddValue writer paths: snapshot drift/,
    );
});

test('mixed endings and bare CR refuse', () => {
    const crlf = Object.fromEntries(
        Object.entries(original).map(([file, text]) => [file, text.replace(/\r?\n/g, '\r\n')]),
    );
    assert.throws(
        () => plan({ ...crlf, [checker]: crlf[checker].replace('\r\n', '\n') }),
        /checker\.ts: mixed line endings or bare CR/,
    );
    assert.throws(
        () => plan({ ...crlf, [core]: crlf[core].replace('\r\n', '\r') }),
        /core\.ts: mixed line endings or bare CR/,
    );
});
