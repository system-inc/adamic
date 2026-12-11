#!/usr/bin/env node
'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
assert.equal(ts.version, '6.0.3');
const tree = path.resolve(process.argv[2]);
const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'module-kind-copy-'));
const ref = 'refs/stage3/99-library-module-kind-copy';
const relative = 'src/compiler/emitter.ts';
const adapter = path.join(__dirname, 'adapt.cjs');
const original = 'var moduleKind = getEmitModuleKind(printerOptions);';
// The changed statement on each side, read by node in the shape rows.
const statements = {
    before: original,
    after:
        'var moduleKind = getEmitModuleKind(typeof printerOptions.module === "number" ? ' +
        '{ module: printerOptions.module } : { target: printerOptions.target });',
};

function pass(label) {
    console.log('PASS ' + label);
}

function show(side, file) {
    return execFileSync('git', ['-C', tree, 'show', ref + '-' + side + ':' + file], { maxBuffer: 64 * 1024 * 1024 });
}

// The adapter as adamic/language/apply.sh runs it, one process on one tree. TypeScript comes from NODE_PATH, as for the test.
function adapt(root) {
    return spawnSync(process.execPath, [adapter, root], { encoding: 'utf8' });
}

// The adapter's own rows, on its -before snapshot: the first application writes exactly the -after snapshot, a replay
// writes nothing, and each drifted input is refused whole, with nothing written.
function checkAdapter() {
    const before = show('before', relative);
    const after = show('after', relative);
    const changed = execFileSync('git', ['-C', tree, 'diff', '--name-only', ref + '-before', ref + '-after'], {
        encoding: 'utf8',
    })
        .split('\n')
        .filter(Boolean);
    assert.deepEqual(changed, [relative], '-before and -after differ in emitter.ts alone');
    pass('-before and -after differ in emitter.ts alone');

    const root = path.join(temp, 'adapter');
    const file = path.join(root, relative);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, before);
    const first = adapt(root);
    assert.equal(first.status, 0, 'the first application exits 0: ' + first.stderr);
    assert.equal(JSON.parse(first.stdout).edits[0].edited, true, 'the first application edits the statement');
    assert.ok(fs.readFileSync(file).equals(after), 'the first application writes emitter.ts as -after holds it');
    pass('the first application writes -after byte for byte');
    const written = fs.statSync(file, { bigint: true }).mtimeNs;
    const second = adapt(root);
    assert.equal(second.status, 0, 'a replay exits 0: ' + second.stderr);
    assert.equal(JSON.parse(second.stdout).edits[0].edited, false, 'a replay edits nothing');
    assert.ok(fs.readFileSync(file).equals(after), 'a replay leaves emitter.ts as -after holds it');
    assert.equal(fs.statSync(file, { bigint: true }).mtimeNs, written, 'a replay does not write emitter.ts');
    pass('a replay writes nothing');

    const text = before.toString('utf8');
    const eol = text.includes('\r\n') ? '\r\n' : '\n';
    const drifts = [
        [
            'function createPrinter(',
            'function driftedPrinter(',
            /expected one createPrinter owner with a body, found 0/,
        ],
        [original, original + eol + '    ' + original, /expected one moduleKind declaration in createPrinter, found 2/],
        [
            original,
            original.replace('var ', 'let '),
            /expected createPrinter moduleKind in its own unannotated var statement/,
        ],
        [
            original,
            'var moduleKind = getEmitModuleKind(otherOptions);',
            /unexpected createPrinter moduleKind initializer "getEmitModuleKind\(otherOptions\)"/,
        ],
        [
            original,
            'var moduleKind = getEmitModuleKind(typeof printerOptions.module === "number" ? printerOptions : ' +
                '{ target: printerOptions.target });',
            /unexpected createPrinter moduleKind initializer "getEmitModuleKind\(typeof/,
        ],
    ];
    for(const [from, to, refusal] of drifts) {
        assert.equal(text.split(from).length, 2, 'the drift text occurs once in -before emitter.ts');
        const input = Buffer.from(text.replace(from, () => to));
        const drift = fs.mkdtempSync(path.join(temp, 'drift-'));
        const name = path.join(drift, relative);
        fs.mkdirSync(path.dirname(name), { recursive: true });
        fs.writeFileSync(name, input);
        const result = adapt(drift);
        assert.equal(result.status, 1, 'a drifted input exits 1: ' + refusal.source);
        assert.match(result.stderr, refusal);
        assert.ok(fs.readFileSync(name).equals(input), 'a refusal writes nothing to emitter.ts');
        pass('refused whole with nothing written: ' + refusal.source.replace(/\\/g, ''));
    }
}

function calleeName(expression) {
    while(ts.isParenthesizedExpression(expression)) expression = expression.expression;
    if(ts.isBinaryExpression(expression) && expression.operatorToken.kind === ts.SyntaxKind.CommaToken) {
        return calleeName(expression.right);
    }
    if(ts.isPropertyAccessExpression(expression)) return expression.name.text;
    if(ts.isIdentifier(expression)) return expression.text;
}

function ownerName(node) {
    for(let parent = node.parent; parent; parent = parent.parent) {
        if(ts.isFunctionLike(parent)) return parent.name && ts.isIdentifier(parent.name) ? parent.name.text : undefined;
    }
}

// The built JavaScript's one call to getEmitModuleKind in createPrinter, the changed call.
function changedCalls(source) {
    const matches = [];
    function visit(node) {
        if(
            ts.isCallExpression(node) &&
            calleeName(node.expression) === 'getEmitModuleKind' &&
            ownerName(node) === 'createPrinter'
        ) {
            matches.push(node);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    return matches;
}

// The changed call, wrapped so its argument evaluation and the callee run inside one observed scope, the same wrapper
// on both sides: it counts the calls, records the kind each returns, and lets the getter rows record reads made there.
function instrument(directory) {
    const name = path.join(directory, 'emitter.js');
    const text = fs.readFileSync(name, 'utf8');
    const source = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
    const calls = changedCalls(source);
    assert.equal(calls.length, 1, 'createPrinter: one built call to getEmitModuleKind');
    const start = calls[0].getStart(source);
    const end = calls[0].end;
    fs.writeFileSync(
        name,
        text.slice(0, start) +
            'globalThis.__moduleKindCopyObserve(() => ' +
            text.slice(start, end) +
            ')' +
            text.slice(end),
    );
}

function build(side) {
    const root = path.join(temp, side);
    fs.mkdirSync(root);
    const archive = execFileSync('git', ['-C', tree, 'archive', ref + '-' + side, 'src', 'package.json'], {
        maxBuffer: 256 * 1024 * 1024,
    });
    execFileSync('tar', ['-xf', '-', '-C', root], { input: archive });
    const api = path.dirname(path.dirname(require.resolve('typescript/package.json')));
    fs.symlinkSync(api, path.join(root, 'node_modules'), 'dir');
    execFileSync(
        process.execPath,
        [
            require.resolve('typescript/lib/tsc.js'),
            '-b',
            'src/compiler',
            '--pretty',
            'false',
            '--emitDeclarationOnly',
            'false',
        ],
        { cwd: root, stdio: 'inherit' },
    );
    const plain = path.join(root, 'built/local/compiler');
    const observed = path.join(root, 'built/observed/compiler');
    fs.cpSync(plain, observed, { recursive: true });
    instrument(observed);
    return {
        root,
        plain: require(path.join(plain, '_namespaces/ts.js')),
        observed: require(path.join(observed, '_namespaces/ts.js')),
    };
}

const counts = { before: [], after: [] };
let countingSide;
let observing = false;
globalThis.__moduleKindCopyObserve = (run) => {
    const previous = observing;
    observing = true;
    try {
        const kind = run();
        if(countingSide) counts[countingSide].push(kind);
        return kind;
    }
    finally {
        observing = previous;
    }
};

const witnessText = 'import {x} from "./x"; export {x};';
const helper = { name: 'module-kind-copy:witness', scoped: false, text: 'var __witness = "helper";' };
const moduleKinds = ['absent', 'CommonJS', 'ES2015', 'ES2022', 'ESNext', 'Node16', 'Preserve'];
const bundleModuleKinds = ['absent', 'None', ...moduleKinds.slice(1)];
const targets = ['absent', 'ES5', 'ES2015', 'ES2020', 'ES2022', 'ESNext'];

function optionsFor(api, moduleKind, target) {
    const options = {};
    if(moduleKind !== 'absent') options.module = api.ModuleKind[moduleKind];
    if(target !== 'absent') options.target = api.ScriptTarget[target];
    return options;
}

function printFile(api, options) {
    return api
        .createPrinter(options)
        .printFile(api.createSourceFile('witness.ts', witnessText, api.ScriptTarget.Latest, true));
}

// The printer reads moduleKind in one place, emitHelpers on a Bundle, where ModuleKind.None skips the bundle's helpers
// and leaves each file to print its own. A helper on the second of two files shows which ran: at the top, or between.
function printBundle(api, options) {
    const first = api.createSourceFile('first.ts', 'export const first = 1;', api.ScriptTarget.Latest, true);
    const second = api.createSourceFile('second.ts', 'export const second = 2;', api.ScriptTarget.Latest, true);
    api.addEmitHelper(second, helper);
    return api.createPrinter(options).printBundle(api.factory.createBundle([first, second]));
}

// The 90 value rows: the lane's 42, module absent, CommonJS, ES2015, ES2022, ESNext, Node16 and Preserve crossed with
// target absent, ES5, ES2015, ES2020, ES2022 and ESNext, through printFile; and the same crossing with ModuleKind.None
// added, 48 rows, through printBundle, the one output the module kind reaches.
function valueRows() {
    const rows = [];
    for(const moduleKind of moduleKinds) {
        for(const target of targets) {
            rows.push({
                name: `printFile/module=${moduleKind}/target=${target}`,
                run: (api) => printFile(api, optionsFor(api, moduleKind, target)),
            });
        }
    }
    for(const moduleKind of bundleModuleKinds) {
        for(const target of targets) {
            rows.push({
                name: `printBundle/module=${moduleKind}/target=${target}`,
                run: (api) => printBundle(api, optionsFor(api, moduleKind, target)),
            });
        }
    }
    return rows;
}

function digest(value) {
    const text = JSON.stringify(value);
    return { sha256: crypto.createHash('sha256').update(text).digest('hex'), bytes: Buffer.byteLength(text) };
}

function checkValues(before, after) {
    const rows = valueRows();
    assert.equal(rows.length, 90, 'the value rows number 90');
    const outputs = [];
    for(const row of rows) {
        const base = JSON.stringify(row.run(before.plain));
        const head = JSON.stringify(row.run(after.plain));
        assert.equal(head, base, 'value row ' + row.name + ': -after differs from -before');
        outputs.push(base);
        console.log(JSON.stringify({ row: row.name, ...digest(base) }));
    }
    pass('90 value rows, -before and -after identical, 0 counterexamples');

    // The same rows on the observed builds: the output is the plain build's, and the changed call is reached once per
    // printer, returning the same kind on both sides.
    rows.forEach((row, index) => {
        countingSide = 'before';
        const base = JSON.stringify(row.run(before.observed));
        countingSide = 'after';
        const head = JSON.stringify(row.run(after.observed));
        countingSide = undefined;
        assert.equal(base, outputs[index], 'counted row ' + row.name + ': the observed -before build differs');
        assert.equal(head, outputs[index], 'counted row ' + row.name + ': the observed -after build differs');
    });
    console.log(
        JSON.stringify({
            counts: { before: counts.before.length, after: counts.after.length },
            kinds: { before: digest(counts.before), after: digest(counts.after) },
        }),
    );
    assert.equal(counts.before.length, rows.length, 'createPrinter: the call is reached once per row on -before');
    assert.equal(counts.after.length, counts.before.length, 'createPrinter: reached as often on both sides');
    assert.deepEqual(counts.after, counts.before, 'createPrinter: the same module kind on both sides, row by row');
    pass('the changed call reached: createPrinter ' + counts.after.length + ' on each side, the same kind each time');
}

// Options whose two fields are getters, read inside the changed call alone: `module` is CommonJS or undefined, and
// `target` is ES2022 or, for a throwing row, throws when the call reads it.
function observeGetters(api, numeric, throwing) {
    const reads = [];
    const options = {};
    Object.defineProperty(options, 'module', {
        enumerable: true,
        configurable: true,
        get() {
            if(observing) reads.push('module');
            return numeric ? api.ModuleKind.CommonJS : undefined;
        },
    });
    Object.defineProperty(options, 'target', {
        enumerable: true,
        configurable: true,
        get() {
            if(observing) {
                reads.push('target');
                if(throwing) throw new Error('getter threw: target');
            }
            return api.ScriptTarget.ES2022;
        },
    });
    try {
        return { reads, output: printFile(api, options) };
    }
    catch(error) {
        return { reads, error: error.message };
    }
}

// Getter-backed options are outside the data-property contract. These rows record the one named difference: the
// fallback copy reads `target` once where upstream's target worker reads it twice; the numeric arm reads `module`
// twice on both sides and never `target`, so a throwing `target` goes unread there.
function checkGetters(before, after) {
    const rows = [
        {
            name: 'numeric module',
            numeric: true,
            throwing: false,
            before: ['module', 'module'],
            after: ['module', 'module'],
        },
        {
            name: 'fallback',
            numeric: false,
            throwing: false,
            before: ['module', 'target', 'target'],
            after: ['module', 'target'],
        },
        {
            name: 'numeric module with a throwing target',
            numeric: true,
            throwing: true,
            before: ['module', 'module'],
            after: ['module', 'module'],
        },
        {
            name: 'fallback with a throwing target',
            numeric: false,
            throwing: true,
            before: ['module', 'target'],
            after: ['module', 'target'],
        },
    ];
    for(const row of rows) {
        const observed = {};
        for(const [side, api] of [
            ['before', before.observed],
            ['after', after.observed],
        ]) {
            observed[side] = observeGetters(api, row.numeric, row.throwing);
            console.log(
                JSON.stringify({
                    row: row.name,
                    side,
                    reads: observed[side].reads,
                    error: observed[side].error ?? null,
                }),
            );
        }
        assert.deepEqual(observed.before.reads, row.before, row.name + ' reads on -before');
        assert.deepEqual(observed.after.reads, row.after, row.name + ' reads on -after');
        assert.equal(observed.after.error, observed.before.error, row.name + ' error on both sides');
        assert.equal(observed.after.output, observed.before.output, row.name + ' output on both sides');
        if(row.throwing) {
            assert.equal(
                observed.after.error,
                row.numeric ? undefined : 'getter threw: target',
                row.name + (row.numeric ? ' returns' : ' throws at the first target read'),
            );
        }
        pass(
            row.name +
                ': -before reads ' +
                row.before.join(', ') +
                ', -after ' +
                row.after.join(', ') +
                (row.throwing ? (row.numeric ? ', both return' : ', both throw') : ''),
        );
    }
}

// The output's shape, read from both snapshots by node: the one moduleKind statement in createPrinter's body.
function checkShape() {
    for(const side of ['before', 'after']) {
        const source = ts.createSourceFile(
            relative,
            show(side, relative).toString('utf8'),
            ts.ScriptTarget.Latest,
            true,
        );
        assert.deepEqual(source.parseDiagnostics, [], relative + ' parses on ' + side);
        const owners = source.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createPrinter' && node.body,
        );
        assert.equal(owners.length, 1, side + ': one createPrinter');
        const found = owners[0].body.statements.filter(
            (node) =>
                ts.isVariableStatement(node) &&
                node.declarationList.declarations.some(
                    (declaration) => declaration.name.getText(source) === 'moduleKind',
                ),
        );
        assert.equal(found.length, 1, side + ': one moduleKind statement in createPrinter');
        assert.equal(found[0].getText(source), statements[side], 'createPrinter moduleKind statement on ' + side);
    }
    pass('createPrinter reads `' + statements.before + '` on -before and the copy on -after');
}

try {
    checkAdapter();
    const before = build('before');
    const after = build('after');
    checkValues(before, after);
    checkGetters(before, after);
    checkShape();
}
finally {
    fs.rmSync(temp, { recursive: true, force: true });
}
