'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const vm = require('node:vm');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');

const checker = 'src/compiler/checker.ts';
const utilities = 'src/compiler/transformers/utilities.ts';
const ref = 'refs/stage3/99-seats-yt4k145-mutable-array-elements';
const rows = [
    [
        4,
        checker,
        'exports',
        'const exports = filter(statements, d => isExportDeclaration(d) && !d.moduleSpecifier && !!d.exportClause && isNamedExports(d.exportClause)) as ExportDeclaration[];',
        'const exports: ExportDeclaration[] = []; for (let i = 0, len = statements.length; i < len; i++) { const d = statements[i]!; if (isExportDeclaration(d) && !d.moduleSpecifier && !!d.exportClause && isNamedExports(d.exportClause)) exports.push(d); }',
    ],
    [
        5,
        checker,
        'reexports',
        'const reexports = filter(statements, d => isExportDeclaration(d) && !!d.moduleSpecifier && !!d.exportClause && isNamedExports(d.exportClause)) as ExportDeclaration[];',
        'const reexports: ExportDeclaration[] = []; for (let i = 0, len = statements.length; i < len; i++) { const d = statements[i]!; if (isExportDeclaration(d) && !!d.moduleSpecifier && !!d.exportClause && isNamedExports(d.exportClause)) reexports.push(d); }',
    ],
    [
        14,
        utilities,
        'getProperties',
        'return filter(node.members, m => isInitializedOrStaticProperty(m, requireInitializer, isStatic)) as PropertyDeclaration[];',
        'const properties: PropertyDeclaration[] = []; const members = node.members; for (let i = 0, len = members.length; i < len; i++) { const m = members[i]!; if (isPropertyDeclaration(m) && (!!m.initializer || !requireInitializer) && hasStaticModifier(m) === isStatic) properties.push(m); } return properties;',
    ],
];

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
const barrel = 'src/compiler/_namespaces/ts.ts';
const core = 'src/compiler/core.ts';
function snapshot(side) {
    return Object.fromEntries(
        [checker, utilities, barrel, core].map((file) => [
            file,
            execFileSync('git', ['-C', process.argv[2], 'show', `${ref}-${side}:${file}`], {
                encoding: 'utf8',
                maxBuffer: 16 * 1024 * 1024,
            }),
        ]),
    );
}
const before = snapshot('before');
const after = snapshot('after');
const lineCount = (text) => text.split('\n').length;
const occurrences = (text, needle) => text.split(needle).length - 1;
function replaceOnce(text, from, to) {
    assert.equal(occurrences(text, from), 1, `expected one occurrence: ${from}`);
    return text.replace(from, () => to);
}

// Run the public API from the installed stock bundle with only getProperties
// replaced by the body emitted from this adapter's after snapshot.
function publicCompiler(files) {
    const fs = require('node:fs');
    const { createRequire } = require('node:module');
    const path = require('node:path');
    const filename = require.resolve('typescript');
    const bundle = fs.readFileSync(filename, 'utf8');
    const source = ts.createSourceFile(utilities, files[utilities], ts.ScriptTarget.Latest, true);
    const owner = source.statements.find(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'getProperties' && node.body,
    );
    const signature = 'function getProperties(node, requireInitializer, isStatic2) {';
    const start = bundle.indexOf(signature);
    assert(start >= 0 && start === bundle.lastIndexOf(signature));
    const end = bundle.indexOf('\n}', start);
    const replacement = transpile(
        'function getProperties(node, requireInitializer, isStatic) ' + owner.body.getText(),
    ).trimEnd();
    const module = { exports: {} };
    const load = vm.runInThisContext(
        '(function(require, module, exports, __filename, __dirname) {' +
            bundle.slice(0, start) +
            replacement +
            bundle.slice(end + 2) +
            '\n})',
        { filename },
    );
    load(createRequire(filename), module, module.exports, filename, path.dirname(filename));
    assert.equal(module.exports.version, '6.0.3');
    return module.exports;
}

function publicCase(compiler, property) {
    let reads = 0;
    function inGetProperties() {
        const limit = Error.stackTraceLimit;
        try {
            Error.stackTraceLimit = Infinity;
            return new Error().stack.includes('at getProperties (');
        }
        finally {
            Error.stackTraceLimit = limit;
        }
    }
    const { outputText } = compiler.transpileModule('class C { x = 1; method() {} }', {
        compilerOptions: { target: ts.ScriptTarget.ES2015, useDefineForClassFields: false },
        transformers: {
            before: [
                () => (source) => {
                    const members = source.statements[0].members;
                    const member = members[0];
                    if(property === 'kind') {
                        const kind = member.kind;
                        Object.defineProperty(member, 'kind', {
                            get() {
                                if(inGetProperties() && ++reads > 3) throw new RangeError('extra kind read');
                                return kind;
                            },
                        });
                    }
                    else if(property === 'iterator') {
                        Object.defineProperty(members, Symbol.iterator, {
                            value() {
                                if(inGetProperties()) {
                                    reads++;
                                    return [][Symbol.iterator]();
                                }
                                return Array.prototype[Symbol.iterator].call(this);
                            },
                        });
                    }
                    else {
                        Object.defineProperty(members, '0', {
                            get() {
                                if(inGetProperties()) reads++;
                                return member;
                            },
                        });
                    }
                    return source;
                },
            ],
        },
    });
    assert.match(outputText, /this\.x = 1;/, `public ${property}: missing field initializer`);
    return { outputText, reads };
}

const adaptedCompiler = publicCompiler(after);
for(const [property, count] of [
    ['kind', 3],
    ['iterator', 0],
]) {
    const stockResult = publicCase(ts, property);
    assert.equal(stockResult.reads, count, `public ${property}: stock count`);
    assert.deepEqual(publicCase(adaptedCompiler, property), stockResult, `public ${property}`);
    console.log(`PASS public ${property}: stock and adapted counts ${count}, matching field initializer`);
}

function transformClass(compiler, input, replaceMembers, checkReplacement) {
    const before = (context) => (source) => {
        const declaration = source.statements[0];
        assert(compiler.isClassDeclaration(declaration));
        const members = replaceMembers(declaration.members);
        const replacement = context.factory.updateClassDeclaration(
            declaration,
            declaration.modifiers,
            declaration.name,
            declaration.typeParameters,
            declaration.heritageClauses,
            members,
        );
        checkReplacement?.(replacement.members, members);
        return context.factory.updateSourceFile(source, [replacement]);
    };
    return compiler.transpileModule(input, {
        compilerOptions: { target: ts.ScriptTarget.ES2015, useDefineForClassFields: false },
        transformers: { before: [before] },
    }).outputText;
}

function growDuringScan(compiler) {
    let grew = false;
    const output = transformClass(
        compiler,
        'class C { a = 1; b = 2; c = 3; d = 4; e = 5; }',
        (original) => {
            const members = Array.from(original);
            const first = members[0];
            const kind = first.kind;
            const late = compiler.factory.createPropertyDeclaration(
                undefined,
                'late',
                undefined,
                undefined,
                compiler.factory.createNumericLiteral(6),
            );
            Object.defineProperty(first, 'kind', {
                get() {
                    const frames = new Error().stack;
                    if(!grew && frames.includes('at getProperties') && frames.includes('at transformConstructorBody')) {
                        grew = true;
                        members.push(late);
                    }
                    return kind;
                },
            });
            return members;
        },
        assert.equal,
    );
    assert(grew);
    return output;
}

function overrideSlice(compiler) {
    let hits = 0;
    class Members extends Array {
        slice(start, end) {
            if(start === 0 && end === 1) hits++;
            return super.slice(start, end);
        }
    }
    const output = transformClass(compiler, 'class C { x = 1; method() {} }', (original) => new Members(...original));
    assert.match(output, /this\.x = 1;/);
    return { hits, output };
}

const expected = { ...before };
for(const [row, file, , oldText, newText] of rows) {
    assert.equal(occurrences(before[file], oldText), 1, `row ${row}: before spelling`);
    assert.equal(occurrences(after[file], newText), 1, `row ${row}: after spelling`);
    expected[file] = replaceOnce(expected[file], oldText, newText);
    console.log(`PASS row ${row}: before and after statement spelling`);
}
assert.deepEqual(after, expected);
for(const file of [checker, utilities]) assert.equal(lineCount(after[file]), lineCount(before[file]));
console.log('PASS exact byte replacements and line counts');
const prefixStock = publicCase(ts, 'prefix index');
const prefixAdapted = publicCase(adaptedCompiler, 'prefix index');
assert.equal(prefixStock.reads, 2);
assert.equal(prefixAdapted.reads, 1);
assert.equal(prefixStock.outputText, prefixAdapted.outputText);
console.log('PASS public prefix index: stock reads twice, adapted once, matching field initializer');
const stockGrowth = growDuringScan(ts);
const adaptedGrowth = growDuringScan(adaptedCompiler);
assert.equal((stockGrowth.match(/this\.\w+ = \d+;/g) ?? []).length, 6);
assert.equal((adaptedGrowth.match(/this\.\w+ = \d+;/g) ?? []).length, 5);
assert.equal(adaptedGrowth, replaceOnce(stockGrowth, '        this.late = 6;\n', ''));
console.log('PASS Adamic Nov 23 rule, public mid-scan growth: stock emits six initializers, adapted five');

const stockSlice = overrideSlice(ts);
const adaptedSlice = overrideSlice(adaptedCompiler);
assert.equal(stockSlice.hits, 1);
assert.equal(adaptedSlice.hits, 0);
assert.equal(adaptedSlice.output, stockSlice.output);
console.log('PASS Adamic Nov 23 rule, public Array subclass: stock calls slice once, adapted zero, same emit');

const planned = plan(before);
assert.deepEqual(planned, after);
assert.deepEqual(plan(after), after);
console.log('PASS plan before and replay after match own snapshots');

function transpile(text) {
    return ts.transpileModule(text, {
        compilerOptions: { target: ts.ScriptTarget.ES2020, alwaysStrict: false, newLine: ts.NewLineKind.LineFeed },
    }).outputText;
}
const js = { [checker]: transpile(before[checker]), [utilities]: transpile(before[utilities]) };
for(const [row, file, , oldText, newText] of rows) {
    const oldJs = transpile(oldText).trimEnd();
    const newJs = transpile(newText).trimEnd();
    const matches = js[file].split('\n').filter((line) => line.trimStart() === oldJs);
    assert.equal(matches.length, 1, `row ${row}: emitted before statement`);
    const line = matches[0];
    const indent = line.match(/^\s*/)[0];
    js[file] = replaceOnce(
        js[file],
        line,
        newJs
            .split('\n')
            .map((s) => indent + s)
            .join('\n'),
    );
}
for(const file of [checker, utilities]) assert.equal(transpile(after[file]), js[file]);
console.log('PASS emitted changes confined to TS lines checker.ts:9481,9495 and transformers/utilities.ts:600');

function unique(nodes) {
    assert.equal(nodes.length, 1);
    return nodes[0];
}
function descendants(node, predicate) {
    const found = [];
    function visit(child) {
        if(predicate(child)) found.push(child);
        ts.forEachChild(child, visit);
    }
    visit(node);
    return found;
}
const named = (node, name) => ts.isFunctionDeclaration(node) && node.name?.text === name;
const stock = {};
for(const name of ['filter', 'isExportDeclaration', 'isNamedExports', 'isPropertyDeclaration', 'hasStaticModifier']) {
    assert.equal(typeof ts[name], 'function', `missing stock export ${name}`);
    stock[name] = ts[name];
}

function evaluate(files, row, isAfter) {
    const [number, file, name] = row;
    const source = ts.createSourceFile(file, files[file], ts.ScriptTarget.Latest, true);
    let text;
    if(number === 14) {
        const helper = unique(source.statements.filter((node) => named(node, 'isInitializedOrStaticProperty')));
        const owner = unique(source.statements.filter((node) => named(node, name) && node.body));
        text = `${helper.getText()}\nfunction run(node, requireInitializer, isStatic) ${owner.body.getText()}`;
    }
    else {
        const owner = unique(descendants(source, (node) => named(node, 'mergeExportDeclarations')));
        const statements = owner.body.statements;
        const statement = unique(
            statements.filter(
                (node) =>
                    ts.isVariableStatement(node) &&
                    node.declarationList.declarations.some((decl) => decl.name.getText() === name),
            ),
        );
        const last = isAfter ? statements[statements.indexOf(statement) + 1] : statement;
        const body = source.text.slice(statement.getStart(source), last.end);
        text = `function run(statements) { ${body} return ${name}; }`;
    }
    return vm.runInNewContext(transpile(text) + '\nrun', { ...stock });
}

const parse = (text) => ts.createSourceFile('fixture.ts', text, ts.ScriptTarget.Latest, true);
const exportsCases = [
    '',
    'const x = 1;',
    'export { a };',
    "export { a } from 'm';",
    "export * from 'm';",
    "export * as ns from 'm';",
    'export {};',
    'export { a }; export { b };',
    "export { a } from 'm'; export { b } from 'n';",
    "export { a }; const x = 1; export { a } from 'm'; export * from 'm'; export * as ns from 'm'; export {};",
];
const memberCases = [
    'class C { x; y = 1; static z; static w = 2; m() {} get a() { return 0; } set b(x) {} static {} }',
    'class C { x = 1; y = 2; }',
    'class C { static x = 1; static y = 2; }',
    'class C {}',
];

class KindFailure extends Error {}
function inputs(row, fixture, log, throwAt) {
    const node = parse(fixture);
    const members = row === 14;
    const owner = members ? node.statements[0] : null;
    const elements = Array.from(members ? owner.members : node.statements, (item, index) => {
        if(!log) return item;
        return new Proxy(item, {
            get(target, key, receiver) {
                log.push([index, key]);
                if(index === throwAt && key === 'kind') throw new KindFailure('kind getter');
                return Reflect.get(target, key, receiver);
            },
        });
    });
    return { elements, arg: members ? { members: elements } : elements };
}

function observe(run, row, fixture, flags, throwAt) {
    const reads = [];
    const { elements, arg } = inputs(row, fixture, reads, throwAt);
    const original = elements.slice();
    let result, error;
    try {
        result = run(arg, ...flags);
    }
    catch(caught) {
        error = caught;
    }
    assert.deepEqual(elements, original);
    const selected =
        result &&
        Array.from(result, (member) => {
            const index = elements.indexOf(member);
            assert(index >= 0, 'kept element lost its identity');
            return index;
        });
    return { reads, selected, returnsInput: result === elements, error };
}

function verifyOutput(files, label) {
    for(const row of rows) {
        const [number] = row;
        const stockRun = evaluate(before, row, false);
        const adaptedRun = evaluate(files, row, true);
        let allPass = 0;
        for(const fixture of number === 14 ? memberCases : exportsCases) {
            const flagsList =
                number === 14
                    ? [
                          [false, false],
                          [false, true],
                          [true, false],
                          [true, true],
                      ]
                    : [[]];
            for(const flags of flagsList) {
                const { elements, arg } = inputs(number, fixture);
                const original = elements.slice();
                const old = stockRun(arg, ...flags);
                const next = adaptedRun(arg, ...flags);
                assert.deepEqual(elements, original);
                assert.deepEqual(Array.from(next), Array.from(old));
                for(const [index, item] of old.entries())
                    assert.equal(next[index], item, 'kept element or order changed');
                if(old.length === elements.length) {
                    assert.equal(old, elements, 'stock all-pass identity');
                    assert.notEqual(next, elements, 'adapted all-pass identity');
                    allPass++;
                }

                const oldObserved = observe(stockRun, number, fixture, flags);
                const newObserved = observe(adaptedRun, number, fixture, flags);
                assert.equal(oldObserved.error, undefined);
                assert.equal(newObserved.error, undefined);
                assert.deepEqual(newObserved.selected, oldObserved.selected);
                assert.deepEqual(newObserved.reads, oldObserved.reads, `row ${number}: read order`);

                if(elements.length) {
                    const index = Math.min(1, elements.length - 1);
                    const oldThrow = observe(stockRun, number, fixture, flags, index);
                    const newThrow = observe(adaptedRun, number, fixture, flags, index);
                    assert(oldThrow.error instanceof KindFailure && newThrow.error instanceof KindFailure);
                    assert.deepEqual(oldThrow.reads.at(-1), [index, 'kind']);
                    assert.deepEqual(newThrow.reads.at(-1), [index, 'kind']);
                }
            }
        }
        assert(allPass > 0);
        console.log(
            `PASS ${label} row ${number}: elements and order, input, reads, throws; ${allPass} all-pass input identities become fresh`,
        );
    }
}
verifyOutput(planned, 'plan output');
verifyOutput(after, 'after snapshot');

function refuses(label, file, mutate, message) {
    assert.throws(() => plan({ ...before, [file]: mutate(before[file]) }), message);
    console.log(`PASS refusal ${label}`);
}
refuses(
    'a',
    checker,
    (text) => replaceOnce(text, rows[0][3], rows[0][3].replace('!d.moduleSpecifier && ', '')),
    /exports: callback body drift/,
);
refuses(
    'b',
    utilities,
    (text) =>
        replaceOnce(text, rows[2][3], rows[2][3].replace('as PropertyDeclaration', 'as readonly PropertyDeclaration')),
    /getProperties: cast type drift/,
);
refuses(
    'c',
    checker,
    (text) => replaceOnce(text, rows[1][3], rows[1][3] + '\r\n                ' + rows[1][3]),
    /reexports: statement count drift/,
);
refuses('d', checker, (text) => replaceOnce(text, rows[0][3], rows[0][4]), /partially adapted mutable array sites/);
refuses(
    'e',
    utilities,
    (text) =>
        replaceOnce(
            text,
            'export function getProperties(node: ClassExpression | ClassDeclaration, requireInitializer: true, isStatic: boolean): readonly PropertyDeclaration[];',
            '',
        ),
    /getProperties: owner count drift/,
);
refuses(
    'f',
    utilities,
    (text) =>
        replaceOnce(
            text,
            rows[2][3],
            rows[2][3].replace('requireInitializer, isStatic)', 'requireInitializer, !isStatic)'),
        ),
    /getProperties: callback body drift/,
);

const mergeOwner = 'function mergeExportDeclarations(statements: Statement[]) {';
refuses(
    'shadow filter',
    checker,
    (text) =>
        replaceOnce(
            text,
            mergeOwner,
            mergeOwner +
                '\n                const filter = <T>(items: readonly T[], _predicate: (item: T) => boolean): T[] => items.slice(0, 0);',
        ),
    /exports: filter binding drift/,
);

const coreExport = 'export * from "../core.js";';
assert.throws(
    () =>
        plan({
            ...before,
            [barrel]: replaceOnce(
                before[barrel],
                coreExport,
                coreExport + '\nexport { replacementFilter as filter } from "../core.js";',
            ),
            [core]: before[core] + '\nexport const replacementFilter: typeof filter = () => [];\n',
        }),
    /exports: filter target drift/,
);
console.log('PASS planning refusal: alternate barrel export changes the filter target');

assert.throws(
    () =>
        plan({
            ...before,
            [core]: before[core] + '\nexport function filter(): never[] { return []; }\n',
        }),
    { message: /^exports: expected exactly one filter implementation/ },
);
console.log('PASS planning refusal: duplicate filter implementation');

// The before calls are checked by plan. On the after program, resolve the
// same import specifiers through the namespace barrel to the core overloads.
const moduleTexts = Object.fromEntries(Object.entries(after).map(([file, text]) => ['/' + file, text]));
const options = {
    noResolve: true,
    noLib: true,
    types: [],
    module: ts.ModuleKind.ESNext,
    moduleResolution: ts.ModuleResolutionKind.Bundler,
};
const host = ts.createCompilerHost(options);
host.fileExists = (file) => Object.hasOwn(moduleTexts, file);
host.realpath = (file) => file;
host.directoryExists = (dir) => dir === '/' || Object.keys(moduleTexts).some((file) => file.startsWith(dir + '/'));
host.getSourceFile = (file) =>
    host.fileExists(file) ? ts.createSourceFile(file, moduleTexts[file], ts.ScriptTarget.Latest, true) : undefined;
const program = ts.createProgram(Object.keys(moduleTexts), options, host);
const types = program.getTypeChecker();
for(const file of [checker, utilities]) {
    const source = program.getSourceFile('/' + file);
    const specifier = unique(descendants(source, (node) => ts.isImportSpecifier(node) && node.name.text === 'filter'));
    const symbol = types.getAliasedSymbol(types.getSymbolAtLocation(specifier.name));
    assert(symbol.declarations?.length, `${file}: unresolved filter origin`);
    for(const declaration of symbol.declarations) {
        assert.equal(declaration.getSourceFile().fileName, '/' + core);
        assert(named(declaration, 'filter'));
    }
    assert.equal(
        symbol.declarations.filter((node) => node.body).length,
        1,
        `${file}: expected exactly one filter implementation`,
    );
}
console.log('PASS after-program filter imports resolve to the core.ts overloads and implementation');
