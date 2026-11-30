'use strict';
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const Module = require('node:module');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const {adapt, owner, hoist} = require('./adapt.cjs');
const [pin] = require('./owners.json');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/99-correctness-tsconfig-options-fresh';
const read = side => execFileSync('git', ['-C', tree, 'show', ref + '-' + side + ':' + pin.file], {encoding: 'utf8'});
let failures = 0;

function row(name, check) {
    try {
        const detail = check();
        console.log('PASS ' + name + (detail === undefined ? '' : ' ' + detail));
    } catch (error) {
        failures++;
        console.error('FAIL ' + name + ': ' + error.message);
    }
}

// The hoist as an after text has it: `const compilerOptions: CompilerOptions = {...}` right before config, config
// opening with the shorthand `compilerOptions`, and assign writing the local.
function shape(after) {
    assert(hoist(pin.before) === after, 'the after text is not the hoisted before text');
    const source = ts.createSourceFile('owner.ts', after, ts.ScriptTarget.Latest, true);
    const body = source.statements[0].body.statements;
    const index = body.findIndex(statement => ts.isVariableStatement(statement) &&
        statement.declarationList.declarations[0].name.getText(source) === 'config');
    const local = body[index - 1]?.declarationList?.declarations[0];
    assert(local && local.name.getText(source) === 'compilerOptions' && local.type?.getText(source) === 'CompilerOptions' &&
        ts.isObjectLiteralExpression(local.initializer), 'no hoisted compilerOptions literal before config');
    const [first] = body[index].declarationList.declarations[0].initializer.properties;
    assert(ts.isShorthandPropertyAssignment(first) && first.name.text === 'compilerOptions', 'config does not open with the local');
    assert.equal(after.split('assign(compilerOptions, ').length, 2, 'assign does not write the local');
}

// Stock tsc 6.0.3's own bundle, and the same bundle with convertToTSConfig's emitted literal hoisted the way the
// adapted source hoists it, each loaded as its own module instance.
const bundlePath = require.resolve('typescript');
const bundle = fs.readFileSync(bundlePath, 'utf8');
function load(text, label) {
    const loaded = new Module(bundlePath + '#' + label, module);
    loaded.filename = bundlePath;
    loaded.paths = Module._nodeModulePaths(path.dirname(bundlePath));
    loaded._compile(text, bundlePath);
    return loaded.exports;
}
function hoistBundle(text) {
    const marker = '\nfunction convertToTSConfig(';
    const start = text.indexOf(marker);
    assert(start > 0 && text.indexOf(marker, start + 1) === -1, 'expected one emitted convertToTSConfig');
    const end = text.indexOf('\n}\n', start);
    let body = text.slice(start, end);
    const head = '  const config = {\n    compilerOptions: {\n';
    const close = '\n    },\n    watchOptions: ';
    assert.equal(body.split(head).length, 2, 'emitted config head');
    const at = body.indexOf(head), to = body.indexOf(close, at);
    assert(to > at, 'emitted literal close');
    const members = body.slice(at + head.length, to).split('\n');
    assert(members.every(line => line.startsWith('      ')), 'emitted literal indentation');
    body = body.slice(0, at) + '  const compilerOptions = {\n' + members.map(line => line.slice(2)).join('\n') +
        '\n  };\n  const config = {\n    compilerOptions,\n    watchOptions: ' + body.slice(to + close.length);
    assert.equal(body.split('assign(config.compilerOptions, ').length, 2, 'emitted assign');
    body = body.replace('assign(config.compilerOptions, ', 'assign(compilerOptions, ');
    return text.slice(0, start) + body + text.slice(end);
}
const stock = load(bundle, 'stock');
const adapted = load(hoistBundle(bundle), 'adapted');

function host(files) {
    return {
        useCaseSensitiveFileNames: true,
        getCurrentDirectory: () => '/p',
        fileExists: name => files.has(name),
        readFile: name => files.get(name),
        readDirectory: () => [...files.keys()].filter(name => name.endsWith('.ts')),
    };
}
function converted(instance, json, existingOptions) {
    const files = new Map([['/p/tsconfig.json', JSON.stringify(json)], ['/p/a.ts', 'export {};\n']]);
    const parsed = instance.parseJsonConfigFileContent(json, host(files), '/p', existingOptions, '/p/tsconfig.json');
    return instance.convertToTSConfig(parsed, '/p/tsconfig.json', host(files));
}
const inputs = [
    ['implied options from module nodenext', {compilerOptions: {module: 'nodenext', strict: true}}],
    ['no implied options', {compilerOptions: {noEmit: true}}],
    ['paths and watch options', {compilerOptions: {module: 'preserve', paths: {'@/*': ['./src/*']}}, watchOptions: {watchFile: 'usefsevents'}}],
    ['existingOptions carrying kind', {compilerOptions: {module: 'nodenext'}}, {kind: 7, strict: true}],
];
function witness(name, json, existingOptions) {
    const before = converted(stock, json, existingOptions && {...existingOptions});
    const after = converted(adapted, json, existingOptions && {...existingOptions});
    assert.deepEqual(Reflect.ownKeys(after), Reflect.ownKeys(before), name + ': config key order');
    assert.deepEqual(Reflect.ownKeys(after.compilerOptions), Reflect.ownKeys(before.compilerOptions), name + ': compilerOptions key order');
    assert.equal(Object.getPrototypeOf(after.compilerOptions), Object.prototype, name + ': compilerOptions prototype');
    assert.deepStrictEqual(after, before, name + ': config');
    return `${Reflect.ownKeys(before.compilerOptions).length} compilerOptions keys`;
}

function checks(after) {
    return [
        ['shape: compilerOptions hoisted to a fresh local', () => shape(after)],
        ...inputs.map(([name, json, existing]) => ['witness ' + name, () => witness(name, json, existing)]),
    ];
}

const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-tsconfig-options-'));
const target = path.join(scratch, pin.file);
try {
    for (const [name, check] of checks(pin.after)) row(name, check);

    // The wrong version: the literal left inline, assign still writing config.compilerOptions. It must turn exactly
    // the shape row red, since an unhoisted literal emits stock's JavaScript.
    row('wrong version literal not hoisted', () => {
        const red = checks(pin.before).filter(([, check]) => {
            try { check(); return false; } catch { return true; }
        }).map(([name]) => name);
        assert.deepEqual(red, ['shape: compilerOptions hoisted to a fresh local'], 'red at ' + (red.join(', ') || 'no row'));
    });

    const before = read('before');
    const after = read('after');
    fs.mkdirSync(path.dirname(target), {recursive: true});
    row('snapshots hold the pinned owners', () => {
        assert(owner(before) === pin.before, 'before snapshot owner differs from the pin');
        assert(owner(after) === pin.after, 'after snapshot owner differs from the pin');
    });
    row('control writes exact after snapshot and replay does not write', () => {
        fs.writeFileSync(target, before);
        assert.equal(adapt(scratch).writes, 1, 'expected one write');
        assert(fs.readFileSync(target, 'utf8') === after, 'unexpected output bytes');
        assert.equal(adapt(scratch).writes, 0, 'expected replay to write nothing');
        assert(fs.readFileSync(target, 'utf8') === after, 'unexpected replay bytes');
    });

    const drift = /drift or half-adapted owner/;
    const newline = before.includes('\r\n') ? '\r\n' : '\n';
    const halfHoisted = pin.after.replace('assign(compilerOptions, ', 'assign(config.compilerOptions, ');
    const cases = [
        ['owner changed away from site', before.replace(pin.before, () => pin.before.replace('export function', 'export  function')), drift],
        ['literal member changed', before.replace(pin.before, () => pin.before.replace('showConfig: undefined,', 'showConfig: false,')), drift],
        ['half-adapted, hoisted literal with assign on config.compilerOptions', before.replace(pin.before, () => halfHoisted), drift],
        ['duplicate convertToTSConfig', before + newline + pin.before + newline, /missing or duplicate owner/],
        ['bare carriage return', before + '\r', /bare CR/],
        ['mixed line endings', before + (newline === '\n' ? '\r\n' : '\n'), /mixed line endings/],
    ];
    for (const [name, text, message] of cases) {
        row('refuses ' + name, () => {
            assert(text !== before, 'fixture did not change its input');
            fs.writeFileSync(target, text);
            assert.throws(() => adapt(scratch), message);
            assert(fs.readFileSync(target, 'utf8') === text, 'refusal wrote commandLineParser.ts');
        });
    }

    row('public declaration emit unchanged', () => {
        const emit = text => ts.transpileDeclaration(text, {fileName: pin.file, compilerOptions: {stripInternal: true}}).outputText;
        const declarations = emit(before);
        assert(declarations.length > 0 && declarations === emit(after), 'public declaration bytes changed');
    });
} finally {
    fs.rmSync(scratch, {recursive: true, force: true});
}
process.exitCode = Number(failures !== 0);
