'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

const file = 'src/compiler/moduleNameResolver.ts';
const ownerName = 'createModuleOrTypeReferenceResolutionCache';
const groups = [
    {
        label: 'per-directory',
        factory: 'createPerDirectoryResolutionCache',
        interfaceName: 'PerDirectoryResolutionCache',
        cache: 'perDirectoryResolutionCache',
        methods: ['getFromDirectoryCache', 'getOrCreateCacheForDirectory'],
        members: [
            'getFromDirectoryCache',
            'getOrCreateCacheForDirectory',
            'clear',
            'update',
            'directoryToModuleNameMap',
        ],
    },
    {
        label: 'non-relative',
        factory: 'createNonRelativeNameResolutionCache',
        interfaceName: 'NonRelativeNameResolutionCache',
        cache: 'nonRelativeNameResolutionCache',
        methods: ['getFromNonRelativeNameCache', 'getOrCreateCacheForNonRelativeName'],
        members: ['getFromNonRelativeNameCache', 'getOrCreateCacheForNonRelativeName', 'clear', 'update'],
    },
];

const signature = [
    'function createModuleOrTypeReferenceResolutionCache<T>(',
    '    currentDirectory: string,',
    '    getCanonicalFileName: (s: string) => string,',
    '    options: CompilerOptions | undefined,',
    '    packageJsonInfoCache: PackageJsonInfoCache | undefined,',
    '    getResolvedFileName: (result: T) => string | undefined,',
    '    optionsToRedirectsKey: Map<CompilerOptions, RedirectsCacheKey> | undefined,',
    '): ModuleOrTypeReferenceResolutionCache<T> ',
].join('\n');
const setup = [
    'optionsToRedirectsKey ??= new Map();',
    [
        'const perDirectoryResolutionCache = createPerDirectoryResolutionCache<T>(',
        '        currentDirectory,',
        '        getCanonicalFileName,',
        '        options,',
        '        optionsToRedirectsKey,',
        '    );',
    ].join('\n'),
    [
        'const nonRelativeNameResolutionCache = createNonRelativeNameResolutionCache(',
        '        currentDirectory,',
        '        getCanonicalFileName,',
        '        options,',
        '        getResolvedFileName,',
        '        optionsToRedirectsKey,',
        '    );',
    ].join('\n'),
    'packageJsonInfoCache ??= createPackageJsonInfoCache(currentDirectory, getCanonicalFileName);',
];
const localFunctions = [
    [
        'function clear() {',
        '        clearAllExceptPackageJsonInfoCache();',
        '        packageJsonInfoCache!.clear();',
        '    }',
    ].join('\n'),
    [
        'function clearAllExceptPackageJsonInfoCache() {',
        '        perDirectoryResolutionCache.clear();',
        '        nonRelativeNameResolutionCache.clear();',
        '    }',
    ].join('\n'),
    [
        'function update(options: CompilerOptions) {',
        '        perDirectoryResolutionCache.update(options);',
        '        nonRelativeNameResolutionCache.update(options);',
        '    }',
    ].join('\n'),
];
const tail = [
    'getPackageJsonInfoCache: () => packageJsonInfoCache',
    'clearAllExceptPackageJsonInfoCache',
    'optionsToRedirectsKey',
];

function one(nodes, matches, label) {
    const found = nodes.filter(matches);
    assert.equal(found.length, 1, label + ' must occur exactly once');
    return found[0];
}

function named(nodes, kind, name) {
    return one(nodes, (node) => kind(node) && node.name?.text === name, name);
}

function normalize(text) {
    return text.replaceAll('\r\n', '\n');
}

function outerReturn(source, producer, label) {
    const returns = [];
    function visit(node) {
        if(ts.isFunctionLike(node) || ts.isClassLike(node)) return;
        if(ts.isReturnStatement(node)) returns.push(node);
        ts.forEachChild(node, visit);
    }
    visit(producer.body);
    if(returns.length !== 1 || returns[0].parent !== producer.body) {
        const locations = returns.map((node) => {
            const { line, character } = source.getLineAndCharacterOfPosition(node.getStart(source));
            const owners = [];
            for(let parent = node.parent; parent !== producer.body; parent = parent.parent) {
                owners.unshift(ts.SyntaxKind[parent.kind]);
            }
            const expression = node.expression ? ts.SyntaxKind[node.expression.kind] : 'bare return';
            return (
                line +
                1 +
                ':' +
                (character + 1) +
                ' ' +
                expression +
                (owners.length ? ' inside ' + owners.join('/') : ' at top level')
            );
        });
        assert.fail(
            label +
                ' producer must have one outer return at top level. Found ' +
                returns.length +
                (locations.length ? ' (' + locations.join(', ') + ')' : ''),
        );
    }
    return returns[0];
}

function readMembers(source, { label, factory, interfaceName, members, methods }) {
    const producer = named(source.statements, ts.isFunctionDeclaration, factory);
    assert(
        producer.body && normalize(producer.type?.getText(source) ?? '') === interfaceName + '<T>',
        label + ' factory declaration drift',
    );
    const returned = outerReturn(source, producer, label);
    assert(returned.expression && ts.isObjectLiteralExpression(returned.expression), label + ' return literal');
    const properties = returned.expression.properties;
    assert(
        properties.every((node) => ts.isShorthandPropertyAssignment(node) && !node.objectAssignmentInitializer),
        label + ' return members must be shorthand',
    );
    assert.deepEqual(
        properties.map((node) => node.name.text),
        members,
        label + ' return members',
    );

    const type = named(source.statements, ts.isInterfaceDeclaration, interfaceName);
    const copied = properties.map((node) => node.name.text).filter((key) => key !== 'clear' && key !== 'update');
    return copied.filter((key) => {
        const declaration = one(
            type.members,
            (node) => ts.isIdentifier(node.name) && node.name.text === key,
            interfaceName + '.' + key,
        );
        const method = methods.includes(key);
        assert(
            method ? ts.isMethodSignature(declaration) : ts.isPropertySignature(declaration),
            interfaceName + '.' + key + ' must be a ' + (method ? 'method' : 'property'),
        );
        return ts.isMethodSignature(declaration);
    });
}

function returnText(first, fields) {
    const lines = [...first, ...fields, ...tail];
    return 'return {\n' + lines.map((field) => '        ' + field + ',\n').join('') + '    };';
}

function plan(raw) {
    assert.equal(ts.version, '6.0.3');
    const eol = raw.includes('\r\n') ? '\r\n' : '\n';
    assert(!/[\r\n]/.test(raw.replaceAll(eol, '')), file + ': mixed line endings');
    const source = ts.createSourceFile(file, raw, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file + ': parse diagnostics');
    const text = (node) => normalize(node.getText(source));

    const fields = new Map();
    const views = [];
    for(const group of groups) {
        const methods = readMembers(source, group);
        const cache = group.cache;
        const view = cache + 'View';
        const slots = methods.map((key) => 'readonly ' + key + ': (typeof ' + cache + ')[' + JSON.stringify(key) + ']');
        views.push('const ' + view + ': { ' + slots.join('; ') + ' } = ' + cache + ';');
        for(const key of group.members) {
            const receiver = methods.includes(key) ? view : cache;
            fields.set(key, key + ': ' + receiver + '.' + key);
        }
    }
    // Replacing an existing Map key retains its position: first placement, last value.
    for(const key of ['clear', 'update']) fields.set(key, key);

    const owner = named(source.statements, ts.isFunctionDeclaration, ownerName);
    assert(
        owner.body && normalize(raw.slice(owner.getStart(source), owner.body.getStart(source))) === signature,
        ownerName + ' declaration drift',
    );
    const statements = [...owner.body.statements];
    const returned = one(statements, ts.isReturnStatement, ownerName + ' return');
    assert(returned.expression && ts.isObjectLiteralExpression(returned.expression), ownerName + ' return literal');

    const past = returnText(
        ['...packageJsonInfoCache'],
        [...groups.map((group) => '...' + group.cache), 'clear', 'update'],
    );
    const next = returnText(['...packageJsonInfoCache'], [...fields.values()]);
    const state = text(returned);
    assert(state === past || state === next, 'return literal drift or partial adaptation');
    const adapted = state === next;

    const at = statements.indexOf(returned);
    assert(at === setup.length + (adapted ? views.length : 0), 'view placement or partial adaptation');
    const opening = statements.slice(0, setup.length);
    assert(ts.isExpressionStatement(opening[0]) && ts.isExpressionStatement(opening[3]), 'cache setup kinds');
    assert(
        opening
            .slice(1, 3)
            .every((node) => ts.isVariableStatement(node) && node.declarationList.flags & ts.NodeFlags.Const),
        'cache const declaration kinds',
    );
    assert.deepEqual(opening.map(text), setup, 'cache setup drift');
    const aliases = statements.slice(setup.length, at);
    assert.deepEqual(aliases.map(text), adapted ? views : [], 'view type or initializer drift');
    const closures = statements.slice(at + 1);
    assert(closures.every(ts.isFunctionDeclaration), 'return helper kinds');
    assert.deepEqual(closures.map(text), localFunctions, 'return helper drift');

    // The complete set of owner statements is pinned above. Together the two consts,
    // return, closures and (when adapted) aliases account for every cache reference.
    if(adapted) return raw;
    const replacement = [...views, next].join('\n    ').replaceAll('\n', eol);
    return raw.slice(0, returned.getStart(source)) + replacement + raw.slice(returned.end);
}

module.exports = { plan };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    const tree = process.argv[2];
    const target = path.join(tree, file);
    const raw = fs.readFileSync(target, 'utf8');
    const after = plan(raw);
    if(after !== raw) {
        assert.equal(fs.readFileSync(target, 'utf8'), raw, 'source changed while planning');
        fs.writeFileSync(target, after);
    }
    console.log(JSON.stringify({ file, edits: after === raw ? 0 : 1, javascriptChanging: true }));
}
