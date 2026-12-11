'use strict';
// #db79g62, Adamic's Nov 30 ruling: parseConfig's three assign sites write fresh targets. This test reads rule 17's
// after text, checks its shape, and runs stock tsc 6.0.3's own bundle against the same bundle with those three emitted
// statements taken from the rule, on real configs. Run from the repository root:
//     NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/52-json-values/test.cjs
const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const Module = require('node:module');
const path = require('node:path');
const ts = require('typescript');
const rules = require('./rules.json');

assert.equal(ts.version, '6.0.3');
const rule = rules.find((row) => row.owner === 'parseConfig' && row.file === 'src/compiler/commandLineParser.ts');
assert(rule, 'rule 17, parseConfig');
let failures = 0;
function row(name, check) {
    try {
        const detail = check();
        console.log('PASS ' + name + (detail === undefined ? '' : ' ' + detail));
    }
    catch(error) {
        failures++;
        console.error('FAIL ' + name + ': ' + error.message);
    }
}

// Each site: the function holding it, how to find its statement, the statement the rule must carry, and the in-place
// statement it replaced, whose emitted form the witness finds in stock's bundle.
const sites = [
    {
        id: '3451',
        holder: 'parseConfig',
        statement: ts.isExpressionStatement,
        find: (text) => text.startsWith('ownConfig.options ='),
        fresh: 'ownConfig.options = assign<CompilerOptions>({}, result.options, ownConfig.options);',
        inPlace: 'ownConfig.options = assign(result.options, ownConfig.options);',
    },
    {
        id: '3481',
        holder: 'applyExtendedConfig',
        statement: ts.isExpressionStatement,
        find: (text) => text.includes('assign') && text.includes('extendedConfig.options)'),
        fresh: 'result.options = assign<CompilerOptions>({}, result.options, extendedConfig.options);',
        inPlace: 'assign(result.options, extendedConfig.options);',
    },
    {
        id: '3490',
        holder: 'assignWatchOptions',
        statement: ts.isIfStatement,
        find: (text) => text.startsWith('if (result.watchOptionsCopied)'),
        fresh: 'if (result.watchOptionsCopied) return assign<WatchOptions>({}, result.watchOptions, watchOptions);',
        inPlace: 'if (result.watchOptionsCopied) return assign(result.watchOptions!, watchOptions);',
    },
];
// Rule 17's after text before #db79g62, which differs from the current one by exactly the three site statements.
const previousAfterSha256 = 'bad18a80ddedc2146fa27eba1222ff702a0561d1e3914a5fe21459e19d74fbdb';

function statements(after) {
    const source = ts.createSourceFile('parseConfig.ts', after, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'rule 17 after text parses');
    const found = new Map();
    const assigns = [];
    (function visit(node, holder) {
        if(ts.isFunctionDeclaration(node) && node.name) holder = node.name.text;
        if(ts.isCallExpression(node) && node.expression.getText(source) === 'assign') assigns.push(node);
        if(ts.isExpressionStatement(node) || ts.isIfStatement(node)) {
            for(const site of sites) {
                if(site.holder === holder && site.statement(node) && site.find(node.getText(source))) {
                    assert(!found.has(site.id), 'two statements at ' + site.id);
                    found.set(site.id, node.getText(source));
                }
            }
        }
        ts.forEachChild(node, (child) => visit(child, holder));
    })(source, undefined);
    for(const site of sites) assert(found.has(site.id), 'no statement at ' + site.id);
    return { found, assigns, source };
}

function shape(after) {
    const { found, assigns, source } = statements(after);
    for(const site of sites) assert.equal(found.get(site.id), site.fresh, 'site ' + site.id);
    for(const call of assigns) {
        const [target] = call.arguments;
        assert(
            ts.isObjectLiteralExpression(target) && target.properties.length === 0,
            'an assign in parseConfig writes ' + target.getText(source),
        );
    }
    let previous = after;
    for(const site of sites) previous = previous.replace(site.fresh, () => site.inPlace);
    assert.equal(
        createHash('sha256').update(previous).digest('hex'),
        previousAfterSha256,
        'more than the three sites changed',
    );
}

// Stock tsc's bundle, and the same bundle with each site's emitted statement replaced by the rule's statement as tsc
// emits it. A statement may emit on several lines: TypeScript's printer puts a braceless `if`'s body on its own line.
const bundlePath = require.resolve('typescript');
const bundle = fs.readFileSync(bundlePath, 'utf8');
function load(text, label) {
    const loaded = new Module(bundlePath + '#' + label, module);
    loaded.filename = bundlePath;
    loaded.paths = Module._nodeModulePaths(path.dirname(bundlePath));
    loaded._compile(text, bundlePath);
    return loaded.exports;
}
// A statement's emitted lines, transpiled inside a function so `return` is legal, whole however many lines it spans.
function emitted(statement) {
    const output = ts
        .transpileModule('function site() {\n' + statement + '\n}\n', {
            compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext },
        })
        .outputText.split('\n');
    const open = output.findIndex((line) => line.startsWith('function site() {'));
    const close = output.lastIndexOf('}');
    assert(open >= 0 && close > open, 'no emitted wrapper for ' + statement);
    const lines = output.slice(open + 1, close).filter((line) => line.trim());
    assert(lines.length > 0, 'nothing emitted for ' + statement);
    return lines;
}
const indentation = (line) => line.slice(0, line.length - line.trimStart().length);
// Where an emitted statement sits in the bundle: the one run of lines whose text, each line's leading whitespace
// normalized away, is the statement's.
function place(lines, statement) {
    const target = statement.map((line) => line.trim()).join(' ');
    const matches = [];
    for(let at = 0; at < lines.length; at++) {
        const first = lines[at].trim();
        if(!first || !target.startsWith(first)) continue;
        let text = first,
            to = at;
        while(text.length < target.length && to + 1 < lines.length) text += ' ' + lines[++to].trim();
        if(text === target) matches.push({ at, to });
    }
    return matches;
}
function adaptedBundle(after) {
    const { found } = statements(after);
    const lines = bundle.split('\n');
    const edits = sites.map((site) => {
        const matches = place(lines, emitted(site.inPlace));
        assert.equal(matches.length, 1, `stock's emitted statement at ${site.id}: ${matches.length} matches`);
        const replacement = emitted(found.get(site.id));
        const base = indentation(replacement[0]);
        assert(
            replacement.every((line) => line.startsWith(base)),
            'emitted indentation at ' + site.id,
        );
        const indent = indentation(lines[matches[0].at]);
        return { ...matches[0], lines: replacement.map((line) => indent + line.slice(base.length)) };
    });
    for(const edit of edits.sort((left, right) => right.at - left.at))
        lines.splice(edit.at, edit.to - edit.at + 1, ...edit.lines);
    return lines.join('\n');
}
const stock = load(bundle, 'stock');

// An in-memory config host: no file outside the map is read.
function host(files) {
    return {
        useCaseSensitiveFileNames: true,
        fileExists: (name) => files.has(name),
        readFile: (name) => files.get(name),
        readDirectory: () => [...files.keys()].filter((name) => name.endsWith('.ts')),
    };
}
function parse(instance, files, existingOptions, cache) {
    const root = JSON.parse(files.get('/p/tsconfig.json'));
    return instance.parseJsonConfigFileContent(
        root,
        host(files),
        '/p',
        existingOptions,
        '/p/tsconfig.json',
        undefined,
        undefined,
        cache,
    );
}
function sameBag(label, after, before) {
    if(before === undefined) return assert.equal(after, undefined, label);
    assert.deepEqual(Reflect.ownKeys(after), Reflect.ownKeys(before), label + ': own key order');
    assert.equal(Object.getPrototypeOf(after), Object.getPrototypeOf(before), label + ': prototype');
    assert.deepStrictEqual(after, before, label + ': values');
}
function sameParse(label, after, before, afterCache, beforeCache) {
    sameBag(label + ' options', after.options, before.options);
    sameBag(label + ' watchOptions', after.watchOptions, before.watchOptions);
    assert.deepStrictEqual(after.fileNames, before.fileNames, label + ' fileNames');
    assert.deepStrictEqual(
        after.errors.map((error) => [error.code, error.messageText]),
        before.errors.map((error) => [error.code, error.messageText]),
        label + ' errors',
    );
    assert.deepEqual([...afterCache.keys()], [...beforeCache.keys()], label + ' extends cache keys');
    for(const [key, entry] of beforeCache) {
        sameBag(
            label + ' cached ' + key + ' options',
            afterCache.get(key).extendedConfig?.options,
            entry.extendedConfig?.options,
        );
        sameBag(
            label + ' cached ' + key + ' watchOptions',
            afterCache.get(key).extendedConfig?.watchOptions,
            entry.extendedConfig?.watchOptions,
        );
    }
}
const config = (value) => JSON.stringify(value);
const cases = [
    [
        'single extends',
        new Map([
            ['/p/tsconfig.json', config({ extends: './base.json', compilerOptions: { noEmit: true, strict: false } })],
            [
                '/p/base.json',
                config({ compilerOptions: { strict: true, target: 'es2022', paths: { '@/*': ['./src/*'] } } }),
            ],
            ['/p/a.ts', 'export {};\n'],
        ]),
    ],
    [
        'a multi-extends array',
        new Map([
            [
                '/p/tsconfig.json',
                config({ extends: ['./one.json', './two.json'], compilerOptions: { target: 'es2020' } }),
            ],
            ['/p/one.json', config({ compilerOptions: { target: 'es2022', strict: true, lib: ['es2022'] } })],
            ['/p/two.json', config({ compilerOptions: { strict: false, module: 'preserve' } })],
            ['/p/a.ts', 'export {};\n'],
        ]),
    ],
    [
        'watch options extended three times, taking watchOptionsCopied',
        new Map([
            [
                '/p/tsconfig.json',
                config({
                    extends: ['./w1.json', './w2.json', './w3.json'],
                    watchOptions: { fallbackPolling: 'dynamicpriority' },
                }),
            ],
            ['/p/w1.json', config({ watchOptions: { watchFile: 'usefsevents' } })],
            ['/p/w2.json', config({ watchOptions: { watchDirectory: 'usefsevents' } })],
            [
                '/p/w3.json',
                config({ watchOptions: { watchFile: 'prioritypollinginterval', synchronousWatchDirectory: true } }),
            ],
            ['/p/a.ts', 'export {};\n'],
        ]),
    ],
    [
        'existingOptions carrying kind',
        new Map([
            ['/p/tsconfig.json', config({ extends: './base.json', compilerOptions: { noEmit: true } })],
            ['/p/base.json', config({ compilerOptions: { strict: true } })],
            ['/p/a.ts', 'export {};\n'],
        ]),
        { kind: 7, strict: false },
    ],
];

// Outside the contract (Adamic, #db79g62): a caller-seeded extends cache bag with an own `__proto__` key whose value is
// an object. Stock's in-place assign sets the target's prototype and keeps it; a fresh copy carries own keys only, so
// the prototype is gone after the next copy. b.json extends the seeded x.json and then y.json, and b's own cache entry
// shows the difference. The root's final options are the same, since the worker's extend copies own keys only.
const edgeFiles = new Map([
    ['/p/tsconfig.json', config({ extends: './b.json' })],
    ['/p/b.json', config({ extends: ['./x.json', './y.json'], compilerOptions: { noEmit: true } })],
    ['/p/x.json', config({})],
    ['/p/y.json', config({ compilerOptions: { module: 'preserve' } })],
    ['/p/a.ts', 'export {};\n'],
]);
function seeded(instance) {
    const bag = JSON.parse('{"__proto__": {"planted": true}, "strict": true}');
    const extendedResult = instance.readJsonConfigFile('/p/x.json', (name) => edgeFiles.get(name));
    return {
        cache: new Map([['/p/x.json', { extendedResult, extendedConfig: { raw: {}, options: bag } }]]),
        planted: Object.getOwnPropertyDescriptor(bag, '__proto__').value,
    };
}
function edge(instance) {
    const { cache, planted } = seeded(instance);
    const parsed = parse(instance, edgeFiles, undefined, cache);
    return { parsed, cached: cache.get('/p/b.json').extendedConfig.options, planted };
}

function checks(after) {
    let adapted;
    const instance = () => (adapted ??= load(adaptedBundle(after), 'adapted'));
    return [
        ['shape: every parseConfig assign writes a fresh {}', () => shape(after)],
        ...cases.map(([name, files, existing]) => [
            'witness ' + name,
            () => {
                const beforeCache = new Map(),
                    afterCache = new Map();
                const before = parse(stock, files, existing && { ...existing }, beforeCache);
                const result = parse(instance(), files, existing && { ...existing }, afterCache);
                sameParse(name, result, before, afterCache, beforeCache);
                if(existing) assert.equal(result.options.kind, existing.kind, 'existingOptions kind kept');
                return `${Reflect.ownKeys(before.options).length} options keys`;
            },
        ]),
        [
            'outside the contract: a caller-seeded __proto__ bag across two extends',
            () => {
                const before = edge(stock),
                    result = edge(instance());
                assert.deepEqual(
                    Reflect.ownKeys(result.cached),
                    Reflect.ownKeys(before.cached),
                    'cached b options own keys',
                );
                for(const key of Reflect.ownKeys(before.cached))
                    assert.deepStrictEqual(result.cached[key], before.cached[key], 'cached b ' + String(key));
                assert.equal(
                    Object.getPrototypeOf(before.cached),
                    before.planted,
                    'stock keeps the planted prototype on b',
                );
                assert.equal(
                    Object.getPrototypeOf(result.cached),
                    Object.prototype,
                    'the fresh copy carries own keys only',
                );
                sameBag('root options', result.parsed.options, before.parsed.options);
                return 'differs as named: the planted prototype, on the cached b options only';
            },
        ],
    ];
}

for(const [name, check] of checks(rule.after)) row(name, check);

// Wrong versions of rule 17's after text, each green only when exactly its named rows turn red.
const names = checks(rule.after).map(([name]) => name);
const wrong = [
    [
        'in-place assign left at applyExtendedConfig',
        rule.after.replace(sites[1].fresh, () => sites[1].inPlace),
        [names[0]],
    ],
    [
        "a fresh copy that drops the old target's keys",
        rule.after.replace(
            sites[1].fresh,
            () => 'result.options = assign<CompilerOptions>({}, extendedConfig.options);',
        ),
        [
            names[0],
            'witness a multi-extends array',
            'outside the contract: a caller-seeded __proto__ bag across two extends',
        ],
    ],
];
for(const [name, after, red] of wrong) {
    row('wrong version ' + name, () => {
        assert.notEqual(after, rule.after, 'the wrong version did not change the rule');
        const actual = checks(after)
            .filter(([, check]) => {
                try {
                    check();
                    return false;
                }
                catch {
                    return true;
                }
            })
            .map(([row]) => row);
        assert.deepEqual(actual, red, 'red at ' + (actual.join(', ') || 'no row'));
    });
}
process.exitCode = Number(failures !== 0);
