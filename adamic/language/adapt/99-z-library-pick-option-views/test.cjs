'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const { adapt } = require('./adapt.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
assert.equal(ts.version, '6.0.3');
const tree = path.resolve(process.argv[2]);
const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'pick-option-views-'));
const ref = 'refs/stage3/99-z-library-pick-option-views';
const files = ['watchPublic.ts', 'tsbuildPublic.ts', 'emitter.ts', 'watch.ts'].map((file) => 'src/compiler/' + file);
const adapterSites = [
    'watchPublic.ts:createWatchProgram:createWatchFactory',
    'tsbuildPublic.ts:createSolutionBuilderState:createWatchFactory',
    'emitter.ts:emitJsFileOrBundle:printSourceFileOrBundle',
    'watch.ts:createWatchFactory:extendedDiagnostics',
    'watch.ts:createWatchFactory:diagnostics',
    'emitter.ts:SourceMapOptions:inlineSourceMap',
];
const factoryFields = ['extendedDiagnostics', 'diagnostics'];
const emitterFields = ['sourceMap', 'inlineSourceMap', 'sourceRoot', 'mapRoot', 'extendedDiagnostics'];
// The three changed calls, by the function that holds each and its callee, with the fields each copy carries in order.
const callSites = [
    {
        owner: 'createWatchProgram',
        file: 'watchPublic',
        callee: 'createWatchFactory',
        fields: factoryFields,
        before: 'createWatchFactory(host, compilerOptions)',
        after:
            'createWatchFactory(host, { extendedDiagnostics: compilerOptions.extendedDiagnostics, ' +
            'diagnostics: compilerOptions.diagnostics })',
    },
    {
        owner: 'createSolutionBuilderState',
        file: 'tsbuildPublic',
        callee: 'createWatchFactory',
        fields: factoryFields,
        before: 'createWatchFactory<ResolvedConfigFileName>(hostWithWatch, options)',
        after:
            'createWatchFactory<ResolvedConfigFileName>(hostWithWatch, { extendedDiagnostics: options.extendedDiagnostics, ' +
            'diagnostics: options.diagnostics })',
    },
    {
        owner: 'emitJsFileOrBundle',
        file: 'emitter',
        callee: 'printSourceFileOrBundle',
        fields: emitterFields,
        before: 'printSourceFileOrBundle(jsFilePath, sourceMapFilePath, transform, printer, compilerOptions)',
        after:
            'printSourceFileOrBundle(jsFilePath, sourceMapFilePath, transform, printer, { ' +
            'sourceMap: compilerOptions.sourceMap, inlineSourceMap: compilerOptions.inlineSourceMap, ' +
            'sourceRoot: compilerOptions.sourceRoot, mapRoot: compilerOptions.mapRoot, ' +
            'extendedDiagnostics: compilerOptions.extendedDiagnostics })',
    },
];

function pass(label) {
    console.log('PASS ' + label);
}

function show(side, file) {
    return execFileSync('git', ['-C', tree, 'show', ref + '-' + side + ':' + file], { maxBuffer: 64 * 1024 * 1024 });
}

function write(root, contents) {
    files.forEach((file, index) => {
        const name = path.join(root, file);
        fs.mkdirSync(path.dirname(name), { recursive: true });
        fs.writeFileSync(name, contents[index]);
    });
}

function read(root) {
    return files.map((file) => fs.readFileSync(path.join(root, file)));
}

// The adapter's own rows, on its -before snapshot: the first application writes exactly the -after snapshot, a replay
// writes nothing, and each pinned site refuses a drifted input whole, with nothing written.
function checkAdapter() {
    const before = files.map((file) => show('before', file));
    const after = files.map((file) => show('after', file));
    const changed = execFileSync('git', ['-C', tree, 'diff', '--name-only', ref + '-before', ref + '-after'], {
        encoding: 'utf8',
    })
        .split('\n')
        .filter(Boolean)
        .sort();
    assert.deepEqual(changed, [...files].sort(), '-before and -after differ in the four files alone');
    pass('-before and -after differ in the four files alone');

    const root = path.join(temp, 'adapter');
    write(root, before);
    const first = adapt(root);
    assert.deepEqual(
        first.map((row) => row.site),
        adapterSites,
        'the adapter reports its six sites in order',
    );
    assert.ok(
        first.every((row) => row.edited),
        'the first application edits all six sites',
    );
    read(root).forEach((content, index) =>
        assert.ok(content.equals(after[index]), 'the first application writes ' + files[index] + ' as -after holds it'),
    );
    pass('the first application writes -after byte for byte');
    const second = adapt(root);
    assert.ok(second.length === 6 && second.every((row) => !row.edited), 'a replay edits nothing');
    read(root).forEach((content, index) =>
        assert.ok(content.equals(after[index]), 'a replay leaves ' + files[index] + ' as -after holds it'),
    );
    pass('a replay writes nothing');

    const drifts = [
        [
            0,
            'createWatchFactory(host, compilerOptions)',
            'createWatchFactory(host, getCompilerOptions())',
            /watchPublic\.ts:createWatchProgram:createWatchFactory: call text drift/,
        ],
        [
            1,
            'createWatchFactory<ResolvedConfigFileName>(hostWithWatch, options)',
            'createWatchFactory(hostWithWatch, options)',
            /tsbuildPublic\.ts:createSolutionBuilderState:createWatchFactory: call text drift/,
        ],
        [
            2,
            'printSourceFileOrBundle(jsFilePath, sourceMapFilePath, transform, printer, compilerOptions)',
            'printSourceFileOrBundle(jsFilePath, sourceMapFilePath, transform, printer, otherOptions)',
            /emitter\.ts:emitJsFileOrBundle:printSourceFileOrBundle: call text drift/,
        ],
        [
            3,
            'options: { extendedDiagnostics?: boolean;',
            'options: { extendedDiagnostics?: number;',
            /watch\.ts:createWatchFactory:extendedDiagnostics: text drift/,
        ],
        [
            3,
            'diagnostics?: boolean; }): WatchFactoryWithLog',
            'diagnostics?: number; }): WatchFactoryWithLog',
            /watch\.ts:createWatchFactory:diagnostics: text drift/,
        ],
        [
            2,
            'inlineSourceMap?: boolean;',
            'inlineSourceMap?: number;',
            /emitter\.ts:SourceMapOptions:inlineSourceMap: text drift/,
        ],
    ];
    for(const [index, text, drifted, refusal] of drifts) {
        const input = before.slice();
        const original = input[index].toString('utf8');
        assert.equal(original.split(text).length, 2, 'the drift text occurs once in -before ' + files[index]);
        input[index] = Buffer.from(original.replace(text, drifted));
        const drift = fs.mkdtempSync(path.join(temp, 'drift-'));
        write(drift, input);
        assert.throws(() => adapt(drift), refusal);
        read(drift).forEach((content, position) =>
            assert.ok(content.equals(input[position]), 'a refusal writes nothing to ' + files[position]),
        );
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

function callsAt(source, site) {
    const matches = [];
    function visit(node) {
        if(ts.isCallExpression(node) && calleeName(node.expression) === site.callee && ownerName(node) === site.owner) {
            matches.push(node);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    return matches;
}

// The built JavaScript of each changed call, wrapped so its argument evaluation and the callee run inside one observed
// scope, the same wrapper on both sides: it counts the calls and lets the getter rows record reads made there alone.
function instrument(directory) {
    for(const site of callSites) {
        const name = path.join(directory, site.file + '.js');
        let text = fs.readFileSync(name, 'utf8');
        const source = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
        const calls = callsAt(source, site);
        assert.equal(calls.length, 1, site.owner + ': one built call to ' + site.callee);
        const start = calls[0].getStart(source);
        const end = calls[0].end;
        text =
            text.slice(0, start) +
            'globalThis.__pickOptionViewsObserve(' +
            JSON.stringify(site.owner) +
            ', () => ' +
            text.slice(start, end) +
            ')' +
            text.slice(end);
        fs.writeFileSync(name, text);
    }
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

const counts = { before: {}, after: {} };
let countingSide;
let scope;
globalThis.__pickOptionViewsObserve = (site, run) => {
    if(countingSide) counts[countingSide][site] = (counts[countingSide][site] ?? 0) + 1;
    const previous = scope;
    scope = site;
    try {
        return run();
    }
    finally {
        scope = previous;
    }
};

const inputs = path.join(temp, 'inputs');
fs.mkdirSync(inputs);
const inputFile = path.join(inputs, 'input.ts');
const inputJson = path.join(inputs, 'input.json');
const inputConfig = path.join(inputs, 'tsconfig.json');
fs.writeFileSync(inputFile, 'export const answer = 42;\n');
fs.writeFileSync(inputJson, '{"answer":42}\n');
fs.writeFileSync(
    inputConfig,
    JSON.stringify({
        compilerOptions: { noLib: true, types: [], skipLibCheck: true, outDir: 'out' },
        files: ['input.ts'],
    }),
);
const baseOptions = () => ({
    noLib: true,
    types: [],
    skipLibCheck: true,
    incremental: true,
    outDir: path.join(inputs, 'out'),
});
const emitOptions = () => ({ ...baseOptions(), incremental: false, module: 1 });

// A directory watcher logs the milliseconds it took to add, which is time, never a value: the one part of a log line
// normalized before two sides compare.
function normalize(line) {
    return line.replace(/Elapsed:: [0-9.e+-]+ms/, 'Elapsed:: <ms>ms');
}

function watch(api, site, trace, options) {
    const logs = [];
    const system = {
        ...api.sys,
        write() {},
        writeFile() {},
        createDirectory() {},
        watchFile: () => ({ close() {} }),
        watchDirectory: () => ({ close() {} }),
        setTimeout: () => 0,
        clearTimeout() {},
        getCurrentDirectory: () => inputs,
    };
    if(site === 'watchPublic') {
        const host = api.createWatchCompilerHost(
            [inputFile],
            options,
            system,
            undefined,
            () => {},
            () => {},
        );
        host.trace = trace ? (line) => logs.push(normalize(line)) : undefined;
        api.createWatchProgram(host).close();
    }
    else {
        const host = api.createSolutionBuilderWithWatchHost(
            system,
            undefined,
            () => {},
            () => {},
            () => {},
        );
        host.trace = trace ? (line) => logs.push(normalize(line)) : undefined;
        api.createSolutionBuilderWithWatch(host, [inputConfig], options).build();
    }
    return logs;
}

function emit(api, options, input) {
    const host = api.createCompilerHost(options);
    host.getCurrentDirectory = () => inputs;
    const writes = [];
    const result = api
        .createProgram([input], options, host)
        .emit(undefined, (name, contents) => writes.push([path.basename(name), contents]));
    return { skipped: result.emitSkipped, writes };
}

// The 47 value rows: both watch copies under trace off and on, each of extendedDiagnostics and diagnostics absent,
// false or true (36 rows); each of the emitter copy's five fields absent and present (10 rows); and a JSON file, whose
// source map the callee declines (1 row).
function valueRows() {
    const rows = [];
    const values = [undefined, false, true];
    for(const site of ['watchPublic', 'tsbuildPublic']) {
        for(const trace of [false, true]) {
            for(const extended of values) {
                for(const diagnostics of values) {
                    rows.push({
                        name: `${site}/trace=${trace}/extended=${extended}/diagnostics=${diagnostics}`,
                        run: (api) => {
                            const options = site === 'watchPublic' ? baseOptions() : {};
                            if(extended !== undefined) options.extendedDiagnostics = extended;
                            if(diagnostics !== undefined) options.diagnostics = diagnostics;
                            return watch(api, site, trace, options);
                        },
                    });
                }
            }
        }
    }
    const examples = {
        sourceMap: true,
        inlineSourceMap: true,
        sourceRoot: '/sources',
        mapRoot: '/maps',
        extendedDiagnostics: true,
    };
    for(const field of emitterFields) {
        for(const present of [false, true]) {
            rows.push({
                name: `emitter/${field}/present=${present}`,
                run: (api) => {
                    const options = {
                        ...emitOptions(),
                        ...(field !== 'sourceMap' && field !== 'inlineSourceMap' ? { sourceMap: true } : {}),
                    };
                    if(present) options[field] = examples[field];
                    return emit(api, options, inputFile);
                },
            });
        }
    }
    rows.push({
        name: 'emitter/json',
        run: (api) => emit(api, { ...emitOptions(), resolveJsonModule: true, sourceMap: true }, inputJson),
    });
    return rows;
}

function digest(value) {
    const text = JSON.stringify(value);
    return { sha256: crypto.createHash('sha256').update(text).digest('hex'), bytes: Buffer.byteLength(text) };
}

function checkValues(before, after) {
    const rows = valueRows();
    assert.equal(rows.length, 47, 'the value rows number 47');
    const outputs = [];
    for(const row of rows) {
        const base = JSON.stringify(row.run(before.plain));
        const head = JSON.stringify(row.run(after.plain));
        assert.equal(head, base, 'value row ' + row.name + ': -after differs from -before');
        outputs.push(base);
        console.log(JSON.stringify({ row: row.name, ...digest(base) }));
    }
    pass('47 value rows, -before and -after identical, 0 counterexamples');

    // The same rows on the observed builds: the output is the plain build's, and each changed call is reached.
    rows.forEach((row, index) => {
        countingSide = 'before';
        const base = JSON.stringify(row.run(before.observed));
        countingSide = 'after';
        const head = JSON.stringify(row.run(after.observed));
        countingSide = undefined;
        assert.equal(base, outputs[index], 'counted row ' + row.name + ': the observed -before build differs');
        assert.equal(head, outputs[index], 'counted row ' + row.name + ': the observed -after build differs');
    });
    console.log(JSON.stringify({ counts }));
    for(const site of callSites) {
        assert.ok(counts.after[site.owner] > 0, site.owner + ': the changed call is reached');
        assert.equal(
            counts.after[site.owner],
            counts.before[site.owner],
            site.owner + ': reached as often on both sides',
        );
    }
    pass(
        'the changed calls reached: ' + callSites.map((site) => site.owner + ' ' + counts.after[site.owner]).join(', '),
    );
}

function optionsWithGetters(values, fields, site, reads, throws) {
    const options = { ...values };
    for(const field of fields) {
        Object.defineProperty(options, field, {
            enumerable: true,
            configurable: true,
            get() {
                if(scope === site) {
                    reads.push(field);
                    if(field === throws) throw new Error('getter threw: ' + field);
                }
                return values[field];
            },
        });
    }
    return options;
}

// Getter-backed options are outside the data-property contract. These rows record the one named difference: the copy
// reads its fields eagerly, once each, in literal order, where the callee upstream reads them conditionally.
function checkGetters(before, after) {
    for(const site of callSites) {
        const throwing = site.file === 'emitter' ? 'mapRoot' : 'diagnostics';
        for(const throws of [undefined, throwing]) {
            const observed = {};
            for(const [side, api] of [
                ['before', before.observed],
                ['after', after.observed],
            ]) {
                const reads = [];
                let result;
                try {
                    if(site.file === 'emitter') {
                        result = emit(
                            api,
                            optionsWithGetters(
                                { ...emitOptions(), sourceMap: true, sourceRoot: '/src' },
                                emitterFields,
                                site.owner,
                                reads,
                                throws,
                            ),
                            inputFile,
                        );
                    }
                    else {
                        result = watch(
                            api,
                            site.file,
                            true,
                            optionsWithGetters(
                                {
                                    ...(site.file === 'watchPublic' ? baseOptions() : {}),
                                    extendedDiagnostics: true,
                                    diagnostics: true,
                                },
                                factoryFields,
                                site.owner,
                                reads,
                                throws,
                            ),
                        );
                    }
                }
                catch(error) {
                    result = { error: error.message };
                }
                observed[side] = { reads, result };
                console.log(
                    JSON.stringify({
                        site: site.owner,
                        side,
                        throwingGetter: throws ?? null,
                        reads,
                        error: result.error ?? null,
                    }),
                );
            }
            const eager = throws ? site.fields.slice(0, site.fields.indexOf(throws) + 1) : site.fields;
            assert.deepEqual(observed.after.reads, eager, site.owner + ' eager reads on -after');
            if(throws)
                assert.equal(observed.after.result.error, 'getter threw: ' + throws, site.owner + ' copy throws');
            if(site.file !== 'emitter') {
                assert.deepEqual(
                    observed.before.reads,
                    ['extendedDiagnostics'],
                    site.owner + ' conditional reads on -before',
                );
            }
            else {
                assert.ok(
                    observed.before.reads.every((field) => emitterFields.includes(field)),
                    site.owner + ' -before reads only the five fields',
                );
            }
        }
        pass(site.owner + ': the copy reads ' + site.fields.join(', ') + ' eagerly, once each, in order');
    }
}

function sourceOf(side, file) {
    const name = 'src/compiler/' + file + '.ts';
    const source = ts.createSourceFile(name, show(side, name).toString('utf8'), ts.ScriptTarget.Latest, true);
    assert.deepEqual(source.parseDiagnostics, [], name + ' parses on ' + side);
    return source;
}

function propertyText(source, side, owner, property) {
    let members;
    if(owner === 'createWatchFactory') {
        const functions = source.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === owner,
        );
        assert.equal(functions.length, 1, side + ': one ' + owner);
        const parameter = functions[0].parameters.find((node) => node.name.getText(source) === 'options');
        assert.ok(
            parameter?.type && ts.isTypeLiteralNode(parameter.type),
            side + ': ' + owner + ' options type literal',
        );
        members = parameter.type.members;
    }
    else {
        const found = [];
        (function visit(node) {
            if(ts.isInterfaceDeclaration(node) && node.name.text === owner) found.push(node);
            ts.forEachChild(node, visit);
        })(source);
        assert.equal(found.length, 1, side + ': one ' + owner);
        members = found[0].members;
    }
    const matches = members.filter((node) => ts.isPropertySignature(node) && node.name.getText(source) === property);
    assert.equal(matches.length, 1, side + ': one ' + owner + ' ' + property);
    return matches[0].getText(source);
}

// The output's shape, read from both snapshots by node: each call's whole text, and the three property signatures.
function checkShape() {
    for(const site of callSites) {
        for(const side of ['before', 'after']) {
            const calls = callsAt(sourceOf(side, site.file), site);
            assert.equal(calls.length, 1, side + ': one call to ' + site.callee + ' in ' + site.owner);
            assert.equal(calls[0].getText(), site[side], site.owner + ' call text on ' + side);
        }
        pass(site.owner + ': the copy carries ' + site.fields.join(', ') + ' from the options it replaces');
    }
    const properties = [
        ['watch', 'createWatchFactory', 'extendedDiagnostics'],
        ['watch', 'createWatchFactory', 'diagnostics'],
        ['emitter', 'SourceMapOptions', 'inlineSourceMap'],
    ];
    for(const [file, owner, property] of properties) {
        const before = propertyText(sourceOf('before', file), 'before', owner, property);
        const after = propertyText(sourceOf('after', file), 'after', owner, property);
        assert.equal(before, property + '?: boolean;', owner + ' ' + property + ' on before');
        assert.equal(after, property + '?: boolean | undefined;', owner + ' ' + property + ' on after');
    }
    pass('the three optional properties read `?: boolean | undefined` on -after and `?: boolean` on -before');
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
