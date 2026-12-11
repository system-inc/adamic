'use strict';
const assert = require('node:assert/strict');
const vm = require('node:vm');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

function emit(text) {
    return ts.transpileModule(text, {
        fileName: 'moduleNameResolver.ts',
        compilerOptions: {
            module: ts.ModuleKind.CommonJS,
            target: ts.ScriptTarget.ES2020,
            newLine: ts.NewLineKind.LineFeed,
        },
    }).outputText;
}

const localCaches = [
    ['perDirectoryResolutionCache', ['getFromDirectoryCache', 'getOrCreateCacheForDirectory']],
    ['nonRelativeNameResolutionCache', ['getFromNonRelativeNameCache', 'getOrCreateCacheForNonRelativeName']],
];
const recordings = new WeakMap();
function recordedEmit(text) {
    const compiled = emit(text);
    const parsed = ts.createSourceFile(
        'moduleNameResolver.js',
        compiled,
        ts.ScriptTarget.Latest,
        true,
        ts.ScriptKind.JS,
    );
    const owners = parsed.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createModuleOrTypeReferenceResolutionCache',
    );
    assert.equal(owners.length, 1);
    let result = compiled;
    const insertions = localCaches.map(([name]) => {
        const declarations = owners[0].body.statements
            .filter(ts.isVariableStatement)
            .filter((node) =>
                node.declarationList.declarations.some((decl) => ts.isIdentifier(decl.name) && decl.name.text === name),
            );
        assert.equal(declarations.length, 1, name);
        return [declarations[0].end, '\n    __seatsRecordResolutionCache(' + name + ');'];
    });
    for(const [offset, addition] of insertions.reverse()) {
        result = result.slice(0, offset) + addition + result.slice(offset);
    }
    return result;
}

function evaluate(text) {
    const exports = {};
    const captured = [];
    recordings.set(exports, captured);
    vm.runInNewContext(
        recordedEmit(text),
        {
            exports,
            __seatsRecordResolutionCache(cache) {
                captured.push(cache);
            },
            require(name) {
                assert.equal(name, './_namespaces/ts.js');
                return ts;
            },
        },
        { filename: 'moduleNameResolver.js' },
    );
    return exports;
}

const factories = ['createModuleResolutionCache', 'createTypeReferenceDirectiveResolutionCache'];
function ownKeys(result) {
    return Reflect.ownKeys(result).map((key) => [typeof key, String(key)]);
}

function valueDescription(value) {
    if(typeof value === 'function') {
        return ['function', value.name, value.length, Function.prototype.toString.call(value)];
    }
    return [typeof value, typeof value === 'object' && value !== null ? ownKeys(value) : value];
}

function describeValues(result) {
    return Reflect.ownKeys(result)
        .map((key) => [String(key), valueDescription(result[key])])
        .sort((left, right) => left[0].localeCompare(right[0]));
}

function expectOrder(result, first, second) {
    const keys = Object.keys(result);
    assert(keys.includes(first) && keys.includes(second));
    assert(keys.indexOf(first) < keys.indexOf(second), first + ' must precede ' + second);
}

function build(api, name, packageCache, optionsToRedirectsKey) {
    return api[name]('/a', (file) => file, undefined, packageCache, optionsToRedirectsKey);
}

function exerciseDefault(api, name) {
    const options = new Map();
    const result = build(api, name, undefined, options);
    const packageCache = result.getPackageJsonInfoCache();
    assert.strictEqual(result.getPackageJsonInfoCache(), packageCache);
    assert.strictEqual(result.optionsToRedirectsKey, options);

    function fill() {
        const directory = result.getOrCreateCacheForDirectory('/a/b');
        const nonRelative = result.getOrCreateCacheForNonRelativeName('m', undefined);
        const value = {};
        directory.set('m', undefined, value);
        nonRelative.set('/a/b', value);
        assert.strictEqual(result.getFromDirectoryCache('m', undefined, '/a/b', undefined), value);
        assert.strictEqual(result.getFromNonRelativeNameCache('m', undefined, '/a/b', undefined), value);
        assert.equal(result.directoryToModuleNameMap.getOwnMap().size, 1);
    }
    function read() {
        return [
            result.directoryToModuleNameMap.getOwnMap().size,
            result.getFromDirectoryCache('m', undefined, '/a/b', undefined) !== undefined,
            result.getFromNonRelativeNameCache('m', undefined, '/a/b', undefined) !== undefined,
            result.getInternalMap()?.size ?? 0,
            result.getPackageJsonInfo('/a/package.json') !== undefined,
        ];
    }
    fill();
    const populated = read();
    assert.deepEqual(populated, [1, true, true, 0, false]);
    const entry = { packageDirectory: '/a', directoryExists: false };
    result.setPackageJsonInfo('/a/package.json', entry);
    assert.strictEqual(packageCache.getInternalMap().get('/a/package.json'), entry);
    result.clearAllExceptPackageJsonInfoCache();
    assert.strictEqual(result.getPackageJsonInfo('/a/package.json'), entry);
    const afterPartialClear = read();
    assert.deepEqual(afterPartialClear, [0, false, false, 1, true]);
    fill();
    result.update({});
    const afterUpdate = read();
    assert.deepEqual(afterUpdate, [1, true, true, 1, true]);
    result.clear();
    assert.equal(result.getInternalMap(), undefined);
    const afterClear = read();
    assert.deepEqual(afterClear, [0, false, false, 0, false]);
    return [populated, afterPartialClear, afterUpdate, afterClear];
}

function suppliedCache({ collisions = false, clear = true } = {}) {
    const counts = { reads: 0, clears: 0, collisions: 0 };
    const symbol = Symbol('caller member');
    const extra = { tag: 'extra object' };
    const measured = {};
    const cache = {
        getPackageJsonInfo() {},
        setPackageJsonInfo() {},
        clear() {
            assert.strictEqual(this, cache);
            counts.clears++;
        },
        getInternalMap() {},
        isReadonly: true,
        extra,
        [symbol]: 'caller symbol',
        get measured() {
            counts.reads++;
            return measured;
        },
    };
    if(collisions) {
        cache.update = function callerUpdate() {
            counts.collisions++;
        };
        cache.getFromDirectoryCache = function callerGet() {
            counts.collisions++;
        };
    }
    if(!clear) delete cache.clear;
    return { cache, counts, symbol, extra, measured };
}

function checkCaller(api, name) {
    const { cache, counts, symbol, extra, measured } = suppliedCache();
    const result = build(api, name, cache);
    for(const key of ['getPackageJsonInfo', 'setPackageJsonInfo', 'getInternalMap']) {
        assert.strictEqual(result[key], cache[key]);
    }
    assert.strictEqual(result.getPackageJsonInfoCache(), cache);
    assert.notStrictEqual(result.clear, cache.clear);
    assert.strictEqual(result.isReadonly, true);
    assert.strictEqual(result.extra, extra);
    assert.strictEqual(result[symbol], cache[symbol]);
    assert.equal(counts.reads, 1);
    assert.deepEqual(Object.getOwnPropertyDescriptor(result, 'measured'), {
        value: measured,
        writable: true,
        enumerable: true,
        configurable: true,
    });
    assert.equal(counts.reads, 1);
    result.clear();
    assert.equal(counts.clears, 1);
    return [counts.reads, counts.clears, result[symbol], result.isReadonly];
}

function checkCollisions(api, name) {
    const { cache, counts } = suppliedCache({ collisions: true });
    const result = build(api, name, cache);
    const originalKeys = Object.keys(cache);
    assert.deepEqual(Object.keys(result).slice(0, originalKeys.length), originalKeys);
    const normal = build(api, name);
    for(const key of ['update', 'getFromDirectoryCache']) {
        assert.notStrictEqual(result[key], cache[key]);
        assert.deepEqual(valueDescription(result[key]), valueDescription(normal[key]));
    }
    result.update({});
    result.getFromDirectoryCache('m', undefined, '/a/b', undefined);
    assert.equal(counts.collisions, 0);
    return [
        Object.keys(result),
        ownKeys(result),
        ...['update', 'getFromDirectoryCache'].map((key) => valueDescription(result[key])),
    ];
}

function traceCache(cache) {
    const trace = [];
    const proxy = new Proxy(cache, {
        ownKeys(target) {
            trace.push(['ownKeys']);
            return Reflect.ownKeys(target);
        },
        getOwnPropertyDescriptor(target, key) {
            trace.push(['getOwnPropertyDescriptor', typeof key, String(key)]);
            return Reflect.getOwnPropertyDescriptor(target, key);
        },
        get(target, key, receiver) {
            trace.push(['get', typeof key, String(key)]);
            return Reflect.get(target, key, receiver);
        },
    });
    return { proxy, trace };
}

function checkCallerThrow(api, name) {
    const { cache } = suppliedCache();
    const sentinel = { marker: 'package cache getter threw' };
    let reads = 0;
    Object.defineProperty(cache, 'measured', {
        enumerable: true,
        get() {
            reads++;
            throw sentinel;
        },
    });
    const { proxy, trace } = traceCache(cache);
    let marker;
    assert.throws(
        () => build(api, name, proxy),
        (error) => {
            assert.strictEqual(error, sentinel);
            marker = error.marker;
            return true;
        },
    );
    assert.equal(reads, 1);
    assert.deepEqual(trace.at(-1), ['get', 'string', 'measured']);
    return [marker, trace];
}

function checkCallerProxy(api, name) {
    const { cache, counts } = suppliedCache();
    const { proxy, trace } = traceCache(cache);
    const result = build(api, name, proxy);
    assert.strictEqual(result.getPackageJsonInfoCache(), proxy);
    assert.equal(counts.reads, 1);
    assert.deepEqual(trace[0], ['ownKeys']);
    assert.deepEqual(trace.at(-1), ['get', 'symbol', 'Symbol(caller member)']);
    return trace;
}

function compareValues(row, before, after) {
    let stock, form;
    row('evaluate both snapshots', () => {
        stock = evaluate(before);
        form = evaluate(after);
    });
    for(const name of factories) {
        const pair = (callback) => assert.deepEqual(callback(stock), callback(form));
        row(name + ' default key order', () =>
            pair((api) => {
                const result = build(api, name);
                return [Object.keys(result), ownKeys(result)];
            }),
        );
        row(name + ' default key values', () => pair((api) => describeValues(build(api, name))));
        row(name + ' default cache behavior', () => pair((api) => exerciseDefault(api, name)));
        row(name + ' caller key order', () =>
            pair((api) => {
                const { cache } = suppliedCache();
                const result = build(api, name, cache);
                const originalKeys = Object.keys(cache);
                assert.deepEqual(Object.keys(result).slice(0, originalKeys.length), originalKeys);
                return [Object.keys(result), ownKeys(result)];
            }),
        );
        row(name + ' caller key values', () => pair((api) => describeValues(build(api, name, suppliedCache().cache))));
        row(name + ' caller identity and getter', () => pair((api) => checkCaller(api, name)));
        row(name + ' caller getter throw and read order', () => pair((api) => checkCallerThrow(api, name)));
        row(name + ' caller Proxy property trace', () => pair((api) => checkCallerProxy(api, name)));
        row(name + ' colliding caller keys and values', () => pair((api) => checkCollisions(api, name)));
        row(name + ' caller without clear', () =>
            pair((api) => {
                const result = build(api, name, suppliedCache({ clear: false }).cache);
                expectOrder(result, 'getOrCreateCacheForDirectory', 'clear');
                assert.equal(
                    Object.keys(result).indexOf('clear'),
                    Object.keys(result).indexOf('getOrCreateCacheForDirectory') + 1,
                );
                return [Object.keys(result), ownKeys(result)];
            }),
        );
    }
}

function checkFieldIdentity(api, name, cache) {
    const captured = recordings.get(api);
    const first = captured.length;
    const result = build(api, name, cache);
    assert.equal(captured.length, first + localCaches.length);
    assert.strictEqual(result.directoryToModuleNameMap, captured[first].directoryToModuleNameMap);
    return localCaches.flatMap(([, keys], index) =>
        keys.map((key) => {
            assert.strictEqual(result[key], captured[first + index][key], key);
            return true;
        }),
    );
}

function callFields(api, name, cache) {
    const result = build(api, name, cache);
    const getDirectory = result.getFromDirectoryCache;
    const openDirectory = result.getOrCreateCacheForDirectory;
    const getNonRelative = result.getFromNonRelativeNameCache;
    const openNonRelative = result.getOrCreateCacheForNonRelativeName;
    const directory = openDirectory('/a/b');
    const nonRelative = openNonRelative('m', undefined);
    assert.strictEqual(openDirectory('/a/b'), directory);
    assert.strictEqual(openNonRelative('m', undefined), nonRelative);
    const value = { marker: 'cached' };
    directory.set('m', undefined, value);
    nonRelative.set('/a/b', value);
    assert.strictEqual(directory.get('m', undefined), value);
    assert.strictEqual(nonRelative.get('/a/b'), value);
    assert.strictEqual(getDirectory('m', undefined, '/a/b', undefined), value);
    assert.strictEqual(getNonRelative('m', undefined, '/a/b', undefined), value);
    return [
        directory.get('m', undefined).marker,
        nonRelative.get('/a/b').marker,
        getDirectory('m', undefined, '/a/b', undefined).marker,
        getNonRelative('m', undefined, '/a/b', undefined).marker,
        directory.size(),
    ];
}
const { execFileSync } = require('node:child_process');
const { plan } = require('./adapt.cjs');
assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
const tree = process.argv[2];
const ref = 'refs/stage3/99-seats-xqx95yd-resolution-cache-spread';
const file = 'src/compiler/moduleNameResolver.ts';
const before = read('before');
const after = read('after');
const eol = '\r\n';
function read(side) {
    return execFileSync('git', ['-C', tree, 'show', ref + '-' + side + ':' + file], { encoding: 'utf8' });
}
const beforeLiteral = [
    '    return {',
    '        ...packageJsonInfoCache,',
    '        ...perDirectoryResolutionCache,',
    '        ...nonRelativeNameResolutionCache,',
    '        clear,',
    '        update,',
    '        getPackageJsonInfoCache: () => packageJsonInfoCache,',
    '        clearAllExceptPackageJsonInfoCache,',
    '        optionsToRedirectsKey,',
    '    };',
];
const afterLiteral = [
    '    return {',
    '        ...packageJsonInfoCache,',
    '        getFromDirectoryCache: perDirectoryResolutionCacheView.getFromDirectoryCache,',
    '        getOrCreateCacheForDirectory: perDirectoryResolutionCacheView.getOrCreateCacheForDirectory,',
    '        clear,',
    '        update,',
    '        directoryToModuleNameMap: perDirectoryResolutionCache.directoryToModuleNameMap,',
    '        getFromNonRelativeNameCache: nonRelativeNameResolutionCacheView.getFromNonRelativeNameCache,',
    '        getOrCreateCacheForNonRelativeName: nonRelativeNameResolutionCacheView.getOrCreateCacheForNonRelativeName,',
    '        getPackageJsonInfoCache: () => packageJsonInfoCache,',
    '        clearAllExceptPackageJsonInfoCache,',
    '        optionsToRedirectsKey,',
    '    };',
];
const views = [
    '    const perDirectoryResolutionCacheView: { readonly getFromDirectoryCache: (typeof perDirectoryResolutionCache)["getFromDirectoryCache"]; readonly getOrCreateCacheForDirectory: (typeof perDirectoryResolutionCache)["getOrCreateCacheForDirectory"] } = perDirectoryResolutionCache;',
    '    const nonRelativeNameResolutionCacheView: { readonly getFromNonRelativeNameCache: (typeof nonRelativeNameResolutionCache)["getFromNonRelativeNameCache"]; readonly getOrCreateCacheForNonRelativeName: (typeof nonRelativeNameResolutionCache)["getOrCreateCacheForNonRelativeName"] } = nonRelativeNameResolutionCache;',
];
const emittedViews = [
    '    const perDirectoryResolutionCacheView = perDirectoryResolutionCache;',
    '    const nonRelativeNameResolutionCacheView = nonRelativeNameResolutionCache;',
];
const stockReturn = beforeLiteral.join(eol);
const formReturn = afterLiteral.join(eol);
const form = [...views, ...afterLiteral].join(eol);
let failures = 0;
function row(label, check) {
    try {
        check();
        console.log('PASS ' + label);
    }
    catch(error) {
        failures++;
        console.log('FAIL ' + label + ': ' + error.message.split('\n')[0]);
    }
}
function replaceOne(text, search, replacement) {
    assert.equal(text.split(search).length, 2, 'fixture must match exactly once');
    return text.replace(search, () => replacement);
}
function refuses(label, input, oldText, newText, message) {
    row(label, () => assert.throws(() => plan(replaceOne(input, oldText, newText)), { message }));
}
row('stock literal once', () => assert.equal(before.split(stockReturn).length, 2));
row('adapted literal once', () => assert.equal(after.split(formReturn).length, 2));
row('view statements once', () => assert.equal(after.split(views.join(eol)).length, 2));
row('only view lines and return members changed', () => {
    assert(after.includes(eol));
    assert(!/[\r\n]/.test(after.replaceAll(eol, '')));
    assert.strictEqual(after, replaceOne(before, stockReturn, form));
});
row('plan application skips nested producer return', () => assert.strictEqual(plan(before), after));
row('plan replay', () => assert.strictEqual(plan(after), after));
row('stock JavaScript changes only in aliases and return members', () => {
    assert.strictEqual(
        emit(after),
        replaceOne(emit(before), beforeLiteral.join('\n'), [...emittedViews, ...afterLiteral].join('\n')),
    );
});

compareValues(row, before, after);
let apis;
row('evaluate identity and unbound-call witnesses', () => {
    apis = [evaluate(before), evaluate(after)];
});
for(const name of factories) {
    for(const [label, makeCache] of [
        ['default', () => undefined],
        ['caller', () => suppliedCache().cache],
    ]) {
        row(name + ' ' + label + ' four field identities', () => {
            const summaries = apis.map((api) => checkFieldIdentity(api, name, makeCache()));
            assert.deepEqual(summaries[0], summaries[1]);
        });
        row(name + ' ' + label + ' four unbound calls', () => {
            const summaries = apis.map((api) => callFields(api, name, makeCache()));
            assert.deepEqual(summaries[0], summaries[1]);
        });
    }
}

refuses(
    'added per-directory member',
    before,
    '        directoryToModuleNameMap,\r\n    };',
    '        directoryToModuleNameMap,\r\n        added,\r\n    };',
    /per-directory return members/,
);
const nonRelativePrefix = '        getOrCreateCacheForNonRelativeName,\r\n';
refuses(
    'swapped non-relative members',
    before,
    nonRelativePrefix + '        clear,\r\n        update,',
    nonRelativePrefix + '        update,\r\n        clear,',
    /non-relative return members/,
);
refuses(
    'one inner spread expanded',
    before,
    '        ...perDirectoryResolutionCache,',
    afterLiteral[2],
    /return literal drift or partial adaptation/,
);
refuses(
    'views without expanded members',
    before,
    stockReturn,
    [...views, ...beforeLiteral].join(eol),
    /view placement or partial adaptation/,
);
refuses('expanded members without views', before, stockReturn, formReturn, /view placement or partial adaptation/);
refuses(
    'view type drift',
    before,
    stockReturn,
    form.replace('readonly getFromDirectoryCache:', 'getFromDirectoryCache:'),
    /view type or initializer drift/,
);
refuses(
    'view initializer drift',
    before,
    stockReturn,
    form.replace('} = perDirectoryResolutionCache;', '} = nonRelativeNameResolutionCache;'),
    /view type or initializer drift/,
);
refuses(
    'local cache method kind drift',
    before,
    'getFromDirectoryCache(name: string, mode: ResolutionMode, directoryName: string, redirectedReference: ResolvedProjectReference | undefined): T | undefined;',
    'getFromDirectoryCache: (name: string, mode: ResolutionMode, directoryName: string, redirectedReference: ResolvedProjectReference | undefined) => T | undefined;',
    /PerDirectoryResolutionCache.getFromDirectoryCache must be a method/,
);
row('mixed line endings', () => {
    const offset = before.indexOf(eol);
    assert(offset >= 0);
    const mixed = before.slice(0, offset) + '\n' + before.slice(offset + eol.length);
    assert.throws(() => plan(mixed), { message: /mixed line endings/ });
});
const directoryProducerOpening =
    '    const directoryToModuleNameMap = createCacheWithRedirects<Path, ModeAwareCache<T>>(options, optionsToRedirectsKey);';
const nonRelativeProducerOpening =
    '    const moduleNameToDirectoryMap = createCacheWithRedirects<ModeAwareCacheKey, PerNonRelativeNameCache<T>>(options, optionsToRedirectsKey);';
const directoryFields = [
    'getFromDirectoryCache',
    'getOrCreateCacheForDirectory',
    'clear',
    'update',
    'directoryToModuleNameMap',
];
const nonRelativeFields = ['getFromNonRelativeNameCache', 'getOrCreateCacheForNonRelativeName', 'clear', 'update'];
const swapped = ([first, second, ...tail]) => [second, first, ...tail];
function branch(fields, opening = 'return {', closing = '};') {
    return [
        '    if (currentDirectory === "/review") {',
        '        ' + opening,
        ...fields.map((key) => '            ' + key + ','),
        '        ' + closing,
        '    }',
    ];
}
const producerFixtures = [
    {
        name: 'per-directory producer branch swaps keys',
        opening: directoryProducerOpening,
        statements: branch(swapped(directoryFields)),
        message:
            /per-directory producer must have one outer return at top level\. Found 2 \(\d+:\d+ ObjectLiteralExpression inside IfStatement\/Block/,
        firstKeys: swapped(directoryFields).slice(0, 2),
    },
    {
        name: 'non-relative producer branch swaps keys',
        opening: nonRelativeProducerOpening,
        statements: branch(swapped(nonRelativeFields)),
        message:
            /non-relative producer must have one outer return at top level\. Found 2 \(\d+:\d+ ObjectLiteralExpression inside IfStatement\/Block/,
        firstKeys: swapped(nonRelativeFields).slice(0, 2),
    },
    {
        name: 'per-directory producer branch makes a field non-enumerable',
        opening: directoryProducerOpening,
        statements: branch(
            directoryFields,
            'return Object.defineProperty({',
            '}, "getFromDirectoryCache", { enumerable: false });',
        ),
        message:
            /per-directory producer must have one outer return at top level\. Found 2 \(\d+:\d+ CallExpression inside IfStatement\/Block/,
        absentKey: directoryFields[0],
    },
    {
        name: 'per-directory producer try adds a second return',
        opening: directoryProducerOpening,
        statements: ['    try {', ...branch(directoryFields).map((line) => '    ' + line), '    } finally {}'],
        message:
            /per-directory producer must have one outer return at top level\. Found 2 \(\d+:\d+ ObjectLiteralExpression inside TryStatement\/Block/,
        firstKeys: directoryFields.slice(0, 2),
    },
];
function withProducerFixture(text, fixture) {
    const opening = fixture.opening + eol + '    return {';
    return replaceOne(text, opening, [fixture.opening, ...fixture.statements, '    return {'].join(eol));
}

for(const fixture of producerFixtures) {
    row(fixture.name, () => {
        const changed = withProducerFixture(before, fixture);
        const api = evaluate(changed);
        for(const name of factories) {
            const result = api[name]('/review', (file) => file);
            if(fixture.firstKeys) {
                const [first, second] = fixture.firstKeys;
                assert.equal(typeof result[first], 'function');
                assert.equal(typeof result[second], 'function');
                expectOrder(result, first, second);
            }
            else {
                assert(!Object.hasOwn(result, fixture.absentKey));
            }
        }
        assert.throws(() => plan(changed), { message: fixture.message });
        assert.throws(() => plan(withProducerFixture(after, fixture)), { message: fixture.message });
    });
}
process.exitCode = failures ? 1 : 0;
