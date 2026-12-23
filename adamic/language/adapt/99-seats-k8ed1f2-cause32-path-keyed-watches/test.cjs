'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync } = require('node:child_process');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { plan, relative } = require('./adapt.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs <tree produced by adamic/language/apply.sh>');
const tree = process.argv[2];
const ref = 'refs/stage3/99-seats-k8ed1f2-cause32-path-keyed-watches';
const field = 'directoryWatchesOfFailedLookups';
const beforeType = 'Map<string, DirectoryWatchesOfFailedLookup>';
const afterType = 'Map<Path, DirectoryWatchesOfFailedLookup>';
const beforeMember = 'directoryWatchesOfFailedLookups: Map<string, DirectoryWatchesOfFailedLookup>;';
const afterMember = 'directoryWatchesOfFailedLookups: Map<Path, DirectoryWatchesOfFailedLookup>;';

function snapshot(side) {
    return execFileSync('git', ['-C', tree, 'show', ref + '-' + side + ':' + relative], {
        encoding: 'utf8',
        maxBuffer: 4 * 1024 * 1024,
    });
}

function members(text) {
    const file = ts.createSourceFile(relative, text, ts.ScriptTarget.Latest, true);
    assert.equal(file.parseDiagnostics.length, 0);
    const interfaces = file.statements.filter(
        (node) => ts.isInterfaceDeclaration(node) && node.name.text === 'ResolutionCache',
    );
    assert.equal(interfaces.length, 1);
    return interfaces[0].members;
}

function fieldType(nodes) {
    const slots = nodes.filter((node) => node.name?.getText() === field);
    assert.equal(slots.length, 1);
    assert(ts.isPropertySignature(slots[0]));
    return slots[0].type.getText();
}

function once(text, from, to) {
    const pieces = text.split(from);
    assert.equal(pieces.length, 2, 'expected one copy of ' + from);
    return pieces.join(to);
}

let failures = 0;
function row(title, body) {
    try {
        body();
        console.log('PASS ' + title);
    }
    catch(error) {
        failures++;
        console.log('FAIL ' + title + ' :: ' + error.message.replace(/\n/g, ' '));
        // The line verify's Mutants step reads as this row's own failure, which a mutant's row names in its Red cell.
        console.log(
            '--- FAIL: TestPathKeyedWatches/' +
                title.replace(/[^A-Za-z0-9_.-]+/g, '_') +
                ' (' +
                error.message.split('\n')[0] +
                ')',
        );
    }
}

const before = snapshot('before');
const after = snapshot('after');
const oldMembers = members(before);
const newMembers = members(after);
function otherMembers(nodes) {
    return nodes.filter((node) => node.name?.getText() !== field).map((node) => [node.name?.getText(), node.getText()]);
}
row('before type', () => assert.equal(fieldType(oldMembers), beforeType, 'before type'));
row('after type', () => assert.equal(fieldType(newMembers), afterType, 'after type'));
row('every other member', () => {
    assert.equal(newMembers.length, oldMembers.length, 'ResolutionCache member count');
    assert.deepEqual(otherMembers(newMembers), otherMembers(oldMembers), 'every other member');
});
row('exact snapshot substitution', () =>
    assert.equal(after, once(before, beforeMember, afterMember), 'exact one-member substitution'),
);
row('snapshot replay', () => {
    assert.equal(plan(before), after);
    assert.equal(plan(after), after);
});
row('identical transpiled JavaScript', () => {
    const options = { compilerOptions: { target: ts.ScriptTarget.ES2020, module: ts.ModuleKind.ESNext } };
    assert.equal(ts.transpileModule(before, options).outputText, ts.transpileModule(after, options).outputText);
});

const eol = before.includes('\r\n') ? '\r\n' : '\n';
function withShadowedMap(text) {
    const producer =
        'export function createResolutionCache(resolutionHost: ResolutionCacheHost, rootDirForResolution: string, logChangesWhenResolvingModule: boolean): ResolutionCache {' +
        eol;
    const shadow =
        '    const Map = globalThis.Map as { new<K, V>(): Map<K, V> & { set(key: string, value: V): Map<K, V> } } & typeof globalThis.Map;';
    return once(text, producer, producer + shadow + eol);
}

const cases = [
    [
        'a',
        once(
            before,
            'new Map<Path, DirectoryWatchesOfFailedLookup>()',
            'new Map<string, DirectoryWatchesOfFailedLookup>()',
        ),
        /local Map key must be Path/,
    ],
    ['b', once(before, beforeMember, 'readonly ' + beforeMember), /member must be required and unmodified/],
    [
        'c',
        once(before, beforeMember, beforeMember + eol + '    ' + beforeMember),
        /expected exactly one directoryWatchesOfFailedLookups member/,
    ],
    [
        'd',
        once(
            before,
            beforeMember,
            'directoryWatchesOfFailedLookups: Map<string, DirectoryWatchesOfFailedLookup> | undefined;',
        ),
        /member must be Map/,
    ],
    [
        'e',
        once(before, eol + '        directoryWatchesOfFailedLookups,' + eol, eol),
        /expected exactly one returned directoryWatchesOfFailedLookups shorthand/,
    ],
    [
        'f',
        once(
            before,
            'const directoryWatchesOfFailedLookups = new Map<Path, DirectoryWatchesOfFailedLookup>();',
            'const directoryWatchesOfFailedLookups: Map<Path, DirectoryWatchesOfFailedLookup> & { set(key: string, value: DirectoryWatchesOfFailedLookup): Map<Path, DirectoryWatchesOfFailedLookup> } = new Map<Path, DirectoryWatchesOfFailedLookup>();',
        ),
        /local must infer its Map type/,
    ],
    ['g', withShadowedMap(before), /unexpected declaration of Map/],
];
for(const [letter, input, message] of cases) {
    row('refusal ' + letter, () => assert.throws(() => plan(input), message, 'refusal (' + letter + ')'));
}

const localProbe =
    'directoryWatchesOfFailedLookups.set("" as string, undefined as unknown as DirectoryWatchesOfFailedLookup);';
const memberProbe = 'cache.directoryWatchesOfFailedLookups.set(key, value);';

function proveLibMap(program, local, member) {
    const checker = program.getTypeChecker();
    const map = checker.resolveName('Map', undefined, ts.SymbolFlags.Type | ts.SymbolFlags.Value, false);
    const annotations = member.file.statements
        .filter(ts.isVariableStatement)
        .flatMap((node) => [...node.declarationList.declarations])
        .filter((node) => ts.isIdentifier(node.name) && node.name.text === 'zzLibMap');
    assert.equal(annotations.length, 1, 'check (1): expected one zzLibMap declaration');
    assert(annotations[0].type, 'check (1): missing zzLibMap type annotation');
    const reference = checker.getTypeFromTypeNode(annotations[0].type);
    assert(
        map &&
            reference.flags & ts.TypeFlags.Object &&
            reference.objectFlags & ts.ObjectFlags.Reference &&
            reference.target.getSymbol() === map &&
            checker.getTypeArguments(reference).length === 2,
        'check (1): expected a reference to global Map with two type arguments',
    );

    for(const [name, { call }] of [
        ['local', local],
        ['ResolutionCache member', member],
    ]) {
        assert(ts.isPropertyAccessExpression(call.expression), 'check (1): missing set receiver for ' + name);
        const receiver = checker.getTypeAtLocation(call.expression.expression);
        // Equal objects are the same instantiation from this checker.
        assert(
            receiver === reference,
            'check (1): ' +
                name +
                ' has type ' +
                checker.typeToString(receiver) +
                ', expected identity with ' +
                checker.typeToString(reference),
        );
    }
    console.log('PASS checker (1) both receivers have the reference Map type by identity');

    const constructor = checker.resolveName('MapConstructor', undefined, ts.SymbolFlags.Type, false);
    const libDir = path.dirname(ts.getDefaultLibFilePath(program.getCompilerOptions()));
    for(const [name, symbol] of [
        ['Map', map],
        ['MapConstructor', constructor],
    ]) {
        assert(symbol?.declarations?.length, 'check (2): missing declarations for ' + name);
        const names = new Set();
        for(const declaration of symbol.declarations) {
            const source = declaration.getSourceFile();
            const fileName = path.basename(source.fileName);
            assert(
                program.isSourceFileDefaultLibrary(source) &&
                    path.dirname(source.fileName) === libDir &&
                    /^lib\..+\.d\.ts$/.test(fileName),
                'check (2): ' + name + ' declaration outside stock lib: ' + fileName,
            );
            names.add(fileName);
        }
        console.log('LIB ' + name + ' ' + [...names].sort().join(', '));
    }
    console.log('PASS checker (2) Map and MapConstructor declarations are all in stock lib');
}

function proveSetKeys(root, label, extraRoots = []) {
    assert.equal(ts.version, '6.0.3');
    const start = performance.now();
    const compiler = path.join(root, 'src/compiler');
    const localFile = path.join(root, relative);
    const memberFile = path.join(compiler, 'zzKeyProbe.ts');
    const text = fs.readFileSync(localFile, 'utf8');
    const declaration = 'const directoryWatchesOfFailedLookups = new Map<Path, DirectoryWatchesOfFailedLookup>();';
    const localPathProbe =
        'directoryWatchesOfFailedLookups.set(resolutionHost.toPath(""), undefined as unknown as DirectoryWatchesOfFailedLookup);';
    fs.writeFileSync(
        localFile,
        once(text, declaration, declaration + eol + '    ' + localProbe + eol + '    ' + localPathProbe),
    );
    fs.writeFileSync(
        memberFile,
        [
            'import { type ResolutionCache, type DirectoryWatchesOfFailedLookup, type Path } from "./_namespaces/ts.js";',
            'export function probe(cache: ResolutionCache, key: string, value: DirectoryWatchesOfFailedLookup): void {',
            '    ' + memberProbe,
            '}',
            'export declare const zzLibMap: Map<Path, DirectoryWatchesOfFailedLookup>;',
            'export function probePath(cache: ResolutionCache, key: Path, value: DirectoryWatchesOfFailedLookup): void {',
            '    ' + memberProbe,
            '}',
            '',
        ].join('\n'),
    );

    const configFile = path.join(compiler, 'tsconfig.json');
    const config = ts.readConfigFile(configFile, ts.sys.readFile);
    assert(!config.error, config.error && ts.flattenDiagnosticMessageText(config.error.messageText, '\n'));
    const parsed = ts.parseJsonConfigFileContent(config.config, ts.sys, compiler, undefined, configFile);
    const program = ts.createProgram({
        rootNames: [...new Set([...parsed.fileNames, memberFile, ...extraRoots])],
        options: parsed.options,
        projectReferences: parsed.projectReferences,
    });
    const diagnostics = [...parsed.errors, ...ts.getPreEmitDiagnostics(program)];
    console.log('PROGRAM ' + label + ' build seconds=' + ((performance.now() - start) / 1000).toFixed(3));

    function probe(fileName, functionName, statementText) {
        const file = program.getSourceFile(fileName);
        assert(file, 'missing probe source ' + fileName);
        const owners = file.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === functionName,
        );
        assert.equal(owners.length, 1, 'expected one probe owner ' + functionName);
        const matches = owners[0].body?.statements.filter((node) => node.getText(file) === statementText);
        assert.equal(matches?.length, 1, 'expected one call in ' + functionName);
        const statement = matches[0];
        assert(ts.isExpressionStatement(statement) && ts.isCallExpression(statement.expression));
        const call = statement.expression;
        assert.equal(call.arguments.length, 2);
        return { file, call, key: call.arguments[0], errors: 0 };
    }

    const probes = new Map([
        ['local', probe(localFile, 'createResolutionCache', localProbe)],
        ['ResolutionCache member', probe(memberFile, 'probe', memberProbe)],
    ]);
    for(const diagnostic of diagnostics) {
        const file = diagnostic.file;
        const location =
            file && diagnostic.start !== undefined ? file.getLineAndCharacterOfPosition(diagnostic.start) : undefined;
        const position = location
            ? path.relative(root, file.fileName) + ':' + (location.line + 1) + ':' + (location.character + 1)
            : '<no position>';
        const message =
            position + ' TS' + diagnostic.code + ' ' + ts.flattenDiagnosticMessageText(diagnostic.messageText, '\n');
        console.log('DIAGNOSTIC ' + label + ' ' + message);
        const rejected = [...probes.values()].find(
            ({ file: source, key }) =>
                file === source &&
                diagnostic.start === key.getStart(source) &&
                diagnostic.length === key.getWidth(source),
        );
        assert(
            rejected &&
                diagnostic.category === ts.DiagnosticCategory.Error &&
                (diagnostic.code === 2345 || diagnostic.code === 2769),
            'unexpected probe diagnostic: ' + message,
        );
        assert.equal(++rejected.errors, 1, 'multiple diagnostics on one key argument');
    }

    const accepted = [...probes].filter(([, result]) => result.errors === 0);
    if(label === 'clean') {
        const checker = program.getTypeChecker();
        for(const [name, { call }] of accepted) {
            const signature = checker.getResolvedSignature(call);
            console.log(
                'COMPILED clean ' +
                    name +
                    ': ' +
                    call.getText() +
                    ' -> ' +
                    (signature ? checker.signatureToString(signature) : '<no resolved signature>'),
            );
        }
    }
    assert(
        accepted.length === 0,
        label + ' compiled plain-string probes: ' + accepted.map(([name]) => name).join(', '),
    );
    // Any diagnostic on either Path-key call would have failed the probe loop.
    console.log('PROBES ' + label + ' both string keys rejected and both Path keys accepted');
    proveLibMap(program, probes.get('local'), probes.get('ResolutionCache member'));
}

const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'cause32-proof-'));
try {
    const clean = path.join(scratch, 'clean');
    fs.mkdirSync(clean);
    execFileSync(
        'bash',
        [
            '-o',
            'pipefail',
            '-c',
            'git -C "$1" archive "$2" package.json src/tsconfig-base.json src/compiler | tar -x -C "$3"',
            'cause32-archive',
            tree,
            ref + '-after',
            clean,
        ],
        { stdio: 'inherit' },
    );
    const types = path.dirname(require.resolve('@types/node/package.json'));
    fs.symlinkSync(path.resolve(types, '../..'), path.join(clean, 'node_modules'), 'dir');

    row('plain string refused at both keys', () => {
        const control = path.join(scratch, 'control');
        fs.cpSync(clean, control, { recursive: true, verbatimSymlinks: true });
        proveSetKeys(control, 'clean');
    });

    row('refusal p1 shadowed constructor', () => {
        const shadowed = path.join(scratch, 'shadowed');
        fs.cpSync(clean, shadowed, { recursive: true, verbatimSymlinks: true });
        fs.writeFileSync(path.join(shadowed, relative), withShadowedMap(after));
        assert.throws(() => proveSetKeys(shadowed, 'p1'), { message: 'p1 compiled plain-string probes: local' });
    });

    row('refusal p2 merged global Map', () => {
        const merged = path.join(scratch, 'merged');
        fs.cpSync(clean, merged, { recursive: true, verbatimSymlinks: true });
        const globalFile = path.join(merged, 'src/compiler/zzMergedMap.ts');
        fs.writeFileSync(
            globalFile,
            'export {};\ndeclare global { interface Map<K, V> { set(key: string, value: V): this; } }\n',
        );
        assert.throws(() => proveSetKeys(merged, 'p2', [globalFile]), {
            message: 'p2 compiled plain-string probes: local, ResolutionCache member',
        });
    });

    row('refusal p3 generic global Map', () => {
        const generic = path.join(scratch, 'generic');
        fs.cpSync(clean, generic, { recursive: true, verbatimSymlinks: true });
        const genericFile = path.join(generic, 'src/compiler/zzGenericMap.ts');
        fs.writeFileSync(
            genericFile,
            'export {};\ndeclare global { interface Map<K, V> { set<S extends string>(key: S, value: V): this; } }\n',
        );
        assert.throws(() => proveSetKeys(generic, 'p3', [genericFile]), {
            message: 'p3 compiled plain-string probes: local, ResolutionCache member',
        });
    });

    row('refusal p4 arity merge', () => {
        const arity = path.join(scratch, 'arity');
        fs.cpSync(clean, arity, { recursive: true, verbatimSymlinks: true });
        const reviewFile = path.join(arity, 'src/compiler/zzReviewMap.ts');
        fs.writeFileSync(
            reviewFile,
            'export {};\ndeclare global { interface Map<K, V> { set(key: string, value: V, witness: true): this; } }\n',
        );
        assert.throws(() => proveSetKeys(arity, 'p4', [reviewFile]), {
            message: 'check (2): Map declaration outside stock lib: zzReviewMap.ts',
        });
    });
}
finally {
    fs.rmSync(scratch, { recursive: true, force: true });
}
process.exitCode = failures ? 1 : 0;
