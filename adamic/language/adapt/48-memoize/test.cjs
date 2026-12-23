'use strict';
// node test.cjs TREE: TREE is a tree adamic/language/apply.sh wrote. The test reads this adaptation's own snapshots of
// src/compiler/core.ts, its -before and -after refs, never the final tree, since a later adapter may edit core.ts
// elsewhere. Each check prints `--- PASS: <name>` or `--- FAIL: <name> (<why>)`, and any failure exits 1.
//   TestTwoEditsInPlace: the -after memoize takes `(() => T) | undefined` and clears it with `undefined`, and with both
//     edits undone the -after file is the -before file byte for byte.
//   TestJavaScriptIsStocks: stock TypeScript's transpiler writes the same JavaScript for both files.
//   TestMemoizeRunsAsStocks drives both memoizes, compiled, over callbacks that return a value, return undefined, throw
//     once and then return, and call the memoized function again from inside: both call the callback as many times and
//     give the same answers, and a callback that returned is never called again.
//   TestMemoizeReplay runs adapt.cjs on the -before core.ts and requires the -after bytes, and a second run that
//     changes nothing.
// Its plants are in test.mutants.md.
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
const tree = path.resolve(process.argv[2]);
const coreFile = 'src/compiler/core.ts';
const read = (side) =>
    execFileSync('git', ['-C', tree, 'show', `refs/stage3/48-memoize-${side}:${coreFile}`], {
        encoding: 'utf8',
        maxBuffer: 64 * 1024 * 1024,
    });
const before = read('before'),
    after = read('after');

let failed = 0;
function check(name, body) {
    try {
        body();
        console.log(`--- PASS: ${name}`);
    }
    catch(error) {
        failed++;
        console.log(`--- FAIL: ${name} (${String(error?.message).split('\n').join(' | ')})`);
    }
}

// The one memoize function of a core.ts, where it starts and its text.
function memoizeOf(text) {
    const source = ts.createSourceFile(coreFile, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${coreFile}: parse error`);
    const found = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'memoize',
    );
    assert.equal(found.length, 1, 'one memoize');
    return { start: found[0].getStart(source), text: found[0].getText(source) };
}
const transpile = (text, module) =>
    ts.transpileModule(text, { compilerOptions: { target: ts.ScriptTarget.ESNext, module } }).outputText;

// Each edit, as stock writes it and as the adapter does, written here rather than read from the adapter.
const edits = [
    ['callback: () => T', 'callback: (() => T) | undefined'],
    ['callback = undefined!;', 'callback = undefined;'],
];

check('TestTwoEditsInPlace', () => {
    const adapted = memoizeOf(after);
    let undone = adapted.text;
    for(const [stock, edited] of edits) {
        assert.equal(undone.split(edited).length, 2, `one ${edited}`);
        undone = undone.replace(edited, stock);
    }
    const end = adapted.start + adapted.text.length;
    assert(after.slice(0, adapted.start) + undone + after.slice(end) === before, 'more than the two edits moved');
});

check('TestJavaScriptIsStocks', () => {
    const stock = transpile(before, ts.ModuleKind.ESNext);
    assert(transpile(after, ts.ModuleKind.ESNext) === stock, 'the JavaScript differs from stock');
});

check('TestMemoizeRunsAsStocks', () => {
    const load = (text) => {
        const module = { exports: {} };
        new Function('module', 'exports', transpile(memoizeOf(text).text, ts.ModuleKind.CommonJS))(
            module,
            module.exports,
        );
        return module.exports.memoize;
    };
    // What three calls of a memoized callback give, and how often the callback ran.
    const observe = (memoize, callback) => {
        let calls = 0;
        const get = memoize(() => callback(++calls, () => get()));
        const answers = [1, 2, 3].map(() => {
            try {
                return ['returned', get()];
            }
            catch(error) {
                return ['threw', error.message];
            }
        });
        return { answers, calls };
    };
    const stock = load(before),
        adapted = load(after);
    for(const [name, callback, calls] of [
        ['a value', (call) => call * 10, 1],
        ['undefined', () => undefined, 1],
        [
            'a throw, then a value',
            (call) => {
                if(call === 1) throw new Error('first');
                return call;
            },
            2,
        ],
        ['a call from inside', (call, again) => (call < 3 ? again() : call), 3],
    ]) {
        const seen = observe(adapted, callback);
        assert.deepEqual(seen, observe(stock, callback), name);
        assert.equal(seen.calls, calls, `${name}: the callback's calls`);
    }
});

check('TestMemoizeReplay', () => {
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-memoize-'));
    try {
        const file = path.join(scratch, coreFile);
        fs.mkdirSync(path.dirname(file), { recursive: true });
        fs.writeFileSync(file, before);
        const run = () =>
            JSON.parse(
                execFileSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), scratch], { encoding: 'utf8' }),
            );
        assert.equal(run().edits, 2, 'the first run');
        assert(fs.readFileSync(file, 'utf8') === after, 'the adapter on -before is not -after');
        assert.equal(run().alreadyApplied, true, 'the second run');
        assert(fs.readFileSync(file, 'utf8') === after, 'a second run changes the file');
    }
    finally {
        fs.rmSync(scratch, { recursive: true, force: true });
    }
});

console.log(failed === 0 ? 'test.cjs: PASS' : `test.cjs: FAIL (${failed})`);
process.exit(failed === 0 ? 0 : 1);
