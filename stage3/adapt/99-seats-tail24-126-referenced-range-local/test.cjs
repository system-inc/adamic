'use strict';
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const vm = require('node:vm');
const ts = require('typescript');
const { prepare, files } = require('./adapt.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const tree = process.argv[2];
const ref = 'refs/stage3/' + path.basename(__dirname);
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'tail24-'));
const read = (side, file) => execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${file}`]);

function fixture(side) {
    const root = path.join(tmp, side);
    for(const file of files) {
        const output = path.join(root, file);
        fs.mkdirSync(path.dirname(output), { recursive: true });
        fs.writeFileSync(output, read(side, file));
    }
    return root;
}

function js(source) {
    return ts.transpileModule(source, { compilerOptions: { target: ts.ScriptTarget.ESNext } }).outputText;
}

try {
    const before = fixture('before');
    const after = fixture('after');
    const original = prepare(before).flatMap((file) => file.snapshots);
    const adapted = prepare(after).flatMap((file) => file.snapshots);
    for(let run = 1; run <= 2; run++) {
        const replay = JSON.parse(execFileSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), before]));
        assert.equal(replay.files, run === 1 ? 1 : 0);
        for(const file of files) {
            assert.deepEqual(fs.readFileSync(path.join(before, file)), read('after', file), file);
        }
        console.log(`PASS apply ${run}: matches recorded after bytes`);
    }
    witness(original, adapted);
}
finally {
    fs.rmSync(tmp, { recursive: true, force: true });
}

function witness(before, after) {
    const cases = [
        ['referencedFiles', 1, 2],
        ['typeReferenceDirectives', 3, 4],
        ['libReferenceDirectives', 5, 6],
    ];
    assert.equal(before.length, cases.length);
    assert.equal(after.length, cases.length);
    const operations = Reflect.ownKeys(Reflect).filter((key) => typeof Reflect[key] === 'function');
    assert.equal(operations.length, 13);
    const keyedOperations = new Set([
        'get',
        'set',
        'has',
        'deleteProperty',
        'defineProperty',
        'getOwnPropertyDescriptor',
    ]);

    function run(clause, kind, index) {
        const log = [];
        const targets = new Map();
        const labels = new Map([
            [null, 'null'],
            [Object.prototype, 'Object.prototype'],
            [Array.prototype, 'Array.prototype'],
            [Function.prototype, 'Function.prototype'],
        ]);
        let nextOpaqueLabel = 0;
        const symbols = new Map();

        function track(label, target) {
            targets.set(label, target);
            labels.set(target, label);
            return target;
        }

        function observe(label, separator, target, readOverride) {
            track(label + separator + 'target', target);
            const handler = Object.fromEntries(
                operations.map((operation) => [
                    operation,
                    (...args) => {
                        const [, key] = args;
                        if(operation === 'get') {
                            log.push(label + separator + String(key));
                        }
                        else {
                            const suffix = keyedOperations.has(operation) ? ':' + String(key) : '';
                            log.push(label + separator + operation + suffix);
                        }
                        const result = Reflect[operation](...args);
                        return operation === 'get' && readOverride ? readOverride(key, result) : result;
                    },
                ]),
            );
            const proxy = new Proxy(target, handler);
            labels.set(proxy, label + separator);
            return proxy;
        }

        function describe(value) {
            if(labels.has(value)) return ['object', labels.get(value)];
            const type = typeof value;
            if(type === 'symbol') {
                if(!symbols.has(value)) symbols.set(value, symbols.size);
                return [type, symbols.get(value), String(value)];
            }
            if(type === 'object' || type === 'function') {
                const label = 'other:' + nextOpaqueLabel++;
                labels.set(value, label);
                return ['object', label];
            }
            if(type === 'undefined') return [type];
            return [type, type === 'bigint' ? String(value) : value];
        }

        function state() {
            return Array.from(targets, ([label, target]) => ({
                label,
                prototype: describe(Reflect.getPrototypeOf(target)),
                extensible: Reflect.isExtensible(target),
                properties: Reflect.ownKeys(target).map((key) => [
                    describe(key),
                    Object.fromEntries(
                        Object.entries(Reflect.getOwnPropertyDescriptor(target, key)).map(([name, value]) => [
                            name,
                            describe(value),
                        ]),
                    ),
                ]),
            }));
        }

        const secondTypeReference = observe('typeReferenceDirectives.second', '.', { pos: 7, end: 8 });
        let typeReads = 0;
        const file = track(
            'file',
            Object.fromEntries(
                cases.map(([field, pos, end]) => {
                    const element = observe(field, '.', { pos, end });
                    const list = observe(field, ':', [element], (key, value) => {
                        if(field === 'typeReferenceDirectives' && key === '0' && ++typeReads === 2) {
                            return secondTypeReference;
                        }
                        return value;
                    });
                    return [field, list];
                }),
            ),
        );
        const program = track('program', {
            getResolvedTypeReferenceDirectiveFromTypeReferenceDirective(reference, sourceFile) {
                log.push('resolve:element:' + (reference === secondTypeReference));
                log.push('resolve:file:' + (sourceFile === file));
                return { resolvedTypeReferenceDirective: { packageId: 'pkg' } };
            },
        });
        track('resolver', program.getResolvedTypeReferenceDirectiveFromTypeReferenceDirective);
        const enums = track('FileIncludeKind', {
            ReferenceFile: 0,
            TypeReferenceDirective: 1,
            LibReferenceDirective: 2,
        });
        const context = track('context', { file, index, program, kind, FileIncludeKind: enums });
        const code = js('let pos, end, packageId; switch (kind) {' + clause + '} [pos,end,packageId]');
        const initialState = state();
        let result;
        try {
            const values = vm.runInNewContext(code, context);
            result = { log, values: Array.from(values) };
        }
        catch(error) {
            result = { log, error: error.name, message: error.message };
        }
        return { ...result, initialState, finalState: state() };
    }

    for(const [kind, [field, pos, end]] of cases.entries()) {
        const expectedLog = [field + ':0', field + '.pos', field + '.end'];
        const resolver = kind === 1 ? ['resolve:element:true', 'resolve:file:true'] : [];
        if(kind === 1) expectedLog.push(field + ':0', ...resolver);
        const stock = run(before[kind], kind, 0);
        const changed = run(after[kind], kind, 0);
        for(const [side, result] of [
            ['before', stock],
            ['after', changed],
        ]) {
            assert.deepEqual(result.log, expectedLog, `case ${kind} ${side}: exact read order`);
            assert.deepEqual(result.finalState, result.initialState, `case ${kind} ${side}: fixture state unchanged`);
            assert.deepEqual(
                result.log.filter((event) => event.startsWith('resolve:')),
                resolver,
                `case ${kind} ${side}: resolver argument identities`,
            );
            assert.deepEqual(
                result.values,
                [pos, end, kind === 1 ? 'pkg' : undefined],
                `case ${kind} ${side}: assigned range and package ID`,
            );
        }
        assert.deepEqual(changed, stock, 'ordered index and field reads');

        const missing = run(before[kind], kind, 1);
        const held = run(after[kind], kind, 1);
        for(const [side, result] of [
            ['before', missing],
            ['after', held],
        ]) {
            assert.deepEqual(result.log, [field + ':1'], `case ${kind} ${side}: missing index read`);
            assert.deepEqual(
                result.finalState,
                result.initialState,
                `case ${kind} ${side}: missing index fixture state unchanged`,
            );
            assert.equal(result.error, 'TypeError', `case ${kind} ${side}: missing index error`);
            const binding = side === 'before' ? 'file.' + field + '[index]' : 'referencedRange';
            assert.equal(result.message, `Cannot destructure property 'pos' of '${binding}' as it is undefined.`);
        }
        assert.deepEqual(held.log, missing.log, 'throw after same read');
        console.log(
            `PASS case ${kind}: list, order, range, package ID, TypeError; before=${missing.message}; after=${held.message}`,
        );
    }
}
