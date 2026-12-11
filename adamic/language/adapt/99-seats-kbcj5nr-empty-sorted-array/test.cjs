'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const vm = require('node:vm');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
const file = 'src/compiler/program.ts';
const ref = 'refs/stage3/99-seats-kbcj5nr-empty-sorted-array';
const oldReturn =
    'return rootNames.length ? sortAndDeduplicateDiagnostics(getTypeChecker().getGlobalDiagnostics().slice()) : emptyArray as any as SortedReadonlyArray<Diagnostic>;';
const newReturn =
    'return rootNames.length ? sortAndDeduplicateDiagnostics(getTypeChecker().getGlobalDiagnostics().slice()) : emptySortedArray;';
const typedConstant =
    'const emptySortedArray: SortedReadonlyArray<never> = [] as unknown as SortedReadonlyArray<never>;';
const oldJS =
    'return rootNames.length ? sortAndDeduplicateDiagnostics(getTypeChecker().getGlobalDiagnostics().slice()) : emptyArray;';
const newJS =
    'return rootNames.length ? sortAndDeduplicateDiagnostics(getTypeChecker().getGlobalDiagnostics().slice()) : emptySortedArray;';
const jsConstant = 'const emptySortedArray = [];';

function snapshot(side) {
    return execFileSync('git', ['-C', process.argv[2], 'show', ref + '-' + side + ':' + file], { encoding: 'utf8' });
}
const before = snapshot('before');
const after = snapshot('after');
const lines = (text) => text.split(/\r?\n/);
function uniqueLine(text, expected, label) {
    const found = lines(text).flatMap((line, index) => (line.trim() === expected ? [index + 1] : []));
    assert.equal(found.length, 1, label);
    return found[0];
}
function row(label, test) {
    const detail = test();
    console.log('PASS ' + label + (detail ? ' ' + detail : ''));
}
row('site-text', () => {
    uniqueLine(before, oldReturn, 'before return statement at sites 12 and 15');
    uniqueLine(after, newReturn, 'after return statement at sites 12 and 15');
    uniqueLine(after, typedConstant, 'after module-end constant');
});
row('exact-source-and-lines', () => {
    const newline = before.includes('\r\n') ? '\r\n' : '\n';
    const expected =
        before.replace(oldReturn, newReturn) + (before.endsWith(newline) ? '' : newline) + typedConstant + newline;
    assert.equal(after, expected, 'only the false arm and final declaration may change');
    assert.equal(
        uniqueLine(before, oldReturn, 'before return position'),
        uniqueLine(after, newReturn, 'after return position'),
    );
    return 'one replaced line and one appended line';
});
let replay;
row('replay', () => {
    replay = plan(before);
    assert.equal(replay, after);
    assert.equal(plan(after), after);
});

function emit(text) {
    return ts.transpileModule(text, {
        fileName: 'program.ts',
        compilerOptions: {
            target: ts.ScriptTarget.ES2020,
            module: ts.ModuleKind.ESNext,
            newLine: ts.NewLineKind.LineFeed,
        },
    }).outputText;
}
row('exact-javascript', () => {
    const stock = emit(before);
    const adapted = emit(after);
    const i = uniqueLine(stock, oldJS, 'before emitted return');
    const j = uniqueLine(adapted, newJS, 'after emitted return');
    const k = uniqueLine(adapted, jsConstant, 'after emitted constant');
    assert.equal(i, j);
    assert.equal(adapted, stock.replace(oldJS, newJS) + jsConstant + '\n');
    return 'return line ' + j + ', constant line ' + k;
});

function executable(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    const factory = source.statements.find(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createProgram' && node.body,
    );
    assert.ok(factory, 'createProgram implementation');
    const getter = factory.body.statements.find(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'getGlobalDiagnostics',
    );
    assert.ok(getter, 'getGlobalDiagnostics implementation');
    const declaration = source.statements.find(
        (node) =>
            ts.isVariableStatement(node) &&
            node.declarationList.declarations.some((item) => item.name.getText(source) === 'emptySortedArray'),
    );
    const wrapper = [
        '(function (rootNames, sortAndDeduplicateDiagnostics, getTypeChecker, emptyArray) {',
        getter.getText(source),
        declaration?.getText(source) ?? '',
        'return { read: getGlobalDiagnostics, shared: typeof emptySortedArray === "undefined" ? undefined : emptySortedArray };',
        '});',
    ].join('\n');
    return vm.runInNewContext(emit(wrapper));
}
const diagnostic = (code) => ({
    category: ts.DiagnosticCategory.Error,
    code,
    messageText: 'diagnostic ' + code,
    file: undefined,
    start: undefined,
    length: undefined,
});
const fixtures = [[], [diagnostic(3)], [diagnostic(4), diagnostic(2), diagnostic(4)]];
function setup(factory, rootCount, diagnostics, failure, where) {
    const events = [];
    const rootNames = {
        get length() {
            events.push('length');
            if(where === 'length') throw failure;
            return rootCount;
        },
    };
    const getTypeChecker = () => {
        events.push('checker');
        if(where === 'checker') throw failure;
        return {
            getGlobalDiagnostics() {
                events.push('diagnostics');
                return diagnostics;
            },
        };
    };
    assert.equal(typeof ts.sortAndDeduplicateDiagnostics, 'function', 'stock sortAndDeduplicateDiagnostics export');
    assert.ok(Array.isArray(ts.emptyArray), 'stock emptyArray export');
    const instance = factory(rootNames, ts.sortAndDeduplicateDiagnostics, getTypeChecker, ts.emptyArray);
    return { ...instance, events };
}
function compareOutputs(other) {
    const stock = executable(before);
    const adapted = executable(other);
    for(const rootCount of [0, 1]) {
        for(const diagnostics of fixtures) {
            const a = setup(stock, rootCount, diagnostics);
            const b = setup(adapted, rootCount, diagnostics);
            const av = a.read();
            const bv = b.read();
            assert.deepEqual(Array.from(bv), Array.from(av));
            bv.forEach((item, index) => assert.strictEqual(item, av[index], 'diagnostic element identity and order'));
            assert.deepEqual(b.events, a.events);
            assert.equal(b.events.filter((event) => event === 'length').length, 1);
            if(!rootCount) {
                assert.strictEqual(av, ts.emptyArray, 'empty-root stock returns emptyArray');
                assert.strictEqual(b.read(), bv, 'two adapted calls return the same object');
                assert.strictEqual(bv, b.shared, 'empty-root adapted returns emptySortedArray');
                assert.notStrictEqual(bv, ts.emptyArray, 'the new shared array has its own identity');
            }
            else if(!diagnostics.length) {
                assert.strictEqual(av, ts.emptyArray);
                assert.strictEqual(bv, ts.emptyArray, 'nonempty-root empty diagnostics still return emptyArray');
            }
        }
    }
    for(const where of ['length', 'checker']) {
        const failure = new Error(where);
        const a = setup(stock, 1, [], failure, where);
        const b = setup(adapted, 1, [], failure, where);
        assert.throws(a.read, (error) => error === failure);
        assert.throws(b.read, (error) => error === failure);
        assert.deepEqual(b.events, a.events);
    }
    return 'six inputs and two throws; empty-root stock=emptyArray, adapted=emptySortedArray, shared on repeat; nonempty-root empty diagnostics=emptyArray on both';
}
row('output-after', () => compareOutputs(after));
row('output-replay', () => compareOutputs(replay));
row('refuse-inner-target', () => {
    assert.throws(
        () => plan(before.replace(oldReturn, oldReturn.replace('as any', 'as unknown'))),
        /inner cast target must be any/,
    );
});
row('refuse-true-arm', () => {
    assert.throws(() => plan(before.replace(oldReturn, oldReturn.replace('.slice()', ''))), /true arm drift/);
});
row('refuse-duplicate-getter', () => {
    const header = '    function getGlobalDiagnostics(): SortedReadonlyArray<Diagnostic> {';
    assert.ok(before.includes(header));
    const duplicate = '    function getGlobalDiagnostics(): SortedReadonlyArray<Diagnostic> { throw new Error(); }\n';
    assert.throws(
        () => plan(before.replace(header, duplicate + header)),
        /expected one getGlobalDiagnostics declaration, got 2/,
    );
});
row('refuse-existing-constant', () => {
    assert.throws(() => plan(before + '\n' + typedConstant + '\n'), /emptySortedArray already declared/);
});
