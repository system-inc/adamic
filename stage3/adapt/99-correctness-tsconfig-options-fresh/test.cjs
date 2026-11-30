'use strict';
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const Module = require('node:module');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const {adapt, owner, original, adapted} = require('./adapt.cjs');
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

// The owner's one assign statement, from an owner text.
function assignStatement(text) {
    const source = ts.createSourceFile('owner.ts', text, ts.ScriptTarget.Latest, true);
    const found = [];
    (function visit(node) {
        if (ts.isExpressionStatement(node) && node.getText(source).includes('assign')) found.push(node);
        ts.forEachChild(node, visit);
    })(source);
    assert.equal(found.length, 1, 'expected one assign statement');
    return {statement: found[0], source};
}

// The call writes a fresh {} and its result is put back on config.compilerOptions, with the literal as the first copied
// bag, and nothing else in the owner changed.
function shape(after) {
    const {statement, source} = assignStatement(after);
    const write = statement.expression;
    assert(ts.isBinaryExpression(write) && write.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
        write.left.getText(source) === 'config.compilerOptions', 'config.compilerOptions is not reassigned');
    const call = write.right;
    assert(ts.isCallExpression(call) && call.expression.getText(source) === 'assign', 'the right side is not assign');
    assert.equal(call.typeArguments?.map(type => type.getText(source)).join(), 'CompilerOptions', 'assign type argument');
    const [target, literal] = call.arguments;
    assert(ts.isObjectLiteralExpression(target) && target.properties.length === 0, 'assign does not write a fresh {}');
    assert.equal(literal?.getText(source), 'config.compilerOptions', 'the literal is not the first copied bag');
    assert(pin.before.replace(original, () => statement.getText(source)) === after, 'more than the assign statement changed');
}

// Stock tsc 6.0.3's own bundle, and the same bundle with the owner's emitted assign statement replaced by the version's
// statement as tsc emits it, each loaded as its own module instance.
const bundlePath = require.resolve('typescript');
const bundle = fs.readFileSync(bundlePath, 'utf8');
function load(text, label) {
    const loaded = new Module(bundlePath + '#' + label, module);
    loaded.filename = bundlePath;
    loaded.paths = Module._nodeModulePaths(path.dirname(bundlePath));
    loaded._compile(text, bundlePath);
    return loaded.exports;
}
// A statement's emitted lines, transpiled inside a function wrapper and taken whole.
function emitted(statement) {
    const output = ts.transpileModule('function site() {\n' + statement + '\n}\n',
        {compilerOptions: {target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext}}).outputText.split('\n');
    const open = output.findIndex(line => line.startsWith('function site() {'));
    const close = output.lastIndexOf('}');
    assert(open >= 0 && close > open, 'no emitted wrapper for ' + statement);
    const lines = output.slice(open + 1, close).filter(line => line.trim());
    assert(lines.length > 0, 'nothing emitted for ' + statement);
    return lines;
}
const indentation = line => line.slice(0, line.length - line.trimStart().length);
// The one run of bundle lines whose text, each line's leading whitespace normalized away, is the statement's.
function place(lines, statement) {
    const target = statement.map(line => line.trim()).join(' ');
    const matches = [];
    for (let at = 0; at < lines.length; at++) {
        const first = lines[at].trim();
        if (!first || !target.startsWith(first)) continue;
        let text = first, to = at;
        while (text.length < target.length && to + 1 < lines.length) text += ' ' + lines[++to].trim();
        if (text === target) matches.push({at, to});
    }
    return matches;
}
function adaptedBundle(after) {
    const lines = bundle.split('\n');
    const matches = place(lines, emitted(original));
    assert.equal(matches.length, 1, `stock's emitted assign statement: ${matches.length} matches`);
    const {statement, source} = assignStatement(after);
    const replacement = emitted(statement.getText(source));
    const base = indentation(replacement[0]);
    assert(replacement.every(line => line.startsWith(base)), 'emitted indentation');
    const indent = indentation(lines[matches[0].at]);
    lines.splice(matches[0].at, matches[0].to - matches[0].at + 1, ...replacement.map(line => indent + line.slice(base.length)));
    return lines.join('\n');
}
const stock = load(bundle, 'stock');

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
// The ten keys the literal clears with an explicit undefined, own keys of the result in stock.
const cleared = ['showConfig', 'configFile', 'configFilePath', 'help', 'init', 'listFiles', 'listEmittedFiles', 'project', 'build', 'version'];

function checks(after) {
    let instance;
    const adaptedInstance = () => instance ??= load(adaptedBundle(after), 'adapted');
    const pair = (json, existingOptions) => [
        converted(stock, json, existingOptions && {...existingOptions}),
        converted(adaptedInstance(), json, existingOptions && {...existingOptions}),
    ];
    return [
        ['shape: config.compilerOptions reassigned from assign into a fresh {}', () => shape(after)],
        ...inputs.map(([name, json, existing]) => ['witness ' + name, () => {
            const [before, result] = pair(json, existing);
            assert.deepEqual(Reflect.ownKeys(result), Reflect.ownKeys(before), name + ': config key order');
            assert.deepEqual(Reflect.ownKeys(result.compilerOptions), Reflect.ownKeys(before.compilerOptions), name + ': compilerOptions key order');
            assert.equal(Object.getPrototypeOf(result.compilerOptions), Object.prototype, name + ': compilerOptions prototype');
            assert.deepStrictEqual(result, before, name + ': config');
            return `${Reflect.ownKeys(before.compilerOptions).length} compilerOptions keys`;
        }]),
        ['key order: the cleared undefined keys, then the implied options', () => {
            const [before, result] = pair(inputs[0][1]);
            for (const value of [before, result]) {
                assert.equal(Reflect.ownKeys(value)[0], 'compilerOptions', 'compilerOptions is config\'s first key');
                for (const key of cleared) {
                    assert(Object.hasOwn(value.compilerOptions, key) && value.compilerOptions[key] === undefined, key + ' is an own undefined key');
                }
            }
            const keys = Reflect.ownKeys(before.compilerOptions);
            assert(keys.length > keys.indexOf('version') + 1, 'the case has implied options after the cleared keys');
            assert.deepEqual(Reflect.ownKeys(result.compilerOptions), keys, 'compilerOptions key order');
            assert.deepEqual(Reflect.ownKeys(result), Reflect.ownKeys(before), 'config key order');
            return keys.join(',');
        }],
    ];
}

const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-tsconfig-options-'));
const target = path.join(scratch, pin.file);
try {
    for (const [name, check] of checks(pin.after)) row(name, check);

    // Wrong versions of the after text, each green only when exactly its named rows turn red.
    const names = checks(pin.after).map(([name]) => name);
    const dropped = 'config.compilerOptions = assign<CompilerOptions>({}, optionMapToObject(serializeCompilerOptions(impliedCompilerOptions, pathOptions)));';
    const wrong = [
        ['in-place assign left', pin.before, [names[0]]],
        ['a fresh copy that drops the literal\'s keys', pin.after.replace(adapted, () => dropped), names],
    ];
    for (const [name, version, red] of wrong) {
        row('wrong version ' + name, () => {
            assert.notEqual(version, pin.after, 'the wrong version did not change the after text');
            const actual = checks(version).filter(([, check]) => {
                try { check(); return false; } catch { return true; }
            }).map(([name]) => name);
            assert.deepEqual(actual, red, 'red at ' + (actual.join(', ') || 'no row'));
        });
    }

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
    const halfAdapted = pin.after.replace(adapted, () => 'config.compilerOptions = assign(config.compilerOptions, optionMapToObject(serializeCompilerOptions(impliedCompilerOptions, pathOptions)));');
    const cases = [
        ['owner changed away from site', before.replace(pin.before, () => pin.before.replace('export function', 'export  function')), drift],
        ['literal member changed', before.replace(pin.before, () => pin.before.replace('showConfig: undefined,', 'showConfig: false,')), drift],
        ['half-adapted, reassigned but still in place', before.replace(pin.before, () => halfAdapted), drift],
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
