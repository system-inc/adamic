#!/usr/bin/env node
'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
assert.equal(ts.version, '6.0.3');
const tree = path.resolve(process.argv[2]);
const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'json-empty-root-'));
const ref = 'refs/stage3/99-library-json-empty-root';
const relative = 'src/compiler/commandLineParser.ts';
const adapter = path.join(__dirname, 'adapt.cjs');
// The guard on each side, read by node in the shape rows, as the adapter writes it (adapt.cjs:19 to :32).
const guards = {
    before: ['if (!rootExpression) {', '        return returnValue ? {} : undefined;', '    }'].join('\r\n'),
    after: [
        'if (!rootExpression) {',
        '        if (returnValue) {',
        '            const emptyRoot: AdamicJsonRecoveryObject = {};',
        '            return emptyRoot;',
        '        }',
        '        return undefined;',
        '    }',
    ].join('\r\n'),
};
// The guard's variable declarations on each side, as [name, annotation, initializer].
const declarations = {
    before: [],
    after: [['emptyRoot', 'AdamicJsonRecoveryObject', '{}']],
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
    assert.deepEqual(changed, [relative], '-before and -after differ in commandLineParser.ts alone');
    pass('-before and -after differ in commandLineParser.ts alone');

    const root = path.join(temp, 'adapter');
    const file = path.join(root, relative);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, before);
    const first = adapt(root);
    assert.equal(first.status, 0, 'the first application exits 0: ' + first.stderr);
    assert.equal(JSON.parse(first.stdout).edits[0].edited, true, 'the first application edits the guard');
    assert.ok(
        fs.readFileSync(file).equals(after),
        'the first application writes commandLineParser.ts as -after holds it',
    );
    pass('the first application writes -after byte for byte');
    const written = fs.statSync(file, { bigint: true }).mtimeNs;
    const second = adapt(root);
    assert.equal(second.status, 0, 'a replay exits 0: ' + second.stderr);
    assert.equal(JSON.parse(second.stdout).edits[0].edited, false, 'a replay edits nothing');
    assert.ok(fs.readFileSync(file).equals(after), 'a replay leaves commandLineParser.ts as -after holds it');
    assert.equal(fs.statSync(file, { bigint: true }).mtimeNs, written, 'a replay does not write commandLineParser.ts');
    pass('a replay writes nothing');

    const text = before.toString('utf8');
    const eol = '\r\n';
    const drifts = [
        [
            'the owner renamed',
            'function convertToJson(',
            'function driftedConvertToJson(',
            /expected one convertToJson function body, found 0/,
        ],
        [
            'a second guard',
            guards.before,
            guards.before + eol + '    ' + guards.before,
            /expected one !rootExpression guard in convertToJson, found 2/,
        ],
        [
            'a statement before the guard',
            guards.before,
            'rootExpression;' + eol + '    ' + guards.before,
            /!rootExpression is no longer the first statement in convertToJson/,
        ],
        [
            'a changed initializer',
            guards.before,
            guards.before.replace('{}', '{ changed: true }'),
            /unexpected !rootExpression guard in convertToJson: "if \(!rootExpression\) \{\\r\\n {8}return returnValue \? \{ changed/,
        ],
        [
            'another edited spelling',
            guards.before,
            guards.after.replace(': AdamicJsonRecoveryObject', ''),
            /unexpected !rootExpression guard in convertToJson: "if \(!rootExpression\) \{\\r\\n {8}if \(returnValue\)/,
        ],
        [
            'emptyRoot already bound',
            guards.before,
            guards.before + eol + '    const emptyRoot = 0;',
            /emptyRoot already occurs in convertToJson/,
        ],
    ];
    for(const [label, from, to, refusal] of drifts) {
        assert.equal(text.split(from).length, 2, 'the drift text occurs once in -before commandLineParser.ts');
        const input = Buffer.from(text.replace(from, () => to));
        const drift = fs.mkdtempSync(path.join(temp, 'drift-'));
        const name = path.join(drift, relative);
        fs.mkdirSync(path.dirname(name), { recursive: true });
        fs.writeFileSync(name, input);
        const result = adapt(drift);
        assert.equal(result.status, 1, 'a drifted input exits 1: ' + refusal.source);
        assert.match(result.stderr, refusal);
        assert.ok(fs.readFileSync(name).equals(input), 'a refusal writes nothing to commandLineParser.ts');
        pass('refused whole with nothing written: ' + label);
    }
}

// The one convertToJson with a body, and its first statement, the `!rootExpression` guard, in TypeScript or in the
// built JavaScript alike.
function guardOf(source, label) {
    const owners = [];
    function visit(node) {
        if(ts.isFunctionDeclaration(node) && node.name?.text === 'convertToJson' && node.body) owners.push(node);
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(owners.length, 1, label + ': one convertToJson with a body');
    const guard = owners[0].body.statements[0];
    assert.ok(
        guard &&
            ts.isIfStatement(guard) &&
            ts.isBlock(guard.thenStatement) &&
            guard.expression.getText(source) === '!rootExpression',
        label + ': convertToJson opens on its guard block',
    );
    return guard;
}

// The built guard, the same wrapper on both sides: a reach call at the top of its block records which arm
// `returnValue` takes, and every object literal inside the guard is handed through an allocation call, so the count
// rows see each object the guard makes and on which arm.
function instrument(directory) {
    const name = path.join(directory, 'commandLineParser.js');
    const text = fs.readFileSync(name, 'utf8');
    const source = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
    const guard = guardOf(source, 'built commandLineParser.js');
    const edits = [
        { at: guard.thenStatement.getStart(source) + 1, text: ' globalThis.__jsonEmptyRootReach(returnValue);' },
    ];
    function literals(node) {
        if(ts.isObjectLiteralExpression(node)) {
            edits.push({ at: node.getStart(source), text: 'globalThis.__jsonEmptyRootAllocate(' });
            edits.push({ at: node.end, text: ')' });
        }
        ts.forEachChild(node, literals);
    }
    literals(guard);
    assert.ok(edits.length >= 3, 'built commandLineParser.js: the guard makes an object literal');
    let output = text;
    for(const edit of edits.sort((left, right) => right.at - left.at)) {
        output = output.slice(0, edit.at) + edit.text + output.slice(edit.at);
    }
    fs.writeFileSync(name, output);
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

// The count of one row while it runs on an observed build: reaches of the guard's block by arm, and the objects made
// inside it by the arm that made them.
let counting;
let arm;
globalThis.__jsonEmptyRootReach = (returnValue) => {
    arm = returnValue ? 'True' : 'False';
    if(counting) counting['reached' + arm] += 1;
};
globalThis.__jsonEmptyRootAllocate = (value) => {
    if(counting) counting['allocated' + arm] += 1;
    return value;
};

// A value as the rows compare it: an absent value marked so JSON keeps it, a primitive as itself, and an object by its
// JSON, prototype, own keys and whether it is extensible or frozen, so a shared, frozen or foreign object differs from a
// fresh literal even where its JSON does not.
function describe(value) {
    if(value === undefined) return { undefined: true };
    if(value === null || typeof value !== 'object') return { value };
    const prototype = Object.getPrototypeOf(value);
    return {
        json: JSON.stringify(value),
        prototype:
            prototype === Object.prototype
                ? 'Object.prototype'
                : prototype === Array.prototype
                  ? 'Array.prototype'
                  : prototype === null
                    ? 'null'
                    : 'other',
        ownKeys: Reflect.ownKeys(value).map(String),
        extensible: Object.isExtensible(value),
        frozen: Object.isFrozen(value),
    };
}

// A row's output as text. A diagnostic's file is a source file, whose diagnostics point back at it: it is kept by name.
function serialize(output) {
    return JSON.stringify(output, (key, value) => {
        if(value === undefined) return { undefined: true };
        if(key === 'file' && value && typeof value === 'object') return { fileName: value.fileName };
        return value;
    });
}

// Two calls, then a write into the first and a third call: upstream makes a fresh object each time.
function identity(call) {
    const first = call();
    const second = call();
    const shapes = { first: describe(first), second: describe(second), distinct: first !== second };
    if(first && typeof first === 'object') first.written = true;
    return { ...shapes, thirdAfterWrite: describe(call()) };
}

// No root (empty, blank, comments, an unterminated comment) and a present root (an object, an array, a number, an
// object whose key is unquoted), each through the three true callers' public doors, the parse alone, and the false
// caller's two doors, createSourceFile of a .json name and of any name with ScriptKind.JSON.
const inputs = {
    empty: '',
    spaces: '   ',
    newlines: '\r\n\n',
    comment: '// comment',
    blockComment: '/* comment */',
    unterminatedComment: '/* open',
    object: '{"a": 1}',
    array: '[{"b": 2}]',
    number: '42',
    unquotedKey: '{a: 1}',
};

const methods = {
    convertToObject: (api, input) => {
        const file = api.parseJsonText('a.json', input);
        const errors = [];
        const value = api.convertToObject(file, errors);
        return { value: describe(value), errors, parseDiagnostics: file.parseDiagnostics };
    },
    parseConfigFileTextToJson: (api, input) => {
        const result = api.parseConfigFileTextToJson('tsconfig.json', input);
        return { config: describe(result.config), error: result.error };
    },
    readConfigFile: (api, input) => {
        const result = api.readConfigFile('tsconfig.json', () => input);
        return { config: describe(result.config), error: result.error };
    },
    parseJsonText: (api, input) => {
        const file = api.parseJsonText('a.json', input);
        return { statements: file.statements.length, parseDiagnostics: file.parseDiagnostics };
    },
    createSourceFile: (api, input) => {
        const file = api.createSourceFile('a.json', input, api.ScriptTarget.JSON);
        return {
            statements: file.statements.length,
            scriptKind: file.scriptKind,
            parseDiagnostics: file.parseDiagnostics,
        };
    },
    'createSourceFile ScriptKind.JSON': (api, input) => {
        const file = api.createSourceFile('a.config', input, api.ScriptTarget.Latest, true, api.ScriptKind.JSON);
        return {
            statements: file.statements.length,
            scriptKind: file.scriptKind,
            parseDiagnostics: file.parseDiagnostics,
        };
    },
};

function direct(api, returnValue) {
    const file = api.parseJsonText('a.json', '');
    const diagnostics = [];
    const value = api.convertToJson(
        file,
        file.statements[0]?.expression,
        (diagnostic) => diagnostics.push(diagnostic),
        returnValue,
        undefined,
    );
    return { value: describe(value), diagnostics };
}

// The 67 value rows: the ten inputs through the six doors, an unreadable config file, convertToJson called directly
// with no root on each arm, and four identity rows. They hold the lane's 12 witness rows.
function valueRows() {
    const rows = [];
    for(const [method, run] of Object.entries(methods)) {
        for(const [label, input] of Object.entries(inputs)) {
            rows.push({ name: method + '/' + label, run: (api) => run(api, input) });
        }
    }
    rows.push({
        name: 'readConfigFile/unreadable',
        run: (api) => {
            const result = api.readConfigFile('tsconfig.json', () => undefined);
            return { config: describe(result.config), error: result.error };
        },
    });
    rows.push({ name: 'convertToJson/returnValue=false', run: (api) => direct(api, false) });
    rows.push({ name: 'convertToJson/returnValue=true', run: (api) => direct(api, true) });
    rows.push({
        name: 'identity/convertToObject',
        run: (api) => {
            const file = api.parseJsonText('a.json', '');
            return identity(() => api.convertToObject(file, []));
        },
    });
    rows.push({
        name: 'identity/parseConfigFileTextToJson',
        run: (api) => identity(() => api.parseConfigFileTextToJson('tsconfig.json', '').config),
    });
    rows.push({
        name: 'identity/readConfigFile',
        run: (api) => identity(() => api.readConfigFile('tsconfig.json', () => '').config),
    });
    rows.push({
        name: 'identity/convertToJson',
        run: (api) => {
            const file = api.parseJsonText('a.json', '');
            return identity(() => api.convertToJson(file, undefined, () => {}, true, undefined));
        },
    });
    return rows;
}

function checkValues(before, after) {
    const rows = valueRows();
    assert.equal(rows.length, 67, 'the value rows number 67');
    const outputs = [];
    for(const row of rows) {
        const base = serialize(row.run(before.plain));
        const head = serialize(row.run(after.plain));
        assert.equal(head, base, 'value row ' + row.name + ': -after differs from -before');
        outputs.push(base);
        console.log(JSON.stringify({ row: row.name, output: JSON.parse(base) }));
    }
    pass('67 value rows, -before and -after identical, 0 counterexamples');
    return { rows, outputs };
}

// The same rows on the observed builds: the output is the plain build's, and the guard's block is reached on each arm
// and makes objects as often, row by row, on both sides.
function checkCounts(before, after, values) {
    const counts = { before: [], after: [] };
    values.rows.forEach((row, index) => {
        for(const [side, build] of [
            ['before', before],
            ['after', after],
        ]) {
            counting = { reachedTrue: 0, reachedFalse: 0, allocatedTrue: 0, allocatedFalse: 0 };
            const output = serialize(row.run(build.observed));
            counts[side].push(counting);
            counting = undefined;
            assert.equal(
                output,
                values.outputs[index],
                'counted row ' + row.name + ': the observed -' + side + ' build differs',
            );
        }
    });
    const totals = {};
    for(const side of ['before', 'after']) {
        totals[side] = { reachedTrue: 0, reachedFalse: 0, allocatedTrue: 0, allocatedFalse: 0 };
        for(const record of counts[side]) {
            for(const key of Object.keys(record)) totals[side][key] += record[key];
        }
    }
    console.log(JSON.stringify({ counts: totals }));
    assert.ok(totals.before.reachedTrue > 0, 'convertToJson: the true arm is reached on -before');
    assert.ok(totals.before.reachedFalse > 0, 'convertToJson: the false arm is reached on -before');
    counts.before.forEach((record, index) => {
        assert.equal(
            record.allocatedTrue,
            record.reachedTrue,
            'count row ' + values.rows[index].name + ': -before makes one object per true reach',
        );
        assert.equal(
            record.allocatedFalse,
            0,
            'count row ' + values.rows[index].name + ': -before makes none on false',
        );
    });
    values.rows.forEach((row, index) => {
        assert.deepEqual(
            counts.after[index],
            counts.before[index],
            'count row ' + row.name + ': -after differs from -before',
        );
    });
    pass(
        'the changed branch reached: returnValue true ' +
            totals.after.reachedTrue +
            ' and false ' +
            totals.after.reachedFalse +
            ' times on each side, row by row, one fresh object per true reach and none on false',
    );
}

// The output's shape, read from both snapshots by node: the guard's declarations, then its whole text.
function checkShape() {
    const found = {};
    for(const side of ['before', 'after']) {
        const source = ts.createSourceFile(
            relative,
            show(side, relative).toString('utf8'),
            ts.ScriptTarget.Latest,
            true,
        );
        assert.deepEqual(source.parseDiagnostics, [], relative + ' parses on ' + side);
        const guard = guardOf(source, side);
        const declared = [];
        function visit(node) {
            if(ts.isVariableDeclaration(node)) {
                declared.push([
                    node.name.getText(source),
                    node.type ? node.type.getText(source) : null,
                    node.initializer ? node.initializer.getText(source) : null,
                ]);
            }
            ts.forEachChild(node, visit);
        }
        visit(guard);
        assert.deepEqual(declared, declarations[side], 'convertToJson guard declarations on ' + side);
        found[side] = { source, guard };
    }
    pass('the guard declares `const emptyRoot: AdamicJsonRecoveryObject = {}` on -after and nothing on -before');
    for(const side of ['before', 'after']) {
        assert.equal(found[side].guard.getText(found[side].source), guards[side], 'convertToJson guard on ' + side);
    }
    pass('convertToJson opens on `return returnValue ? {} : undefined;` on -before and the annotated branch on -after');
}

try {
    checkAdapter();
    const before = build('before');
    const after = build('after');
    const values = checkValues(before, after);
    checkCounts(before, after, values);
    checkShape();
}
finally {
    fs.rmSync(temp, { recursive: true, force: true });
}
