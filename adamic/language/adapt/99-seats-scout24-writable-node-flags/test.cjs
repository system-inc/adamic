'use strict';

const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: test.cjs APPLIED_TREE');
const applied = path.resolve(process.argv[2]);
const adapter = path.join(__dirname, 'adapt.cjs');
const ref = 'refs/stage3/99-seats-scout24-writable-node-flags';
const sixth = 'src/compiler/zzFlagsForm.ts';
const edited = 'src/compiler/utilities.ts';

function run(command, args, options) {
    const result = spawnSync(command, args, { encoding: 'utf8', timeout: 60000, ...options });
    if(result.error) throw result.error;
    if(result.status === null) throw new Error(`${command} stopped by ${result.signal}`);
    return result;
}

function extract(root, side) {
    const dir = path.join(root, side);
    const archive = path.join(root, `${side}.tar`);
    fs.mkdirSync(dir);
    const exported = run('git', ['-C', applied, 'archive', '--output=' + archive, `${ref}-${side}`, 'src']);
    assert.equal(exported.status, 0, `git archive ${side}`);
    const unpacked = run('tar', ['-xf', archive, '-C', dir]);
    assert.equal(unpacked.status, 0, `tar ${side}`);
    fs.unlinkSync(archive);
    return dir;
}

function hashes(tree) {
    const entries = fs.readdirSync(path.join(tree, 'src'), { recursive: true, withFileTypes: true });
    const files = entries.filter((entry) => entry.isFile());
    return new Map(
        files.map((entry) => {
            const file = path.join(entry.parentPath, entry.name);
            const digest = crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex');
            return [path.relative(tree, file), digest];
        }),
    );
}

function equalHashes(actual, expected) {
    for(const [file, digest] of expected) {
        if(actual.get(file) !== digest) throw new Error(`changed or missing file ${file}`);
    }
    for(const file of actual.keys()) {
        if(!expected.has(file)) throw new Error(`unexpected file ${file}`);
    }
}

function checkControl(result, declarations, casts, kinds) {
    assert.equal(result.status, 0, 'adapter exit');
    const { declarationEdits, castEdits, kindEdits } = JSON.parse(result.stdout);
    assert.equal(declarationEdits, declarations, 'declaration edits');
    assert.equal(castEdits, casts, 'cast edits');
    assert.equal(kindEdits, kinds, 'kind skip edits');
}

function appendFixture(tree, file, expression, setup, qualified, offset) {
    const target = path.join(tree, file);
    let prefix = '';
    if(file === edited) {
        const existing = fs.readFileSync(target, 'utf8');
        const imports = existing.match(/import \{[\s\S]*?\} from "\.\/_namespaces\/ts\.js";/);
        assert(imports && /^    type Node,\r?$/m.test(imports[0]), 'utilities.ts must import Node');
        assert(
            /^export type Mutable<T extends object> = \{ -readonly \[K in keyof T\]: T\[K\]; \};\r?$/m.test(existing),
            'utilities.ts must declare Mutable',
        );
        prefix = existing + '\n';
    }
    else {
        prefix = 'import { Mutable, Node } from "./_namespaces/ts.js";\n';
    }
    if(qualified) prefix += 'import * as Scope from "./_namespaces/ts.js";\n';
    const lines = ['export function zzFlagsForm(node: Node): void {', ...setup, `    ${expression} |= 1;`, '}', ''];
    fs.writeFileSync(target, prefix + lines.join('\n'));
    const line = prefix.split('\n').length + 1 + setup.length;
    return `${file}:${line}:${5 + offset}`;
}

const unexpected = 'unexpected Node flags write';
const unresolved = 'unexpected unresolved flags write';
const keyed = 'unexpected keyed flags write';
const forms = [
    ['qualified', '(node as Scope.Mutable<typeof node>).flags', []],
    ['angle-bracket', '(<Mutable<typeof node>>node).flags', []],
    ['extra-parentheses', '((node as Mutable<typeof node>)).flags', []],
    ['alias', 'view.flags', ['    const view = node as Mutable<typeof node>;']],
];
const probes = [
    ['type alias', '(node as M).flags', ['    type M = Mutable<Node>;']],
    ['conditional receiver', '(pick ? (node as Mutable<Node>) : node).flags', ['    const pick = node.pos > 0;']],
    ['call receiver', 'id(node as Mutable<Node>).flags', ['    function id<T>(value: T): T { return value; }']],
    ['property receiver', 'holder.view.flags', ['    const holder = { view: node as Mutable<Node> };']],
    ['alias of alias', 'copy.flags', ['    const view = node as Mutable<Node>;', '    const copy = view;']],
    ['assigned alias', 'view.flags', ['    let view;', '    view = node as Mutable<Node>;']],
    ['non-null initializer', 'view.flags', ['    const view = (node as Mutable<Node>)!;']],
];
const edges = [
    ['template key', '(node as Mutable<Node>)[`flags`]', unexpected, []],
    ['any receiver', '(node as any).flags', unresolved, []],
    ['unresolved name', 'missingFlagsHolder.flags', unresolved, []],
    ['literal-typed key', '(node as Mutable<Node>)[key]', keyed, ['    const key: "flags" = "flags";']],
    ['string key', '(node as Mutable<Node>)[key]', keyed, ['    const key: string = "flags";']],
];

const factory = 'src/compiler/factory/nodeFactory.ts';
const optionalChain = 'node.flags |= NodeFlags.OptionalChain;';
const cloneFlags = 'clone.flags |= node.flags & ~NodeFlags.Synthesized;';
function editPinned(tree, file, owner, statement, edit, kind = unexpected) {
    const target = path.join(tree, file);
    const text = fs.readFileSync(target, 'utf8');
    const header = owner === undefined ? statement : `function ${owner}(`;
    const start = text.indexOf(header);
    assert(start !== -1 && text.indexOf(header, start + header.length) === -1, `expected one ${header}`);
    const at = owner === undefined ? start : text.indexOf(statement, start + header.length);
    assert(at !== -1, `missing pinned statement in ${owner}`);
    const lineStart = text.lastIndexOf('\n', at) + 1;
    const newline = text.indexOf('\n', at);
    const lineEnd = newline + 1;
    assert(newline !== -1, `missing newline in ${owner}`);
    const [modified, writeAt] = edit(text, at, lineStart, lineEnd);
    fs.writeFileSync(target, modified);
    if(writeAt === undefined) return `missing pinned Node flags write in ${file}`;
    const line = modified.slice(0, writeAt).split('\n').length;
    const column = writeAt - modified.lastIndexOf('\n', writeAt);
    return `${kind} at ${file}:${line}:${column}`;
}

function replaceFixture(text, original, replacement) {
    assert.equal(text.split(original).length, 2, original.slice(0, 100));
    return text.replace(original, () => replacement);
}

function fixturePlace(file, text, at) {
    const line = text.slice(0, at).split('\n').length;
    const column = at - text.lastIndexOf('\n', at);
    return `${file}:${line}:${column}`;
}

// Adamic's ruling on #db79g62: cloneNode's and cloneSourceFileWorker's copy loops skip "kind" first. The witness
// compiles each owner's pinned -before text, tsc's own, and its -after text, and runs both in Node on nodes tsc's
// objectAllocator built, recording every write each makes to its fresh node. It reads owners.json, not the tree, since
// the adapter refuses any tree whose owners differ from those texts.
const kindLoops = new Map([
    ['cloneNode', 'key'],
    ['cloneSourceFileWorker', 'p'],
]);
const pinnedKindOwners = new Map(
    require('./owners.json')
        .filter((entry) => entry.file === factory && kindLoops.has(entry.function))
        .map((entry) => [entry.function, { before: entry.before, after: entry.after }]),
);
const kindSkip = (variable) =>
    `            if (${variable} === "kind") {\r\n                continue;\r\n            }\r\n`;
// The -before text with its flags write cast dropped, the one other change this adapter makes inside cloneNode.
const castFreeOwner = (text) => text.replace(/\((\w+) as Mutable<\w+>\)\.flags/g, '$1.flags');

function kindLoop(name, text) {
    const source = ts.createSourceFile(factory, text, ts.ScriptTarget.Latest, true);
    const loops = [];
    (function visit(node) {
        if(ts.isForInStatement(node)) loops.push(node);
        ts.forEachChild(node, visit);
    })(source);
    assert.equal(loops.length, 1, `${name}: expected one for...in loop`);
    assert.equal(loops[0].initializer.getText(source), `const ${kindLoops.get(name)}`, `${name}: loop variable`);
    assert(ts.isBlock(loops[0].statement), `${name}: loop body`);
    return { source, statements: loops[0].statement.statements };
}

function kindShape(versions) {
    for(const [name, variable] of kindLoops) {
        const { before, after } = versions.get(name);
        kindLoop(name, before);
        assert(!before.includes('=== "kind"'), `${name}: the -before text already skips kind`);
        const {
            source,
            statements: [skip],
        } = kindLoop(name, after);
        const start = skip.getStart(source);
        const lineStart = after.lastIndexOf('\n', start) + 1;
        const indent = after.slice(lineStart, start);
        assert(/^[ \t]+$/.test(indent), `${name}: skip indentation`);
        assert.equal(
            skip.getText(source),
            `if (${variable} === "kind") {\r\n${indent}    continue;\r\n${indent}}`,
            `${name}: the loop's first statement is not the kind skip`,
        );
        assert.equal(after.slice(skip.end, skip.end + 2), '\r\n', `${name}: skip line ending`);
        assert(
            after.slice(0, lineStart) + after.slice(skip.end + 2) === castFreeOwner(before),
            `${name}: more than the kind skip changed`,
        );
    }
}

// Each fresh node a Proxy that records the key of every write made to it after the allocator built it.
function recordingFactory(writes) {
    const base = ts.createBaseNodeFactory();
    const record = (node) =>
        new Proxy(node, {
            set(target, key, value) {
                writes.push(key);
                return Reflect.set(target, key, value);
            },
            defineProperty(target, key, descriptor) {
                writes.push(key);
                return Reflect.defineProperty(target, key, descriptor);
            },
        });
    return {
        createBaseNode: (kind) => record(base.createBaseNode(kind)),
        createBaseTokenNode: (kind) => record(base.createBaseTokenNode(kind)),
        createBaseSourceFileNode: (kind) => record(base.createBaseSourceFileNode(kind)),
    };
}

// The owner as Node runs it: its text transpiled alone, with tsc's own helpers. Inputs reach the copy loop only, so
// the identifier and source file branches of cloneNode are stand-ins that throw.
function compiledOwner(name, text, writes) {
    const output = ts.transpileModule(text, {
        compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.None },
    }).outputText;
    const outside = () => {
        throw new Error(`${name}: an input left the copy loop's branch`);
    };
    const scope = {
        baseFactory: recordingFactory(writes),
        hasProperty: ts.hasProperty,
        NodeFlags: ts.NodeFlags,
        SyntaxKind: ts.SyntaxKind,
        isNodeKind: ts.isNodeKind,
        setOriginal: ts.setOriginalNode,
        isSourceFile: ts.isSourceFile,
        isGeneratedIdentifier: ts.isGeneratedIdentifier,
        isIdentifier: ts.isIdentifier,
        isGeneratedPrivateIdentifier: ts.isGeneratedPrivateIdentifier,
        isPrivateIdentifier: ts.isPrivateIdentifier,
        cloneSourceFile: outside,
        cloneGeneratedIdentifier: outside,
        cloneIdentifier: outside,
        cloneGeneratedPrivateIdentifier: outside,
        clonePrivateIdentifier: outside,
    };
    return new Function(...Object.keys(scope), `${output}\nreturn ${name};`)(...Object.values(scope));
}

function witnessClones(versions, name, inputs) {
    assert(inputs.length > 0, `${name}: no inputs`);
    for(const input of inputs) {
        const own = Object.getOwnPropertyDescriptor(input, 'kind');
        assert(own && 'value' in own && own.enumerable, `${name}: kind is not an own enumerable data property`);
        const stockWrites = [];
        const adaptedWrites = [];
        const stock = compiledOwner(name, versions.get(name).before, stockWrites)(input);
        const adapted = compiledOwner(name, versions.get(name).after, adaptedWrites)(input);
        const label = `${name} on ${ts.SyntaxKind[input.kind]}`;
        assert.equal(Object.getPrototypeOf(adapted), Object.getPrototypeOf(stock), `${label}: prototypes differ`);
        assert.deepEqual(Reflect.ownKeys(adapted), Reflect.ownKeys(stock), `${label}: own keys or their order differ`);
        for(const key of Reflect.ownKeys(stock)) {
            assert(Object.is(adapted[key], stock[key]), `${label}: ${String(key)} differs`);
        }
        assert.deepEqual(adaptedWrites, stockWrites, `${label}: the loops wrote different keys`);
        assert(!stockWrites.includes('kind') && !adaptedWrites.includes('kind'), `${label}: a loop wrote kind`);
        assert.equal(adapted.kind, input.kind, `${label}: the clone's kind`);
    }
}

// A program bound and checked in memory, with no lib and no file outside it, so its nodes carry symbols, locals and
// flow nodes as tsc's own clones meet them.
function boundSourceFile() {
    const fileName = '/review/witness.ts';
    const text = [
        'import { other, type Shape } from "./other";',
        '/** The witness. */',
        'export function sum(first: number, ...rest: number[]): number {',
        '    let total = first;',
        '    for (const value of rest) { if (value > 0) { total += value; } }',
        '    return total ?? other?.size;',
        '}',
        'export class Box<T extends Shape> { private readonly items: T[] = []; get(index: number): T | undefined { return this.items[index]; } }',
        'export const pick = <K extends keyof Shape>(shape: Shape, key: K) => ({ ...shape, key, label: `${String(key)}!` });',
        '',
    ].join('\n');
    const host = {
        getSourceFile: (name) =>
            name === fileName ? ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true) : undefined,
        getDefaultLibFileName: () => '/review/lib.d.ts',
        writeFile: () => {
            throw new Error('the witness program wrote a file');
        },
        getCurrentDirectory: () => '/review',
        getCanonicalFileName: (name) => name,
        useCaseSensitiveFileNames: () => true,
        getNewLine: () => '\n',
        fileExists: (name) => name === fileName,
        readFile: () => undefined,
    };
    const program = ts.createProgram([fileName], { noLib: true, noResolve: true, types: [] }, host);
    program.getSemanticDiagnostics();
    return program.getSourceFile(fileName);
}

function parsedNode(text, test) {
    const found = [];
    (function visit(node) {
        if(test(node)) found.push(node);
        ts.forEachChild(node, visit);
    })(ts.createSourceFile('/review/parsed.ts', text, ts.ScriptTarget.Latest, true));
    assert(found.length > 0, `no node in ${text}`);
    return found[0];
}

// The rows, as checks over a version of the two owners' texts, so a wrong version can name the rows it turns red.
function kindChecks(versions) {
    const loopNodes = () => {
        const nodes = [];
        (function visit(node) {
            if(!ts.isSourceFile(node) && !ts.isIdentifier(node) && !ts.isPrivateIdentifier(node)) nodes.push(node);
            ts.forEachChild(node, visit);
        })(boundSourceFile());
        return nodes;
    };
    return [
        ['kind skip opens each copy loop', () => kindShape(versions)],
        [
            'kind witness cloneNode, every node of a bound program',
            () => witnessClones(versions, 'cloneNode', loopNodes()),
        ],
        [
            'kind witness cloneNode, a node with extra own keys',
            () => {
                const call = parsedNode('other?.<number>(1, ...rest);', ts.isCallExpression);
                const prototype = Object.create(Object.getPrototypeOf(call), {
                    reviewInherited: { value: 'inherited', enumerable: true },
                });
                const input = Object.assign(Object.create(prototype), call, {
                    reviewExtra: 'extra',
                    reviewList: [1, 2],
                });
                Object.defineProperty(input, 'reviewHidden', { value: 'hidden', enumerable: false });
                witnessClones(versions, 'cloneNode', [input]);
            },
        ],
        [
            'kind witness cloneNode, kind an own data property enumerated last',
            () => {
                const binary = parsedNode('left + right;', ts.isBinaryExpression);
                const input = Object.assign(Object.create(Object.getPrototypeOf(binary)), binary);
                delete input.kind;
                Object.defineProperty(input, 'kind', {
                    value: binary.kind,
                    enumerable: true,
                    writable: false,
                    configurable: true,
                });
                assert.equal(Object.keys(input).at(-1), 'kind', 'kind is not enumerated last');
                witnessClones(versions, 'cloneNode', [input]);
            },
        ],
        [
            'kind witness cloneSourceFileWorker, a bound source file',
            () => {
                const source = boundSourceFile();
                assert(Object.keys(source).length > 40, 'the bound source file has few fields');
                witnessClones(versions, 'cloneSourceFileWorker', [source]);
            },
        ],
        [
            'kind witness cloneSourceFileWorker, a source file with extra own keys',
            () => {
                const source = ts.createSourceFile('/review/extra.ts', 'export {};\n', ts.ScriptTarget.Latest, true);
                Object.assign(source, { emitNode: { flags: 0 }, reviewExtra: 'extra' });
                witnessClones(versions, 'cloneSourceFileWorker', [source]);
            },
        ],
    ];
}

function kindVersion(edits) {
    const versions = new Map([...pinnedKindOwners].map(([name, texts]) => [name, { ...texts }]));
    for(const [name, edit] of Object.entries(edits)) versions.get(name).after = edit(versions.get(name).after);
    return versions;
}

// The wrong versions of the adapted texts, each with the rows it must turn red and no others. Where the skip sits is
// value-identical by construction, so only the shape row can see a skip moved or missing.
const kindWrongVersions = [
    [
        "cloneNode's skip on cloneSourceFileWorker's loop",
        () =>
            kindVersion({
                cloneNode: (text) => replaceFixture(text, kindSkip('key'), ''),
                cloneSourceFileWorker: (text) => replaceFixture(text, kindSkip('p'), kindSkip('p') + kindSkip('key')),
            }),
        [
            'kind skip opens each copy loop',
            'kind witness cloneSourceFileWorker, a bound source file',
            'kind witness cloneSourceFileWorker, a source file with extra own keys',
        ],
    ],
    [
        "cloneSourceFileWorker's skip missing",
        () =>
            kindVersion({
                cloneSourceFileWorker: (text) => replaceFixture(text, kindSkip('p'), ''),
            }),
        ['kind skip opens each copy loop'],
    ],
    [
        'symbol skipped in place of kind',
        () =>
            kindVersion({
                cloneNode: (text) => replaceFixture(text, 'key === "kind"', 'key === "symbol"'),
                cloneSourceFileWorker: (text) => replaceFixture(text, 'p === "kind"', 'p === "symbol"'),
            }),
        [
            'kind skip opens each copy loop',
            'kind witness cloneNode, every node of a bound program',
            'kind witness cloneNode, a node with extra own keys',
            'kind witness cloneNode, kind an own data property enumerated last',
            'kind witness cloneSourceFileWorker, a bound source file',
        ],
    ],
    [
        'keyed write after the kind skip',
        () =>
            kindVersion({
                cloneNode: (text) =>
                    replaceFixture(text, kindSkip('key'), kindSkip('key') + '            clone[key] = node[key];\r\n'),
            }),
        [
            'kind skip opens each copy loop',
            'kind witness cloneNode, every node of a bound program',
            'kind witness cloneNode, a node with extra own keys',
            'kind witness cloneNode, kind an own data property enumerated last',
        ],
    ],
];

function kindRow(name, check) {
    try {
        check();
        console.log(`${name} ok`);
        return true;
    }
    catch(error) {
        failed++;
        console.log(`${name} failed: ${error.message.split('\n')[0]}`);
        return false;
    }
}

const root = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-flags-forms-'));
let failed = 0;
try {
    // The kind rows over the pinned owners, both copy loops run stock and adapted on tsc's own nodes, are one verdict
    // as well, TestKindSkipCopiesAsStock, printed as `--- PASS: <name>` or `--- FAIL: <name> (<why>)`, the form
    // verify's Mutants step reads a run by (#8819vnh). The step reads a run's last 30 lines, so the verdict is the
    // run's last line, whatever the rows after it say.
    const kindRed = kindChecks(pinnedKindOwners)
        .filter(([name, check]) => !kindRow(name, check))
        .map(([name]) => name);
    const kindVerdict =
        kindRed.length === 0
            ? '--- PASS: TestKindSkipCopiesAsStock'
            : `--- FAIL: TestKindSkipCopiesAsStock (red at ${kindRed.join(', ')})`;
    process.on('exit', () => console.log(kindVerdict));
    for(const [name, version, red] of kindWrongVersions) {
        kindRow(`wrong version ${name}`, () => {
            const actual = kindChecks(version())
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
            assert.deepEqual(actual, red, `red at ${actual.join(', ') || 'no row'}`);
        });
    }

    const snapshots = { before: extract(root, 'before'), after: extract(root, 'after') };
    kindRow('nodeFactory.ts gains only the two kind skips', () => {
        const read = (side) => fs.readFileSync(path.join(snapshots[side], factory), 'utf8');
        let after = read('after');
        for(const variable of kindLoops.values()) after = replaceFixture(after, kindSkip(variable), '');
        let casts = 0;
        const before = read('before').replace(/\((\w+) as Mutable<\w+>\)\.flags/g, (_, receiver) => {
            casts++;
            return receiver + '.flags';
        });
        assert.equal(casts, 2, 'nodeFactory.ts flags casts');
        assert(after === before, 'nodeFactory.ts changed beyond its two flags casts and two kind skips');
    });
    const afterHashes = hashes(snapshots.after);
    function row(name, side, check) {
        const scratch = fs.mkdtempSync(path.join(root, 'row-'));
        try {
            fs.cpSync(path.join(snapshots[side], 'src'), path.join(scratch, 'src'), { recursive: true });
            check(scratch, () => run(process.execPath, [adapter, scratch]));
            console.log(`${name} ok`);
        }
        catch(error) {
            failed++;
            console.log(`${name} failed: ${error.message.split('\n')[0]}`);
        }
        finally {
            fs.rmSync(scratch, { recursive: true, force: true });
        }
    }
    row('control first apply', 'before', (tree, adapt) => {
        checkControl(adapt(), 1, 20, 2);
        equalHashes(hashes(tree), afterHashes);
    });
    row('control replay', 'after', (tree, adapt) => {
        checkControl(adapt(), 0, 0, 0);
        equalHashes(hashes(tree), afterHashes);
    });
    function checkRefusal(tree, adapt, expected, following = []) {
        const before = hashes(tree);
        const result = adapt();
        equalHashes(hashes(tree), before);
        assert.notEqual(result.status, 0, 'expected refusal');
        const lines = result.stderr.split('\n');
        const index = lines.findIndex((line) => line.startsWith('AssertionError'));
        const message = lines[index];
        const line = `AssertionError [ERR_ASSERTION]: ${expected}`;
        if(message !== line) throw new Error(`expected ${line}; got ${message ?? 'no assertion'}`);
        for(const [offset, expectedLine] of following.entries()) {
            assert.equal(lines[index + 1 + offset], expectedLine);
        }
    }
    function refusal(name, side, file, expression, kind, setup, offset = 0) {
        row(`${name} ${side} ${file}`, side, (tree, adapt) => {
            const location = appendFixture(tree, file, expression, setup, name === 'qualified', offset);
            checkRefusal(tree, adapt, `${kind} at ${location}`);
        });
    }
    for(const side of ['before', 'after']) {
        refusal('direct', side, sixth, '(node as Mutable<typeof node>).flags', unexpected, []);
        for(const [name, expression, setup] of forms) {
            for(const file of [sixth, edited]) refusal(name, side, file, expression, unexpected, setup);
        }
    }
    for(const side of ['before', 'after']) {
        function pinned(name, file, owner, statement, edit) {
            row(`${name} ${side}`, side, (tree, adapt) => {
                checkRefusal(tree, adapt, editPinned(tree, file, owner, statement, edit));
            });
        }
        pinned(
            'alias initializer swapped',
            factory,
            'createPropertyAccessChain',
            optionalChain,
            (text, at, lineStart) => {
                const start = text.indexOf('const node = ', text.indexOf('function createPropertyAccessChain('));
                const end = text.indexOf(';', start) + 1;
                assert(start >= 0 && end > start && end < lineStart, 'missing alias initializer');
                const replacement = 'const node = expression as unknown as Mutable<PropertyAccessChain>;';
                return [text.slice(0, start) + replacement + text.slice(end), at + replacement.length - (end - start)];
            },
        );
        pinned(
            'final alias write removed',
            factory,
            'cloneGeneratedPrivateIdentifier',
            cloneFlags,
            (text, _, start, end) => [text.slice(0, start) + text.slice(end)],
        );
        pinned('ninth alias write', factory, 'cloneGeneratedPrivateIdentifier', cloneFlags, (text, at, start, end) => [
            text.slice(0, end) + text.slice(start, end) + text.slice(end),
            end + at - start,
        ]);
        pinned('pinned alias write changed', factory, 'createPropertyAccessChain', optionalChain, (text, at) => [
            text.slice(0, at) + 'node.flags |= NodeFlags.Synthesized;' + text.slice(at + optionalChain.length),
            at,
        ]);
        for(const [name, expression, setup] of probes) refusal(name, side, sixth, expression, unexpected, setup);
        pinned('this write changed', edited, 'Token', 'this.flags = NodeFlags.None;', (text, at) => [
            text.slice(0, at) +
                'this.flags = NodeFlags.Synthesized;' +
                text.slice(at + 'this.flags = NodeFlags.None;'.length),
            at,
        ]);
        pinned(
            'direct write in another function',
            factory,
            'createPropertyAccessChain',
            optionalChain,
            (text, at, start, end) => {
                const receiver = side === 'before' ? '(node as Mutable<Node>)' : 'node';
                const indent = text.slice(start, at);
                const eol = text.slice(at + optionalChain.length, end);
                return [
                    text.slice(0, end) + indent + receiver + '.flags |= NodeFlags.Synthesized;' + eol + text.slice(end),
                    end + indent.length,
                ];
            },
        );
        for(const [name, expression, kind, setup] of edges) refusal(name, side, sixth, expression, kind, setup);
    }
    for(const side of ['before', 'after']) {
        row(`generic key ${side} ${sixth}`, side, (tree, adapt) => {
            fs.writeFileSync(
                path.join(tree, sixth),
                'import type { Node, Mutable } from "./_namespaces/ts.js";\n' +
                    'function probe<K extends keyof Node>(node: Mutable<Node>, key: K, value: Mutable<Node>[K]) { node[key] = value; }\n',
            );
            checkRefusal(tree, adapt, `${keyed} at ${sixth}:2:94`);
        });

        const cloneKey = 'clone[key] = node[key];';
        function keyedPin(name, edit) {
            row(`${name} ${side}`, side, (tree, adapt) => {
                checkRefusal(tree, adapt, editPinned(tree, factory, undefined, cloneKey, edit, keyed));
            });
        }
        keyedPin('keyed write duplicated', (text, at, start, end) => [
            text.slice(0, end) + text.slice(start, end) + text.slice(end),
            end + at - start,
        ]);
        keyedPin('keyed write removed', (text, _, start, end) => [text.slice(0, start) + text.slice(end)]);
        keyedPin('keyed write moved into an arrow', (text, at) => {
            const prefix = 'const copyKey = () => { ';
            return [
                text.slice(0, at) + prefix + cloneKey + ' };' + text.slice(at + cloneKey.length),
                at + prefix.length,
            ];
        });
        // Seats' check on #db79g62: with the kind skip opening the loop, a second keyed write placed right after it is
        // still found and refused, and the pinned one beneath it is the one reported. The before snapshot gets the skip too.
        keyedPin('keyed write after the kind skip', (text, at, start, end) => {
            const indent = text.slice(start, at);
            const eol = text.slice(at + cloneKey.length, end);
            const skip = `${indent}if (key === "kind") {${eol}${indent}    continue;${eol}${indent}}${eol}`;
            const header = 'for (const key in node) {' + eol;
            const body = text.lastIndexOf(header, at) + header.length;
            assert(body > header.length, "missing cloneNode's loop");
            assert.equal(
                text.slice(body, body + skip.length) === skip,
                side === 'after',
                'kind skip on the wrong snapshot',
            );
            const added = (side === 'after' ? '' : skip) + indent + cloneKey + eol;
            const insert = body + (side === 'after' ? skip.length : 0);
            return [text.slice(0, insert) + added + text.slice(insert), at + added.length];
        });

        for(const [name, expression] of [
            ['as target', '(node.flags as number)'],
            ['angle target', '(<any>node.flags)'],
            ['satisfies target', '(node.flags satisfies number)'],
            ['non-null target', 'node.flags!'],
            ['parenthesized target', '(node.flags)'],
        ]) {
            refusal(name, side, sixth, expression, unexpected, [], expression.indexOf('node.flags'));
        }

        for(const [name, prefix, suffix] of [
            ['an arrow', 'const deferFlags = () => { ', ' };'],
            ['a function expression', 'const deferFlags = function () { ', ' };'],
            ['a nested named function', 'function deferFlags() { ', ' }'],
            ['a class static block', 'class DeferFlags { static { ', ' } }'],
            ['a class field initializer', 'class DeferFlags { deferred = ', ' }'],
        ]) {
            row(`pinned write moved into ${name} ${side}`, side, (tree, adapt) => {
                checkRefusal(
                    tree,
                    adapt,
                    editPinned(tree, factory, 'createPropertyAccessChain', optionalChain, (text, at) => [
                        text.slice(0, at) + prefix + optionalChain + suffix + text.slice(at + optionalChain.length),
                        at + prefix.length,
                    ]),
                );
            });
        }

        for(const [name, prefix, suffix] of [
            ['an if', 'if (questionDotToken) { ', ' }'],
            ['a loop', 'for (let deferFlags = 0; deferFlags < 1; deferFlags++) { ', ' }'],
            ['a try', 'try { ', ' } catch { }'],
        ]) {
            row(`pinned write wrapped in ${name} ${side}`, side, (tree, adapt) => {
                checkRefusal(
                    tree,
                    adapt,
                    editPinned(tree, factory, 'createPropertyAccessChain', optionalChain, (text, at) => [
                        text.slice(0, at) + prefix + optionalChain + suffix + text.slice(at + optionalChain.length),
                        at + prefix.length,
                    ]),
                );
            });
        }
        row(`pinned write after an early return ${side}`, side, (tree, adapt) => {
            checkRefusal(
                tree,
                adapt,
                editPinned(tree, factory, 'createPropertyAccessChain', optionalChain, (text, at, start, end) => {
                    const added =
                        text.slice(start, at) +
                        'if (!questionDotToken) return node;' +
                        text.slice(at + optionalChain.length, end);
                    return [text.slice(0, start) + added + text.slice(start), at + added.length];
                }),
            );
        });
        row(`statement swapped above a pinned write ${side}`, side, (tree, adapt) => {
            checkRefusal(
                tree,
                adapt,
                editPinned(tree, factory, 'createPropertyAccessChain', optionalChain, (text, at, start, end) => {
                    const nextEnd = text.indexOf('\n', end) + 1;
                    assert(nextEnd > end);
                    const next = text.slice(end, nextEnd);
                    assert.equal(next.trim(), 'node.transformFlags |= TransformFlags.ContainsES2020;');
                    return [
                        text.slice(0, start) + next + text.slice(start, end) + text.slice(nextEnd),
                        at + next.length,
                    ];
                }),
            );
        });
        row(`pinned write's condition changed ${side}`, side, (tree, adapt) => {
            const statement = 'node.flags &= ~(NodeFlags.ReachabilityAndEmitFlags | NodeFlags.ContainsThis);';
            const condition = 'containerFlags & ContainerFlags.IsControlFlowContainer';
            checkRefusal(
                tree,
                adapt,
                editPinned(tree, 'src/compiler/binder.ts', 'bindContainer', statement, (text, at) => {
                    const start = text.lastIndexOf(`if (${condition})`, at) + 'if ('.length;
                    assert(start > text.indexOf('function bindContainer('));
                    return [text.slice(0, start) + `!(${condition})` + text.slice(start + condition.length), at + 3];
                }),
            );
        });

        for(const [extension, importExtension] of [
            ['ts', 'js'],
            ['mts', 'mjs'],
            ['cts', 'cjs'],
            ['tsx', 'js'],
        ]) {
            row('imported .' + extension + ' writer ' + side, side, (tree, adapt) => {
                const file = 'src/compiler/zzReviewFlags.' + extension;
                const line = 'export function write(n: Node, value: NodeFlags): void { n.flags = value; }';
                fs.writeFileSync(
                    path.join(tree, file),
                    'import type { Node, NodeFlags } from "./_namespaces/ts.js";\n' + line + '\n',
                );
                fs.writeFileSync(
                    path.join(tree, 'src/compiler/zzReviewRoot.ts'),
                    'import "./zzReviewFlags.' + importExtension + '";\n',
                );
                checkRefusal(tree, adapt, unexpected + ' at ' + file + ':2:' + (line.indexOf('n.flags') + 1));
            });
        }

        const ownerPins = require('./owners.json');
        const factoryOwner = ownerPins.find(
            (pin) => pin.file === factory && pin.function === 'createPropertyAccessChain',
        )[side];
        for(const duplicate of [false, true]) {
            row(
                (duplicate ? "second node with an owner's key " : 'same-name stand-in ') + side,
                side,
                (tree, adapt) => {
                    const filename = path.join(tree, factory);
                    const text = fs.readFileSync(filename, 'utf8');
                    assert.equal(text.split(factoryOwner).length, 2);
                    const writeLine = '        ' + optionalChain + '\r\n';
                    assert.equal(factoryOwner.split(writeLine).length, 2);
                    const prefix = duplicate
                        ? ''
                        : factoryOwner.replace(writeLine, '') + '\r\n    function reviewUncalled() {\r\n    ';
                    const suffix = duplicate
                        ? '\r\n    function createPropertyAccessChain(): never { throw new Error("second"); }'
                        : '\r\n    }';
                    const changed = text.replace(factoryOwner, () => prefix + factoryOwner + suffix);
                    const at = text.indexOf(factoryOwner) + prefix.length + factoryOwner.indexOf(optionalChain);
                    fs.writeFileSync(filename, changed);
                    checkRefusal(tree, adapt, unexpected + ' at ' + fixturePlace(factory, changed, at));
                },
            );
        }
        row('updateSourceFile collision ' + side, side, (tree, adapt) => {
            const file = 'src/compiler/parser.ts';
            const filename = path.join(tree, file);
            const text = fs.readFileSync(filename, 'utf8');
            const owner = ownerPins.find((pin) => pin.file === file && pin.function === 'updateSourceFile')[side];
            const statement =
                (side === 'before' ? '(newSourceFile as Mutable<SourceFile>)' : 'newSourceFile') +
                '.flags |= sourceFile.flags & NodeFlags.PermanentlySetIncrementalFlags;';
            const line = '    ' + statement + '\r\n';
            assert.equal(text.split(owner).length, 2);
            assert.equal(owner.split(line).length, 2);
            const shortened = text.replace(owner, () => owner.replace(line, ''));
            const namespaceLine = 'namespace IncrementalParser {\r\n';
            assert.equal(shortened.split(namespaceLine).length, 2);
            const declaration = shortened.indexOf(
                'function updateSourceFile(',
                shortened.indexOf(namespaceLine) + namespaceLine.length,
            );
            assert(declaration >= 0, 'missing IncrementalParser.updateSourceFile');
            const body = /\{\r\n([ \t]+)\S/.exec(shortened.slice(declaration));
            assert(body && body.index < shortened.indexOf('\r\n', declaration) - declaration);
            const at = declaration + body.index + '{\r\n'.length;
            const indent = body[1];
            const binding = indent + 'const newSourceFile = sourceFile;\r\n';
            const changed = shortened.slice(0, at) + binding + indent + statement + '\r\n' + shortened.slice(at);
            fs.writeFileSync(filename, changed);
            checkRefusal(
                tree,
                adapt,
                unexpected + ' at ' + fixturePlace(file, changed, at + binding.length + indent.length),
            );
        });

        // One owner with its kind skip and the other without: on the before snapshot cloneNode alone gains it, on the
        // after snapshot cloneSourceFileWorker alone loses it. The owner text check refuses either, at the skip.
        row('kind skip half-adapted ' + side, side, (tree, adapt) => {
            const [owner, write] =
                side === 'before'
                    ? ['cloneNode', '(clone as Mutable<T>).flags |= node.flags & ~NodeFlags.Synthesized;']
                    : ['cloneSourceFileWorker', 'node.flags |= source.flags & ~NodeFlags.Synthesized;'];
            const variable = kindLoops.get(owner);
            const pinnedOwner = pinnedKindOwners.get(owner)[side];
            const header = `for (const ${variable} in ${owner === 'cloneNode' ? 'node' : 'source'}) {\r\n`;
            const changedOwner =
                side === 'before'
                    ? replaceFixture(pinnedOwner, header, header + kindSkip(variable))
                    : replaceFixture(pinnedOwner, kindSkip(variable), '');
            const filename = path.join(tree, factory);
            const text = fs.readFileSync(filename, 'utf8');
            const ownerStart = text.indexOf(pinnedOwner);
            const changed = replaceFixture(text, pinnedOwner, changedOwner);
            fs.writeFileSync(filename, changed);
            let offset = 0;
            while(
                offset < changedOwner.length &&
                offset < pinnedOwner.length &&
                changedOwner[offset] === pinnedOwner[offset]
            )
                offset++;
            checkRefusal(
                tree,
                adapt,
                unexpected + ' at ' + fixturePlace(factory, changed, ownerStart + changedOwner.indexOf(write)),
                [
                    'Owner ' +
                        factory +
                        ':' +
                        owner +
                        ' first differs at ' +
                        fixturePlace(factory, changed, ownerStart + offset),
                ],
            );
        });

        row("pinned write's condition changed, diagnostic " + side, side, (tree, adapt) => {
            const file = 'src/compiler/binder.ts';
            const condition = 'containerFlags & ContainerFlags.IsControlFlowContainer';
            const statement = 'node.flags &= ~(NodeFlags.ReachabilityAndEmitFlags | NodeFlags.ContainsThis);';
            let firstDifference;
            const expected = editPinned(tree, file, 'bindContainer', statement, (text, at) => {
                const start = text.lastIndexOf('if (' + condition + ')', at) + 'if ('.length;
                assert(start > text.indexOf('function bindContainer('));
                const changed = text.slice(0, start) + '!(' + condition + ')' + text.slice(start + condition.length);
                firstDifference = fixturePlace(file, changed, start);
                return [changed, at + 3];
            });
            checkRefusal(tree, adapt, expected, [
                'Owner src/compiler/binder.ts:bindContainer first differs at ' + firstDifference,
                'Current path: [["BinaryExpression","left"],["ExpressionStatement","expression"],["Block","statements"],["IfStatement","thenStatement","!(containerFlags & ContainerFlags.IsControlFlowContainer)"],["Block","statements"],["FunctionDeclaration","body"]]',
                'Pinned path: [["BinaryExpression","left"],["ExpressionStatement","expression"],["Block","statements"],["IfStatement","thenStatement","containerFlags & ContainerFlags.IsControlFlowContainer"],["Block","statements"],["FunctionDeclaration","body"]]',
            ]);
        });

        row('owner text decoy refused at load ' + side, side, (tree) => {
            const language = path.join(tree, 'adamic', 'language');
            const adapterRoot = path.join(language, 'adapt', path.basename(__dirname));
            fs.mkdirSync(path.dirname(adapterRoot), { recursive: true });
            fs.cpSync(__dirname, adapterRoot, { recursive: true });
            fs.symlinkSync(
                path.resolve(__dirname, '../47-host-errors'),
                path.join(language, 'adapt/47-host-errors'),
                'dir',
            );
            fs.symlinkSync(path.resolve(__dirname, '../../api'), path.join(language, 'api'), 'dir');
            const manifest = path.join(adapterRoot, 'owners.json');
            const entries = JSON.parse(fs.readFileSync(manifest, 'utf8'));
            const pin = entries.find((entry) => entry.file === factory && entry.function === 'makeSynthetic');
            const cast = '(node as Mutable<Node>).flags |= NodeFlags.Synthesized;';
            assert.equal(pin.before.split(cast).length, 2);
            pin.before = pin.before.replace(cast, () => '// ' + cast + '\r\n    ' + cast);
            pin.after = pin.before.replace(cast, () => 'node.flags |= NodeFlags.Synthesized;');
            fs.writeFileSync(manifest, JSON.stringify(entries, null, 2) + '\n');
            checkRefusal(
                tree,
                () => run(process.execPath, [path.join(adapterRoot, 'adapt.cjs'), tree]),
                'incorrect replay text for owner ' + factory + ':makeSynthetic',
            );
        });

        const exact = factoryOwner;
        const header =
            'export function createNodeFactory(flags: NodeFactoryFlags, baseFactory: BaseNodeFactory): NodeFactory {\r\n';
        const callback =
            '    const createPropertyAccessChain: NodeFactory["createPropertyAccessChain"] = () => { throw new Error("review"); };\r\n';
        const secondFactory =
            '\r\n{ function createNodeFactory() {\r\n' +
            '    function createBasePropertyAccessExpression(...args: unknown[]): PropertyAccessExpression { throw new Error("review"); }\r\n' +
            '    function parenthesizerRules(): NodeFactory["parenthesizer"] { throw new Error("review"); }\r\n' +
            '    function asName(value: string | Identifier | PrivateIdentifier): MemberName { throw new Error("review"); }\r\n';
        for(const [name, ownerName, write, key, edit] of [
            [
                'owner copy under a second same-name ancestor',
                'createPropertyAccessChain',
                optionalChain,
                '[["Block","statements",""],["FunctionDeclaration","statements","createNodeFactory"],["Block","body",""],["FunctionDeclaration","statements","createPropertyAccessChain"]]',
                (text) => {
                    const prefix =
                        replaceFixture(replaceFixture(text, header, header + callback), exact, '') +
                        secondFactory +
                        '    ';
                    return [prefix + exact + '\r\n} }\r\n', prefix.length + exact.indexOf(optionalChain)];
                },
            ],
            [
                'owner moved into an inactive block',
                'createPropertyAccessChain',
                optionalChain,
                '[["FunctionDeclaration","statements","createNodeFactory"],["Block","body",""],["IfStatement","statements",""],["Block","thenStatement",""],["FunctionDeclaration","statements","createPropertyAccessChain"]]',
                (text) => {
                    const withCallback = replaceFixture(text, header, header + callback);
                    const prefix = 'if (false) {\r\n    ';
                    return [
                        replaceFixture(withCallback, exact, prefix + exact + '\r\n    }'),
                        withCallback.indexOf(exact) + prefix.length + exact.indexOf(optionalChain),
                    ];
                },
            ],
            [
                'renamed ancestor with its old subtree in a block',
                'createIdentifier',
                'node.flags |= NodeFlags.IdentifierHasExtendedUnicodeEscape;',
                '[["Block","statements",""],["FunctionDeclaration","statements","createNodeFactory"],["Block","body",""],["FunctionDeclaration","statements","createIdentifier"]]',
                (text, statement) => {
                    const ts = require('typescript');
                    const source = ts.createSourceFile(factory, text, ts.ScriptTarget.Latest, true);
                    const ancestor = source.statements.find(
                        (node) =>
                            ts.isFunctionDeclaration(node) && node.name?.text === 'createNodeFactory' && node.body,
                    );
                    assert(ancestor);
                    const full = ancestor.getText(source);
                    const signature = full.slice(0, ancestor.body.getStart(source) - ancestor.getStart(source));
                    const prefix =
                        signature.replace('createNodeFactory', 'reviewRenamedFactory') +
                        '{ throw new Error("review"); }\r\nexport { reviewRenamedFactory as createNodeFactory };\r\n{\r\n';
                    const previous = full.replace(/^export /, '');
                    return [
                        replaceFixture(text, full, prefix + previous + '\r\n}'),
                        ancestor.getStart(source) + prefix.length + previous.indexOf(statement),
                    ];
                },
            ],
        ]) {
            row(name + ' ' + side, side, (tree, adapt) => {
                const target = path.join(tree, factory);
                const [changed, at] = edit(fs.readFileSync(target, 'utf8'), write);
                assert.equal(changed.slice(at, at + write.length), write);
                fs.writeFileSync(target, changed);
                const owner = ownerPins.find((entry) => entry.file === factory && entry.function === ownerName);
                checkRefusal(tree, adapt, unexpected + ' at ' + fixturePlace(factory, changed, at), [
                    'Owner ' + factory + ':' + ownerName + ' names no node',
                    'Pinned key: ' + JSON.stringify(owner.key),
                    "Write's owner key: " + key,
                ]);
            });
        }

        row("pin's writes split between two nodes " + side, side, (tree, adapt) => {
            const file = 'src/compiler/binder.ts';
            const target = path.join(tree, file);
            const text = fs.readFileSync(target, 'utf8');
            const owner = ownerPins.find((entry) => entry.file === file && entry.function === 'bindChildren');
            const statement =
                (side === 'before' ? '(node as Mutable<Node>)' : 'node') + '.flags |= NodeFlags.Unreachable;';
            const original = owner[side];
            const trimmed = replaceFixture(original, '                ' + statement + '\r\n', '');
            const prefix = trimmed + '\r\n    {\r\n        function bindChildren(node: Node): void {\r\n            ';
            const changed = replaceFixture(text, original, prefix + statement + '\r\n        }\r\n    }');
            const at = text.indexOf(original) + prefix.length;
            fs.writeFileSync(target, changed);
            checkRefusal(tree, adapt, unexpected + ' at ' + fixturePlace(file, changed, at), [
                'Owner src/compiler/binder.ts:bindChildren names two nodes',
                'Pinned key: ' + JSON.stringify(owner.key),
                'Write\'s owner key: [["FunctionDeclaration","statements","createBinder"],["Block","body",""],["Block","statements",""],["FunctionDeclaration","statements","bindChildren"]]',
            ]);
        });

        refusal('template-literal key', side, sixth, '(node as Mutable<Node>)[key]', keyed, [
            '    const key = "flags" as `fl${string}`;',
        ]);
        refusal('string-mapping key', side, sixth, '(node as Mutable<Node>)[key]', keyed, [
            '    const key = "flags" as Lowercase<string>;',
        ]);
    }
}
finally {
    fs.rmSync(root, { recursive: true, force: true });
}
if(failed) process.exitCode = 1;
