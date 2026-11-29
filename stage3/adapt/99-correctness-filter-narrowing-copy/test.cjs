'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const test = require('node:test');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');
const pins = require('./pins.json');

const [tree, beforeRef = 'refs/stage3/99-correctness-filter-narrowing-copy-before',
    afterRef = 'refs/stage3/99-correctness-filter-narrowing-copy-after'] = process.argv.slice(2);
assert(tree, 'usage: node test.cjs TREE [BEFORE_REF AFTER_REF]');
const read = (ref, file) => execFileSync('git', ['-C', tree, 'show', `${ref}:${file}`], {
    encoding: 'utf8',
    maxBuffer: 16 * 1024 * 1024,
}).replaceAll('\r\n', '\n');

const core = 'src/compiler/core.ts';
const after = read(afterRef, core);
const source = ts.createSourceFile(core, after, ts.ScriptTarget.Latest, true);
const names = ['filterNarrowed', 'filterNarrowedOptional'];
const declarations = source.statements.filter(node => ts.isFunctionDeclaration(node) && names.includes(node.name?.text));
assert.deepEqual(declarations.map(declaration => declaration.name.text), names);
const content = declarations.map(node => node.getText(source)).join('\n');
const { outputText } = ts.transpileModule(content, {
    compilerOptions: { target: ts.ScriptTarget.ESNext, module: ts.ModuleKind.CommonJS },
});
const exportsObject = {};
new Function('exports', outputText)(exportsObject);
const { filterNarrowed, filterNarrowedOptional } = exportsObject;
const isString = value => typeof value === 'string';

test('freshResultWhenEveryElementPasses', () => {
    for (const copy of [filterNarrowed, filterNarrowedOptional]) {
        for (const values of [[], ['one', 'two']]) {
            const result = copy(values, isString);
            assert.notStrictEqual(result, values);
            assert.deepEqual(result, values);
            result.push('new');
            assert.equal(result.length, values.length + 1);
        }
    }
});

test('retains passing elements in order and preserves undefined input', () => {
    for (const copy of [filterNarrowed, filterNarrowedOptional]) {
        const values = ['one', 2, 'three', undefined];
        assert.deepEqual(copy(values, isString), ['one', 'three']);
        assert.deepEqual(values, ['one', 2, 'three', undefined]);
    }
    assert.equal(filterNarrowedOptional(undefined, () => assert.fail('undefined input invoked predicate')), undefined);
});

test('replays its own before and after snapshots', () => {
    for (const [file, filePins] of Map.groupBy(pins, pin => pin.file)) {
        const expected = read(afterRef, file);
        const actual = plan(file, read(beforeRef, file), filePins);
        assert(actual.edits > 0);
        assert.equal(actual.output, expected);
        assert.equal(plan(file, expected, filePins).edits, 0);
    }
});
