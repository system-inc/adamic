'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const vm = require('node:vm');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { paths, plan } = require('./adapt.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
assert.equal(ts.version, '6.0.3');
const tree = process.argv[2];
const resolver = 'src/compiler/moduleNameResolver.ts';
const utilities = 'src/compiler/utilities.ts';
const extensionHelpers = 'src/compiler/path.ts';
const coreHelpers = 'src/compiler/core.ts';
const ref = 'refs/stage3/99-seats-yt4k145-optional-strings';
const read = (side) =>
    Object.fromEntries(
        [resolver, utilities, extensionHelpers, coreHelpers].map((file) => [
            file,
            execFileSync('git', ['-C', tree, 'show', ref + '-' + side + ':' + file], { encoding: 'utf8' }),
        ]),
    );
const before = read('before');
const after = read('after');
const extractorBefore = [
    'export function tryExtractTSExtension(fileName: string): string | undefined {',
    '    return find(supportedTSExtensionsForExtractExtension, extension => fileExtensionIs(fileName, extension));',
    '}',
].join('\n');
const extractorAfter = [
    'export function tryExtractTSExtension(fileName: string): Extension | undefined {',
    '    return find(supportedTSExtensionsForExtractExtension, extension => fileExtensionIs(fileName, extension));',
    '}',
].join('\n');
const castBefore = 'const ext = tryExtractTSExtension(candidate) as Extension;';
const castAfter = 'const ext = tryExtractTSExtension(candidate)!;';
const guard = [
    'extensions & Extensions.TypeScript && fileExtensionIsOneOf(candidate, supportedTSImplementationExtensions) ||',
    '        extensions & Extensions.Declaration && fileExtensionIsOneOf(candidate, supportedDeclarationExtensions)',
].join('\n');
const preceding = 'const result = tryFile(candidate, onlyRecordFailures, state);';
const edits = [
    ['extractor', utilities, extractorBefore, extractorAfter],
    ['resolver cast', resolver, castBefore, castAfter],
];

let failed = 0;
function row(label, check) {
    try {
        check();
        console.log('PASS ' + label);
    }
    catch(error) {
        failed++;
        console.log('FAIL ' + label + ': ' + error.message.split('\n')[0]);
    }
}

function ending(text, snippet) {
    return text.includes('\r\n') ? snippet.replaceAll('\n', '\r\n') : snippet;
}

function replaceOnce(text, original, replacement) {
    const needle = ending(text, original);
    assert.equal(text.split(needle).length, 2, original);
    return text.replace(needle, () => ending(text, replacement));
}

function emit(fileName, source) {
    return ts.transpileModule(source, {
        fileName,
        compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2020 },
    }).outputText;
}

row('exported input paths', () => assert.deepEqual(paths, [resolver, utilities, extensionHelpers, coreHelpers]));
for(const [label, file, original, replacement] of edits) {
    row(label + ' before statement', () => assert.equal(before[file].split(ending(before[file], original)).length, 2));
    row(label + ' after statement', () => assert.equal(after[file].split(ending(after[file], replacement)).length, 2));
}
row('snapshot edits byte for byte', () => {
    const expected = { ...before };
    for(const [, file, original, replacement] of edits) {
        expected[file] = replaceOnce(expected[file], original, replacement);
    }
    assert.deepEqual(after, expected);
});
row('application', () => assert.deepEqual(plan(before), after));
row('replay', () => assert.deepEqual(plan(after), after));
for(const file of [resolver, utilities]) {
    row('JavaScript identity ' + file, () => assert.equal(emit(file, before[file]), emit(file, after[file])));
}

row('extension witness', () => {
    const exports = {};
    vm.runInNewContext(
        emit(utilities, after[utilities]),
        {
            exports,
            require(name) {
                assert.equal(name, './_namespaces/ts.js');
                return ts;
            },
        },
        { filename: 'utilities.js' },
    );
    const implementation = Array.from(exports.supportedTSImplementationExtensions);
    const declaration = Array.from(exports.supportedDeclarationExtensions);
    assert.deepEqual(implementation, ['.ts', '.cts', '.mts', '.tsx']);
    assert.deepEqual(declaration, ['.d.ts', '.d.cts', '.d.mts']);
    for(const extension of [...implementation, ...declaration]) {
        const name = 'a' + extension;
        assert.equal(ts.fileExtensionIs(name, extension), true);
        assert.equal(exports.tryExtractTSExtension(name), extension);
    }
    assert.equal(exports.tryExtractTSExtension('a.d.ts'), '.d.ts');
    assert.equal(exports.tryExtractTSExtension('a.d.mts.ts'), '.ts');
    assert.equal(exports.tryExtractTSExtension('a.js'), undefined);
});

function refusal(label, file, original, replacement, message) {
    row(label, () => {
        const changed = { ...before, [file]: replaceOnce(before[file], original, replacement) };
        assert.throws(() => plan(changed), { message });
    });
}
for(const [name, original] of [
    [
        'supportedTSExtensionsForExtractExtension',
        'const supportedTSExtensionsForExtractExtension: readonly Extension[] = [Extension.Dts, Extension.Dcts, Extension.Dmts, Extension.Cts, Extension.Mts, Extension.Ts, Extension.Tsx];',
    ],
    [
        'supportedDeclarationExtensions',
        'export const supportedDeclarationExtensions: readonly Extension[] = [Extension.Dts, Extension.Dcts, Extension.Dmts];',
    ],
    [
        'supportedTSImplementationExtensions',
        'export const supportedTSImplementationExtensions: readonly Extension[] = [Extension.Ts, Extension.Cts, Extension.Mts, Extension.Tsx];',
    ],
]) {
    refusal(
        name + ' drift',
        utilities,
        original,
        original.replace(/Extension\.([DT])/, (_, member) => 'Extension.' + member.toLowerCase()),
        name + ' statement changed',
    );
}
refusal(
    'extractor drift',
    utilities,
    extractorBefore,
    extractorBefore.replace('return find', 'return Find'),
    'tryExtractTSExtension declaration changed',
);
refusal(
    'extractor @internal drift',
    utilities,
    [
        ' * Return ".ts", ".d.ts", or ".tsx", if that is the extension.',
        ' *',
        ' * @internal',
        ' */',
        'export function tryExtractTSExtension',
    ].join('\n'),
    [
        ' * Return ".ts", ".d.ts", or ".tsx", if that is the extension.',
        ' *',
        ' */',
        'export function tryExtractTSExtension',
    ].join('\n'),
    'tryExtractTSExtension must have one @internal tag',
);
refusal(
    'guard drift',
    resolver,
    guard,
    guard.replace('Extensions.TypeScript', 'Extensions.typeScript'),
    'extension guard changed',
);
row('lookup predecessor drift', () => {
    const original = preceding + '\n        ' + castBefore;
    const replacement = preceding.replace('tryFile', 'TryFile') + '\n        ' + castBefore;
    const changed = { ...before, [resolver]: replaceOnce(before[resolver], original, replacement) };
    assert.throws(() => plan(changed), { message: 'extension lookup predecessor changed' });
});
refusal(
    'resolver cast drift',
    resolver,
    castBefore,
    castBefore.replace('as Extension', 'as extension'),
    'extension cast statement changed',
);
refusal('partly adapted extractor', utilities, extractorBefore, extractorAfter, 'partially adapted optional strings');
refusal('partly adapted resolver', resolver, castBefore, castAfter, 'partially adapted optional strings');

const resolverOpening =
    'function loadFileNameFromPackageJsonField(extensions: Extensions, candidate: string, packageJsonValue: string | undefined, onlyRecordFailures: boolean, state: ModuleResolutionState): PathAndExtension | undefined {';
const drift =
    '    const fileExtensionIsOneOf = (name: string, extensions: readonly Extension[]): boolean => extensions === supportedTSImplementationExtensions && name.endsWith(".json") || extensions.some(ext => fileExtensionIs(name, ext));';
const bindingDrift = /^proof binding: fileExtensionIsOneOf at src\/compiler\/moduleNameResolver\.ts:\d+:\d+$/;
for(const [label, snapshot] of [
    ['application', before],
    ['replay', after],
]) {
    row('resolver shadow on ' + label, () => {
        const changed = {
            ...snapshot,
            [resolver]: replaceOnce(snapshot[resolver], resolverOpening, resolverOpening + '\n' + drift),
        };
        assert.throws(() => plan(changed), { message: bindingDrift });
    });
}
// A shadow whose body mentions no table, so only the binding screen refuses it
// (Diagnostics' should 2, Nov 30 on #yt4k145).
row('resolver shadow with no table mention', () => {
    const tableless = '    const fileExtensionIsOneOf = (name: string, extensions: readonly Extension[]) => true;';
    const changed = {
        ...before,
        [resolver]: replaceOnce(before[resolver], resolverOpening, resolverOpening + '\n' + tableless),
    };
    assert.throws(() => plan(changed), { message: bindingDrift });
});
row('added implementation table mention', () => {
    const changed = {
        ...before,
        [resolver]: replaceOnce(
            before[resolver],
            resolverOpening,
            resolverOpening + '\n    const extra = supportedTSImplementationExtensions;',
        ),
    };
    assert.throws(() => plan(changed), {
        message:
            /^table mention: supportedTSImplementationExtensions at src\/compiler\/moduleNameResolver\.ts:\d+:\d+$/,
    });
});
row('added quoted table mention', () => {
    const changed = {
        ...before,
        [resolver]: replaceOnce(
            before[resolver],
            resolverOpening,
            resolverOpening +
                '\n    const extra = require("./_namespaces/ts.js")["supportedTSImplementationExtensions"];',
        ),
    };
    assert.throws(() => plan(changed), {
        message:
            /^table mention: supportedTSImplementationExtensions at src\/compiler\/moduleNameResolver\.ts:\d+:\d+$/,
    });
});
refusal(
    'extractor const shadow',
    utilities,
    extractorBefore,
    extractorBefore.replace(
        '    return find',
        '    const fileExtensionIs = (name: string, ext: string) => false;\n    return find',
    ),
    /^proof binding: fileExtensionIs at src\/compiler\/utilities\.ts:\d+:\d+$/,
);
refusal(
    'extractor parameter shadow',
    utilities,
    extractorBefore,
    extractorBefore.replace(
        '(fileName: string)',
        '(fileName: string, fileExtensionIs: (name: string, ext: string) => boolean)',
    ),
    /^proof binding: fileExtensionIs at src\/compiler\/utilities\.ts:\d+:\d+$/,
);
refusal(
    'extension predicate helper drift',
    extensionHelpers,
    '    return path.length > extension.length && endsWith(path, extension);',
    '    return path.length < extension.length && endsWith(path, extension);',
    /^proof helper: fileExtensionIs at src\/compiler\/path\.ts:\d+:\d+$/,
);
refusal(
    'extension list helper drift',
    extensionHelpers,
    'export function fileExtensionIsOneOf(path: string, extensions: readonly string[]): boolean {\n' +
        '    for (const extension of extensions) {\n        if (fileExtensionIs(path, extension)) {',
    'export function fileExtensionIsOneOf(path: string, extensions: readonly string[]): boolean {\n' +
        '    for (const extension of extensions) {\n        if (!fileExtensionIs(path, extension)) {',
    /^proof helper: fileExtensionIsOneOf at src\/compiler\/path\.ts:\d+:\d+$/,
);

refusal(
    'find helper drift',
    coreHelpers,
    'export function find<T>(array: readonly T[] | undefined, predicate: (element: T, index: number) => boolean, startIndex?: number): T | undefined {',
    'export function find<T>(array: readonly T[] | undefined, predicate: (element: T, index: number) => boolean, startIndex?: number): T | undefined { /* drift */',
    /^proof helper: find at src\/compiler\/core\.ts:\d+:\d+$/,
);
refusal(
    'some helper drift',
    coreHelpers,
    'export function some<T>(array: readonly T[] | undefined, predicate?: (value: T) => boolean): boolean {',
    'export function some<T>(array: readonly T[] | undefined, predicate?: (value: T) => boolean): boolean { /* drift */',
    /^proof helper: some at src\/compiler\/core\.ts:\d+:\d+$/,
);
refusal(
    'endsWith helper drift',
    coreHelpers,
    'const expectedPos = str.length - suffix.length;',
    'const expectedPos = str.length + suffix.length;',
    /^proof helper: endsWith at src\/compiler\/core\.ts:\d+:\d+$/,
);
refusal(
    'fresh array helper drift',
    resolver,
    'function extensionsToExtensionsArray(extensions: Extensions) {',
    'function extensionsToExtensionsArray(extensions: Extensions) { /* drift */',
    /^proof helper: extensionsToExtensionsArray at src\/compiler\/moduleNameResolver\.ts:\d+:\d+$/,
);

for(const [label, snapshot, file] of [
    ['resolver mixed endings on application', before, resolver],
    ['utilities mixed endings on application', before, utilities],
    ['resolver mixed endings on replay', after, resolver],
]) {
    row(label, () => {
        const boundary = '"./_namespaces/ts.js";\r\n\r\n';
        assert(snapshot[file].includes(boundary));
        const changed = { ...snapshot, [file]: snapshot[file].replace(boundary, '"./_namespaces/ts.js";\r\n\n') };
        assert.throws(() => plan(changed), { message: file + ' line endings' });
    });
}

process.exitCode = Number(failed > 0);
