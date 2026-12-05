'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const vm = require('node:vm');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { plan, paths } = require('./adapt.cjs');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs <applied tree>');
const tree = process.argv[2];
const ref = 'refs/stage3/99-seats-yt4k145-dynamic-key-members';
const snapshot = (side) =>
    Object.fromEntries(
        Object.entries(paths).map(([key, file]) => [
            key,
            execFileSync('git', ['-C', tree, 'show', ref + '-' + side + ':' + file], { encoding: 'utf8' }),
        ]),
    );
const before = snapshot('before');
const after = snapshot('after');
const eol = '\r\n';
const text = (value) => value.replaceAll('\n', eol);

function replaceOnce(source, from, to) {
    assert.equal(source.split(from).length, 2, 'expected one snapshot fragment: ' + from);
    return source.replace(from, () => to);
}

function parse(source, kind) {
    const file = ts.createSourceFile(paths[kind], source, ts.ScriptTarget.Latest, true);
    assert.equal(file.parseDiagnostics.length, 0, kind + ' parse diagnostics');
    return file;
}

function named(file, name) {
    const hits = file.statements.filter(
        (node) =>
            node.name?.text === name ||
            (ts.isVariableStatement(node) &&
                node.declarationList.declarations.some((declaration) => declaration.name.getText(file) === name)),
    );
    assert.equal(hits.length, 1, name + ' declaration count');
    return hits[0];
}

const expectedPragma = text(
    'function isCommentPragmaName(name: string): name is keyof PragmaPseudoMap {\n    return Object.prototype.hasOwnProperty.call(commentPragmas, name);\n}',
);
const expectedStrict = text(
    'function isStrictOptionName(name: string): name is StrictOptionName {\n    return name === "noImplicitAny" || name === "noImplicitThis" || name === "strictNullChecks" || name === "strictFunctionTypes" || name === "strictBindCallApply" || name === "strictPropertyInitialization" || name === "strictBuiltinIteratorReturn" || name === "useUnknownInCatchVariables";\n}',
);
const expectedParser = replaceOnce(
    replaceOnce(
        replaceOnce(before.parser, 'function extractPragmas(', expectedPragma + eol + eol + 'function extractPragmas('),
        'const name = tripleSlash[1]!.toLowerCase() as keyof PragmaPseudoMap; // Technically unsafe cast, but we do it so the below check to make it safe typechecks',
        text(
            'const name = tripleSlash[1]!.toLowerCase();\n        if (!isCommentPragmaName(name)) {\n            return;\n        }',
        ),
    ),
    'const name = match[1]!.toLowerCase() as keyof PragmaPseudoMap; // Technically unsafe cast, but we do it so they below check to make it safe typechecks',
    text('const name = match[1]!.toLowerCase();\n    if (!isCommentPragmaName(name)) {\n        return;\n    }'),
);
const strictStart = text('/** @internal */\nexport function getStrictOptionValue(');
const expectedUtilities = replaceOnce(
    replaceOnce(before.utilities, strictStart, expectedStrict + eol + eol + strictStart),
    text(
        'return option.strictFlag ? getStrictOptionValue(options, option.name as StrictOptionName) :\n' +
            '        option.allowJsFlag ? getAllowJSCompilerOption(options) :\n        options[option.name];',
    ),
    text(
        'if (option.strictFlag) {\n        const name = option.name;\n' +
            '        return isStrictOptionName(name) ? getStrictOptionValue(options, name) :\n' +
            '            options[name] === undefined ? options.strict !== false : !!options[name];\n    }\n' +
            '    return option.allowJsFlag ? getAllowJSCompilerOption(options) :\n        options[option.name];',
    ),
);

assert(after.parser === expectedParser, 'parser after text');
console.log('PASS parser after text');
assert(after.types === before.types, 'types.ts unchanged');
console.log('PASS types.ts unchanged');

const sources = {
    before: { parser: parse(before.parser, 'parser'), utilities: parse(before.utilities, 'utilities') },
    after: { parser: parse(after.parser, 'parser'), utilities: parse(after.utilities, 'utilities') },
};
const types = parse(before.types, 'types');
const pragmaKeys = [
    'reference',
    'amd-dependency',
    'amd-module',
    'ts-check',
    'ts-nocheck',
    'jsx',
    'jsxfrag',
    'jsximportsource',
    'jsxruntime',
];
const strictKeys = [
    'noImplicitAny',
    'noImplicitThis',
    'strictNullChecks',
    'strictFunctionTypes',
    'strictBindCallApply',
    'strictPropertyInitialization',
    'strictBuiltinIteratorReturn',
    'useUnknownInCatchVariables',
];

function execute(nodes, result, globals) {
    const compiled = ts.transpileModule(nodes.map((node) => node.getText()).join('\n'), {
        compilerOptions: { target: ts.ScriptTarget.ES2015, module: ts.ModuleKind.CommonJS },
        reportDiagnostics: true,
    });
    assert.deepEqual(compiled.diagnostics, []);
    return vm.runInNewContext(compiled.outputText + '\n' + result, { exports: {}, ...globals });
}

const tableDecl = named(types, 'commentPragmas');
const constants = {
    SyntaxKind: ts.SyntaxKind,
    PragmaKindFlags: ts.PragmaKindFlags,
    Debug: {
        fail(message) {
            throw new Error(message);
        },
    },
};
const pragmaTable = execute([tableDecl], 'exports.commentPragmas', constants);
const pragmaPredicate = named(sources.after.parser, 'isCommentPragmaName');
const strictPredicate = named(sources.after.utilities, 'isStrictOptionName');
const alias = named(sources.before.utilities, 'StrictOptionName');
const bodyNames = [...strictPredicate.body.getText().matchAll(/name === "([^"]+)"/g)].map((match) => match[1]);
assert.deepEqual(
    bodyNames,
    alias.type.types.map((type) => type.literal.text),
    'strict predicate alias members',
);
console.log('PASS strict predicate alias members');

function checkPredicate(has, yes, no, label) {
    for(const name of yes) assert.equal(has(name), true, label + ' accepts ' + name);
    for(const name of no) assert.equal(has(name), false, label + ' rejects ' + name);
    console.log('PASS ' + label + ' (' + yes.length + ' members, ' + no.length + ' nonmembers)');
}
checkPredicate(
    execute([strictPredicate], 'isStrictOptionName', {}),
    strictKeys,
    ['alwaysStrict', 'strict', 'NoImplicitAny', 'constructor', ''],
    'strict predicate',
);
checkPredicate(
    execute([pragmaPredicate], 'isCommentPragmaName', { commentPragmas: pragmaTable }),
    pragmaKeys,
    ['constructor', '__proto__', 'toString', 'REFERENCE', 'reference ', '', 'param'],
    'pragma predicate',
);

for(const [file, excluded] of [
    ['parser', ['extractPragmas', 'addPragmaForMatch', 'isCommentPragmaName']],
    ['utilities', ['getCompilerOptionValue', 'isStrictOptionName']],
]) {
    const statements = (side) =>
        sources[side][file].statements
            .filter((node) => !excluded.includes(node.name?.text))
            .map((node) => node.getText());
    assert.deepEqual(statements('after'), statements('before'), file + ' unrelated top-level statements');
    console.log('PASS ' + file + ' unrelated top-level statements (' + statements('before').length + ')');
}

function resultOf(run, data) {
    try {
        return { value: run(), data: JSON.stringify(data) };
    }
    catch(error) {
        return { error: [error.name, error.message], data: JSON.stringify(data) };
    }
}

function traceTable(table, reads, prefix = '', depth = 0) {
    return new Proxy(table, {
        get(target, key, self) {
            reads.push('get ' + prefix + String(key));
            const result = Reflect.get(target, key, self);
            if(depth === 0 && result !== null && (typeof result === 'object' || typeof result === 'function')) {
                return traceTable(result, reads, String(key) + '.', 1);
            }
            return result;
        },
        getOwnPropertyDescriptor(target, key) {
            reads.push('own ' + prefix + String(key));
            return Reflect.getOwnPropertyDescriptor(target, key);
        },
    });
}

function parserSide(side) {
    const reads = [];
    const functions = [
        'namedArgRegExCache',
        'getNamedArgRegEx',
        'getNamedPragmaArguments',
        'tripleSlashXMLCommentStartRegEx',
        'singleLinePragmaRegEx',
        'extractPragmas',
        'addPragmaForMatch',
    ];
    if(side === 'after') functions.push('isCommentPragmaName');
    const extract = execute(
        functions.map((name) => named(sources[side].parser, name)),
        'extractPragmas',
        { ...constants, commentPragmas: traceTable(pragmaTable, reads) },
    );
    return (comment, kind) => {
        reads.length = 0;
        const entries = [];
        const range = { kind, pos: 0, end: comment.length };
        const result = resultOf(() => extract(entries, range, comment), entries);
        assert(
            entries.every((entry) => entry.args.range === range),
            'pragma range identity: ' + comment,
        );
        return { result, reads: reads.slice() };
    };
}

const parseBefore = parserSide('before');
const parseAfter = parserSide('after');
for(const [label, kind, comments] of [
    [
        'triple slash',
        ts.SyntaxKind.SingleLineCommentTrivia,
        [
            '/// <reference path="a.ts" />',
            '/// <REFERENCE types="node" />',
            '/// <amd-module />',
            '/// <amd-module name="m" />',
            '/// <ts-check />',
            '/// <constructor path="a" />',
            '/// <unknown path="a" />',
        ],
    ],
    [
        'single line',
        ts.SyntaxKind.SingleLineCommentTrivia,
        ['// @ts-check', '// @ts-nocheck', '// @jsx h', '// @constructor', '// @param x'],
    ],
    [
        'multi line',
        ts.SyntaxKind.MultiLineCommentTrivia,
        ['/* @jsx h */', '/* @jsxImportSource preact */', '/** @param x @returns y */', '/* @__proto__ x */'],
    ],
]) {
    for(const comment of comments) {
        const stock = parseBefore(comment, kind),
            adapted = parseAfter(comment, kind);
        assert.deepEqual(adapted.result, stock.result, label + ': ' + comment);
        if(comment === '/* @jsxImportSource preact */') {
            const entries = JSON.parse(stock.result.data);
            assert.equal(entries.length, 1, 'jsxImportSource entry count');
            assert.equal(entries[0].name, 'jsximportsource');
            assert.equal(entries[0].args.arguments.factory, 'preact');
            console.log('PASS jsxImportSource preact on both sides');
        }
        if(JSON.stringify(stock.reads) !== JSON.stringify(adapted.reads)) {
            console.log(
                'READS ' +
                    JSON.stringify(comment) +
                    ' ' +
                    JSON.stringify(stock.reads) +
                    ' -> ' +
                    JSON.stringify(adapted.reads),
            );
        }
    }
    console.log('PASS ' + label + ' results, key order and errors (' + comments.length + ')');
}

function optionsSide(side) {
    const reads = [];
    const names = ['getCompilerOptionValue', 'getStrictOptionValue'];
    if(side === 'after') names.push('isStrictOptionName');
    const get = execute(
        names.map((name) => named(sources[side].utilities, name)),
        'exports.getCompilerOptionValue',
        {
            getAllowJSCompilerOption(options) {
                reads.push('allowJs stub');
                return options.allowJs;
            },
        },
    );
    return (options, option) => {
        reads.length = 0;
        const result = resultOf(() => get(traceTable(options, reads, '', 1), option));
        return { result, reads: reads.slice() };
    };
}

const optionBefore = optionsSide('before');
const optionAfter = optionsSide('after');
function descriptorObservation(side) {
    const descriptorReads = [];
    let calls = 0;
    const option = {
        get strictFlag() {
            descriptorReads.push('strictFlag');
            return true;
        },
        get name() {
            descriptorReads.push('name');
            return ++calls === 1 ? 'noImplicitAny' : 'strictNullChecks';
        },
    };
    const result = side({ noImplicitAny: false, strictNullChecks: true }, option);
    return { descriptorReads, ...result };
}

const stockDescriptor = descriptorObservation(optionBefore);
const adaptedDescriptor = descriptorObservation(optionAfter);
assert.deepEqual(stockDescriptor.descriptorReads, ['strictFlag', 'name'], 'stock descriptor read order');
assert.equal(stockDescriptor.result.value, false, 'stock descriptor result');
assert.deepEqual(adaptedDescriptor, stockDescriptor, 'strict descriptor reads and result');
console.log('PASS strict descriptor reads and result ' + JSON.stringify(adaptedDescriptor));
assert(after.utilities === expectedUtilities, 'utilities after text');
console.log('PASS utilities after text');

function compareOption(options, option) {
    const stock = optionBefore(options, option),
        adapted = optionAfter(options, option);
    assert.deepEqual(adapted, stock, JSON.stringify({ options, option }));
    return stock.result;
}

for(const name of [...strictKeys, 'notStrict']) {
    for(const strict of [true, false, undefined]) {
        for(const value of [true, false, undefined]) {
            const options = {};
            if(strict !== undefined) options.strict = strict;
            if(value !== undefined) options[name] = value;
            assert.equal(
                compareOption(options, { name, strictFlag: true }).value,
                value === undefined ? strict !== false : value,
                name + ' strict default',
            );
        }
    }
    console.log('PASS strict option ' + name + ' (9 combinations, identical reads)');
}
// Outside tsc's own option tables. Node returns true on both sides.
// Adamic's two backends stop exit 70 under documentation/rulings.md:309 (own keys only).
assert.equal(compareOption({ strict: false }, { name: 'constructor', strictFlag: true }).value, true);
console.log('PASS constructor strict lookup (Node true on both sides, ruled backend stop in probe)');
assert.equal(compareOption({ allowJs: true }, { name: 'allowJs', allowJsFlag: true }).value, true);
assert.equal(compareOption({ outDir: 'output' }, { name: 'outDir' }).value, 'output');
const typeNames = ['node'];
assert.equal(compareOption({ types: typeNames }, { name: 'types' }).value, typeNames);
console.log('PASS allowJs and plain option (identical reads)');

assert.deepEqual(plan(before), { parser: after.parser, utilities: after.utilities }, 'plan before');
assert.deepEqual(plan(after), { parser: after.parser, utilities: after.utilities }, 'plan replay');
console.log('PASS plan and replay equal snapshots');

const positionalHeader =
    'function addPragmaForMatch(pragmas: PragmaPseudoMapEntry[], range: CommentRange, kind: PragmaKindFlags, match: RegExpExecArray) {';
const strictHeader =
    'export function getCompilerOptionValue(options: CompilerOptions, option: CommandLineOption): unknown {';
for(const [side, snapshot] of [
    ['before', before],
    ['replay', after],
]) {
    const parser = replaceOnce(
        snapshot.parser,
        positionalHeader,
        text(
            positionalHeader +
                '\n    const isCommentPragmaName = (candidate: string): candidate is keyof PragmaPseudoMap =>\n' +
                '        candidate !== "jsximportsource" && Object.prototype.hasOwnProperty.call(commentPragmas, candidate);',
        ),
    );
    assert.throws(
        () => plan({ ...snapshot, parser }),
        /predicate name screen: isCommentPragmaName/,
        'reviewer shadow refusal on ' + side,
    );
    const xml = replaceOnce(
        snapshot.parser,
        'if (tripleSlash) {',
        text('if (tripleSlash) {\n        const isCommentPragmaName = false;'),
    );
    assert.throws(
        () => plan({ ...snapshot, parser: xml }),
        /predicate name screen: isCommentPragmaName/,
        'XML shadow refusal on ' + side,
    );
    const utilities = replaceOnce(
        snapshot.utilities,
        strictHeader,
        text(strictHeader + '\n    const isStrictOptionName = false;'),
    );
    assert.throws(
        () => plan({ ...snapshot, utilities }),
        /predicate name screen: isStrictOptionName/,
        'strict shadow refusal on ' + side,
    );
    console.log('PASS predicate name screen refusals on ' + side + ' (all three sites)');
}

for(const [label, file, from, to, message] of [
    [
        'a',
        'parser',
        'tripleSlash[1]!.toLowerCase() as keyof PragmaPseudoMap',
        'tripleSlash[1]!.toLowerCase() as keyof ConcretePragmaSpecs',
        /extractPragmas name cast/,
    ],
    [
        'b',
        'types',
        'export const commentPragmas: ConcretePragmaSpecs = {',
        text('export const commentPragmas: ConcretePragmaSpecs = {\n    "extra": { kind: 0 },'),
        /commentPragmas keys/,
    ],
    [
        'c',
        'utilities',
        '    | "useUnknownInCatchVariables";',
        text('    | "useUnknownInCatchVariables"\n    | "alwaysStrict";'),
        /StrictOptionName members/,
    ],
    [
        'd',
        'utilities',
        'return compilerOptions[flag] === undefined ? (compilerOptions.strict !== false) : !!compilerOptions[flag];',
        'return !!compilerOptions[flag];',
        /getStrictOptionValue text/,
    ],
    [
        'e',
        'parser',
        'function extractPragmas(',
        text('const isCommentPragmaName = false;\nfunction extractPragmas('),
        /predicate name screen: isCommentPragmaName/,
    ],
    [
        'f',
        'parser',
        text(
            '    const pragma = commentPragmas[name] as PragmaDefinition;\n    if (!pragma || !(pragma.kind! & kind)) {',
        ),
        text('    const pragma = commentPragmas[name];\n    if (!pragma || !(pragma.kind! & kind)) {'),
        /addPragmaForMatch pragma read/,
    ],
]) {
    const changed = replaceOnce(before[file], from, to);
    assert.throws(() => plan({ ...before, [file]: changed }), message);
    console.log('PASS refusal ' + label + ' ' + message.source);
}

function unique(nodes, label) {
    assert.equal(nodes.length, 1, label);
    return nodes[0];
}

function variable(statements, name) {
    return unique(
        statements
            .filter(ts.isVariableStatement)
            .flatMap((statement) => Array.from(statement.declarationList.declarations))
            .filter((node) => node.name.getText() === name),
        name + ' variable',
    );
}

function importSite(node) {
    assert(ts.isImportSpecifier(node), 'named import required');
    const list = node.parent;
    const statement = list.parent.parent;
    return [statement.moduleSpecifier.getText(), list.elements.indexOf(node), node.getText()];
}

function checkResolution(program, root, probe, report) {
    const checker = program.getTypeChecker();
    const file = (relative) => {
        const source = program.getSourceFile(path.join(root, relative));
        assert(source, relative + ' in compiler program');
        return source;
    };
    const parser = file(paths.parser);
    const utilities = file(paths.utilities);
    const types = file(paths.types);
    const bare = file(probe).statements[0].declarationList.declarations[0].initializer;
    const intrinsic = checker.getSymbolAtLocation(bare);
    assert(intrinsic && !intrinsic.declarations?.length, 'bare undefined intrinsic');
    const imports = sources.before.parser.statements
        .filter(ts.isImportDeclaration)
        .flatMap((statement) => [...(statement.importClause?.namedBindings?.elements ?? [])])
        .map((node) => JSON.stringify(importSite(node)));
    const pragma = named(parser, 'isCommentPragmaName');
    const strict = named(utilities, 'isStrictOptionName');
    const aliasTargets = new Map([
        ['commentPragmas', variable(types.statements, 'commentPragmas')],
        ['PragmaPseudoMap', named(types, 'PragmaPseudoMap')],
    ]);
    const beforeTypes = parse(before.types, 'types');
    const originalAliases = new Map([
        ['commentPragmas', variable(beforeTypes.statements, 'commentPragmas')],
        ['PragmaPseudoMap', named(beforeTypes, 'PragmaPseudoMap')],
    ]);
    for(const [name, node] of aliasTargets) {
        assert.equal(node.getStart(), originalAliases.get(name).getStart(), name + ' declaration position');
    }
    const members = new Map(
        [
            ['name', 'CommandLineOptionBase'],
            ['strictFlag', 'CommandLineOptionBase'],
            ['allowJsFlag', 'CommandLineOptionBase'],
            ['strict', 'CompilerOptions'],
        ].map(([name, owner]) => [
            name,
            unique(
                named(types, owner).members.filter((node) => node.name?.getText() === name),
                owner + '.' + name,
            ),
        ]),
    );
    const library = new Map([
        ['Object', ['Object', 'Object']],
        ['prototype', ['ObjectConstructor']],
        ['hasOwnProperty', ['Object']],
        ['call', ['Function']],
        ['toLowerCase', ['String']],
    ]);
    const failures = [];

    function location(node) {
        const source = node.getSourceFile();
        const { line, character } = source.getLineAndCharacterOfPosition(node.getStart(source));
        return (
            (program.isSourceFileDefaultLibrary(source)
                ? path.basename(source.fileName)
                : path.relative(root, source.fileName)) +
            ':' +
            (line + 1) +
            ':' +
            (character + 1)
        );
    }

    function walk(node, locals) {
        if(ts.isIdentifier(node)) {
            const name = node.text;
            const label = 'resolution ' + name + ' at ' + location(node);
            const symbol = checker.getSymbolAtLocation(node);
            const issues = [];
            let target = symbol;
            let via = '';
            if(symbol?.flags & ts.SymbolFlags.Alias) {
                const specifier = symbol.declarations?.length === 1 && symbol.declarations[0];
                if(specifier && ts.isImportSpecifier(specifier)) {
                    const site = importSite(specifier);
                    via = ' via ' + site[2] + ' from ' + site[0];
                    if(
                        specifier.getSourceFile() !== parser ||
                        imports.filter((pin) => pin === JSON.stringify(site)).length !== 1
                    ) {
                        issues.push('import absent from before snapshot' + via);
                    }
                }
                else {
                    issues.push('expected one named import');
                }
                target = checker.getAliasedSymbol(symbol);
            }
            const declarations = target?.declarations ?? [];
            const property = ts.isPropertyAccessExpression(node.parent) && node.parent.name === node;
            const expected = property ? members.get(name) : (locals.get(name) ?? aliasTargets.get(name));
            if(name === 'undefined') {
                if(symbol !== intrinsic) issues.push('expected bare undefined intrinsic');
            }
            else if(library.has(name)) {
                const owners = declarations.map((declaration) =>
                    declaration.name?.getText() === name && name === 'Object'
                        ? name
                        : declaration.parent.name?.getText(),
                );
                const pins = library.get(name);
                if(
                    !declarations.length ||
                    declarations.some(
                        (declaration) => !program.isSourceFileDefaultLibrary(declaration.getSourceFile()),
                    ) ||
                    JSON.stringify(owners) !== JSON.stringify(pins)
                ) {
                    issues.push('expected default-library declaration');
                }
                if(target !== symbol) issues.push('expected direct library binding');
            }
            else if(
                !expected ||
                declarations.length !== 1 ||
                declarations[0] !== expected ||
                aliasTargets.has(name) !== Boolean(via)
            ) {
                issues.push('expected pinned declaration');
            }
            const resolved =
                declarations.map(location).join(', ') ||
                (symbol === intrinsic ? 'scratch undefined intrinsic' : 'no declarations');
            if(issues.length) failures.push(...issues.map((issue) => label + ' ' + issue + ' -> ' + resolved));
            else if(report) console.log('PASS ' + label + via + ' -> ' + resolved);
        }
        ts.forEachChild(node, (child) => walk(child, locals));
    }

    walk(
        pragma,
        new Map([
            ['name', pragma.parameters[0]],
            ['isCommentPragmaName', pragma],
        ]),
    );
    walk(
        strict,
        new Map([
            ['name', strict.parameters[0]],
            ['isStrictOptionName', strict],
            ['StrictOptionName', named(utilities, 'StrictOptionName')],
        ]),
    );
    const extract = named(parser, 'extractPragmas');
    const xml = unique(
        extract.body.statements.filter((node) => ts.isIfStatement(node) && node.expression.getText() === 'tripleSlash'),
        'tripleSlash branch',
    );
    const positional = named(parser, 'addPragmaForMatch');
    for(const [block, capture] of [
        [xml.thenStatement, variable(extract.body.statements, 'tripleSlash')],
        [positional.body, positional.parameters.find((node) => node.name.getText() === 'match')],
    ]) {
        const local = variable(block.statements, 'name');
        const statement = local.parent.parent;
        const guard = block.statements[block.statements.indexOf(statement) + 1];
        assert(ts.isIfStatement(guard) && guard.expression.getText() === '!isCommentPragmaName(name)', 'pragma guard');
        const locals = new Map([
            ['name', local],
            [capture.name.getText(), capture],
            ['isCommentPragmaName', pragma],
        ]);
        walk(statement, locals);
        walk(guard, locals);
    }

    const option = named(utilities, 'getCompilerOptionValue');
    const arm = unique(
        option.body.statements.filter(
            (node) => ts.isIfStatement(node) && node.expression.getText() === 'option.strictFlag',
        ),
        'strict flag branch',
    );
    const locals = new Map([
        ...option.parameters.map((node) => [node.name.getText(), node]),
        ['name', variable(arm.thenStatement.statements, 'name')],
        ['isStrictOptionName', strict],
        ['getStrictOptionValue', named(utilities, 'getStrictOptionValue')],
        ['getAllowJSCompilerOption', variable(utilities.statements, 'getAllowJSCompilerOption')],
    ]);
    walk(arm, locals);
    walk(unique(option.body.statements.filter(ts.isReturnStatement), 'option fallback return'), locals);
    if(failures.length) throw new Error(failures.join('\n'));
}

function checkSnapshotResolution() {
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-dynamic-key-'));
    const root = path.join(scratch, 'after');
    fs.mkdirSync(root);
    const archivePaths = ['src/compiler', 'src/tsconfig-base.json', 'package.json'];
    const archive = execFileSync('git', ['-C', tree, 'archive', ref + '-after', ...archivePaths], {
        maxBuffer: 24 * 1024 * 1024,
    });
    execFileSync('tar', ['-x', '-C', root], { input: archive });
    const probe = 'src/compiler/zzIntrinsicProbe.ts';
    const objectShim = 'src/compiler/zzReviewObject.ts';

    const nodeTypes = require.resolve('@types/node/package.json', {
        paths: [path.dirname(require.resolve(process.env.CENSUS_TYPESCRIPT || 'typescript'))],
    });
    function program(directory, overrides = {}, outDir) {
        const configPath = path.join(directory, 'src/compiler/tsconfig.json');
        const config = ts.readConfigFile(configPath, ts.sys.readFile);
        assert(!config.error, 'compiler config');
        const parsed = ts.parseJsonConfigFileContent(config.config, ts.sys, path.dirname(configPath), {}, configPath);
        assert.deepEqual(parsed.errors, []);
        parsed.options.typeRoots = [path.dirname(path.dirname(nodeTypes))];
        const options = outDir
            ? {
                  ...parsed.options,
                  outDir,
                  composite: false,
                  declaration: false,
                  declarationMap: false,
                  emitDeclarationOnly: false,
                  sourceMap: false,
                  isolatedDeclarations: false,
              }
            : parsed.options;
        const files = new Map(
            Object.entries({
                [probe]: 'export const zzUndefined = undefined;',
                ...overrides,
            }).map(([relative, source]) => [path.join(directory, relative), source]),
        );
        const host = ts.createCompilerHost(options, true);
        const originalRead = host.readFile;
        const originalExists = host.fileExists;
        host.readFile = (file) => files.get(file) ?? originalRead(file);
        host.fileExists = (file) => files.has(file) || originalExists(file);
        host.getSourceFile = (file, target) => {
            const source = host.readFile(file);
            return source === undefined ? undefined : ts.createSourceFile(file, source, target, true);
        };
        return ts.createProgram([...new Set([...parsed.fileNames, ...files.keys()])], options, host);
    }

    const clean = program(root);
    checkResolution(clean, root, probe, true);
    const controlRoot = path.join(scratch, 'reviewer-control');
    fs.cpSync(root, controlRoot, { recursive: true });
    fs.writeFileSync(
        path.join(controlRoot, paths.parser),
        'import { Object } from "./zzReviewObject.js";' + eol + after.parser,
    );
    fs.writeFileSync(
        path.join(controlRoot, objectShim),
        `export const Object: { keys: typeof globalThis.Object.keys; prototype: { hasOwnProperty: { call(table: object, key: string): boolean } } } = {
    keys: globalThis.Object.keys,
    prototype: {
        hasOwnProperty: {
            call(table: object, key: string): boolean {
                return key !== "jsximportsource" && globalThis.Object.prototype.hasOwnProperty.call(table, key);
            },
        },
    },
};`,
    );
    const objectControl = program(controlRoot);
    assert.throws(
        () => checkResolution(objectControl, controlRoot, probe, false),
        (error) => {
            const [first, second] = error.message.split('\n');
            assert.match(
                first,
                /^resolution Object .*import absent from before snapshot via Object from "\.\/zzReviewObject\.js"/,
            );
            assert.match(second, /^resolution Object .*expected default-library declaration .*zzReviewObject\.ts:1:14/);
            console.log('PASS reviewer Object control: ' + first + '\nPASS reviewer Object control: ' + second);
            return true;
        },
        'reviewer Object import refusal',
    );
    const shadowControl = program(root, {
        [paths.utilities]: replaceOnce(
            after.utilities,
            strictHeader + eol,
            strictHeader + eol + '    const undefined = false;' + eol,
        ),
    });
    assert.throws(
        () => checkResolution(shadowControl, root, probe, false),
        (error) => {
            assert.match(error.message, /^resolution undefined .*expected bare undefined intrinsic/);
            console.log('PASS shadowed undefined control: ' + error.message);
            return true;
        },
        'shadowed undefined refusal',
    );

    // Run the actual parser module with its real imports and table.
    const comment = '/* @jsxImportSource preact */';
    for(const [side, overrides] of [
        ['before', { [paths.parser]: before.parser, [paths.utilities]: before.utilities }],
        ['after', {}],
    ]) {
        const out = path.join(scratch, side + '-js');
        const compilation = program(root, overrides, out);
        const diagnostics = ts.getPreEmitDiagnostics(compilation);
        assert.equal(
            diagnostics.length,
            0,
            ts.formatDiagnosticsWithColorAndContext(diagnostics, {
                getCurrentDirectory: () => root,
                getCanonicalFileName: (file) => file,
                getNewLine: () => '\n',
            }),
        );
        assert(!compilation.emit().emitSkipped, side + ' compiler emit');
        const { createSourceFile } = require(path.join(out, 'compiler/parser.js'));
        const pragma = createSourceFile('fixture.ts', comment, ts.ScriptTarget.Latest).pragmas.get('jsximportsource');
        assert.equal(pragma?.arguments.factory, 'preact', side + ' emitted JSX import source');
    }
    console.log('PASS emitted compiler preserves jsxImportSource preact on both sides');
}
checkSnapshotResolution();
