'use strict';
const fs = require('node:fs'),
    path = require('node:path'),
    assert = require('node:assert/strict');
const ts = require('typescript');
const { instantiate } = require('../99-correctness-core-debug-messages/witness.cjs');
const [beforeTree, afterTree, out] = process.argv.slice(2);
const before = fs.readFileSync(path.join(beforeTree, 'src/compiler/debug.ts'), 'utf8'),
    after = fs.readFileSync(path.join(afterTree, 'src/compiler/debug.ts'), 'utf8');
function observe(text, level, kind) {
    let throwPoint;
    const originalThrow = '        throw e;\r\n    }';
    assert.equal(text.split(originalThrow).length - 1, 1);
    text = text.replace(originalThrow, '        globalThis.__eachNodeThrowPoint();\r\n' + originalThrow);
    globalThis.__eachNodeThrowPoint = () => {
        throwPoint = 'assert/fail';
    };
    const debug = instantiate(text, () => {});
    debug.setAssertionLevel(level);
    const calls = [];
    let nodes = [
        { id: 0, kind: 80 },
        { id: 1, kind: 80 },
        { id: 2, kind: 80 },
    ];
    if(kind === 'nodesUndefined') nodes = undefined;
    if(kind === 'empty') nodes = [];
    if(kind === 'NodeArray') nodes = ts.factory.createNodeArray(nodes);
    function test(n) {
        calls.push(n.id);
        if(kind === 'throwTest' && n.id === 1) {
            throwPoint = 'test';
            throw new TypeError('inside test');
        }
        return kind === 'firstFail' ? n.id !== 0 : kind === 'middleFail' ? n.id !== 1 : true;
    }
    let result;
    try {
        debug.assertEachNode(nodes, kind === 'testUndefined' ? undefined : test);
        result = { returned: true };
    }
    catch(e) {
        result = {
            constructor: e.constructor.name,
            sameErrorClass: e.constructor === (kind === 'throwTest' ? TypeError : Error),
            message: e.message,
            throwPoint,
            everyFrame: /\bat every\b/.test(e.stack),
        };
    }
    return { calls, result };
}
const cases = [];
for(const level of [0, 1, 2, 3])
    for(const kind of [
        'nodesUndefined',
        'empty',
        'NodeArray',
        'allPass',
        'firstFail',
        'middleFail',
        'testUndefined',
        'throwTest',
    ]) {
        const b = observe(before, level, kind),
            a = observe(after, level, kind);
        const normalized = (o) => {
            const copy = structuredClone(o);
            delete copy.result.everyFrame;
            return copy;
        };
        assert.deepEqual(normalized(a), normalized(b));
        if(level && kind === 'throwTest') {
            assert(b.result.everyFrame);
            assert(!a.result.everyFrame);
        }
        assert.deepEqual(
            a.calls,
            level && kind !== 'nodesUndefined' && kind !== 'empty' && kind !== 'testUndefined'
                ? kind === 'firstFail'
                    ? [0]
                    : kind === 'middleFail' || kind === 'throwTest'
                      ? [0, 1]
                      : [0, 1, 2]
                : [],
        );
        cases.push({ level, kind, before: b, after: a });
    }
const second = [];
for(const level of [0, 1, 2, 3]) {
    const observations = [];
    for(const text of [before, after]) {
        const debug = instantiate(text, () => {});
        debug.setAssertionLevel(level);
        const seen = [];
        debug.assertEachNode([{ id: 0 }, { id: 1 }], (n, i) => {
            seen.push({ node: n.id, index: i === undefined ? 'undefined' : i });
            return true;
        });
        observations.push(seen);
    }
    assert.deepEqual(
        observations[0],
        level
            ? [
                  { node: 0, index: 0 },
                  { node: 1, index: 1 },
              ]
            : [],
    );
    assert.deepEqual(
        observations[1],
        level
            ? [
                  { node: 0, index: 'undefined' },
                  { node: 1, index: 'undefined' },
              ]
            : [],
    );
    second.push({ level, before: observations[0], after: observations[1] });
}
fs.writeFileSync(
    out,
    JSON.stringify({ passed: true, pairedCases: cases.length, cases, twoParameter: second }, null, 2) + '\n',
);
console.log('32 paired cases and four second-parameter cases pass');
