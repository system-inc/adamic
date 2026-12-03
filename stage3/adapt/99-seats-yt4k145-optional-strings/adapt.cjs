'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

const resolver = 'src/compiler/moduleNameResolver.ts';
const utilities = 'src/compiler/utilities.ts';
const extensionHelpers = 'src/compiler/path.ts';
const coreHelpers = 'src/compiler/core.ts';
const editedPaths = [resolver, utilities];
const paths = [...editedPaths, extensionHelpers, coreHelpers];

const lists = [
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
];

const guard = [
    'extensions & Extensions.TypeScript && fileExtensionIsOneOf(candidate, supportedTSImplementationExtensions) ||',
    '        extensions & Extensions.Declaration && fileExtensionIsOneOf(candidate, supportedDeclarationExtensions)',
].join('\n');
const preceding = 'const result = tryFile(candidate, onlyRecordFailures, state);';
const extractBefore = [
    'export function tryExtractTSExtension(fileName: string): string | undefined {',
    '    return find(supportedTSExtensionsForExtractExtension, extension => fileExtensionIs(fileName, extension));',
    '}',
].join('\n');
const extractAfter = extractBefore.replace('): string | undefined', '): Extension | undefined');
const castBefore = 'const ext = tryExtractTSExtension(candidate) as Extension;';
const castAfter = 'const ext = tryExtractTSExtension(candidate)!;';

function one(nodes, predicate, label) {
    const matches = nodes.filter(predicate);
    assert.equal(matches.length, 1, label + ' must occur exactly once');
    return matches[0];
}

function binding(node, name) {
    return (
        ts.isVariableStatement(node) &&
        node.declarationList.declarations.some((decl) => ts.isIdentifier(decl.name) && decl.name.text === name)
    );
}

function text(node, source) {
    return node.getText(source).replaceAll('\r\n', '\n');
}

const namespace = './_namespaces/ts.js';
const proofNames = new Set([
    'fileExtensionIsOneOf',
    'supportedTSImplementationExtensions',
    'supportedDeclarationExtensions',
    'tryExtractTSExtension',
    'find',
    'supportedTSExtensionsForExtractExtension',
    'fileExtensionIs',
]);
const helperPins = [
    [
        'fileExtensionIs',
        [
            'export function fileExtensionIs(path: string, extension: string): boolean {',
            '    return path.length > extension.length && endsWith(path, extension);',
            '}',
        ].join('\n'),
    ],
    [
        'fileExtensionIsOneOf',
        [
            'export function fileExtensionIsOneOf(path: string, extensions: readonly string[]): boolean {',
            '    for (const extension of extensions) {',
            '        if (fileExtensionIs(path, extension)) {',
            '            return true;',
            '        }',
            '    }',
            '',
            '    return false;',
            '}',
        ].join('\n'),
    ],
];

// Each record identifies a table, its AST context, its owner and that context's text.
const declarationMentions = lists.map(([name, statement]) => [name, 'VariableStatement', '<module>', statement]);
const implementation = 'supportedTSImplementationExtensions';
const declarationTable = 'supportedDeclarationExtensions';
const extraction = 'supportedTSExtensionsForExtractExtension';
const reviewedMentions = {
    [resolver]: [
        [implementation, 'ImportSpecifier', '<module>', implementation],
        [declarationTable, 'ImportSpecifier', '<module>', declarationTable],
        ...[implementation, declarationTable].flatMap((name) => [
            [name, 'CallExpression', 'extensionsToExtensionsArray', 'result.push(...' + name + ')'],
            [
                name,
                'CallExpression',
                'loadFileNameFromPackageJsonField',
                'fileExtensionIsOneOf(candidate, ' + name + ')',
            ],
        ]),
    ],
    [utilities]: [
        ...declarationMentions,
        [
            extraction,
            'CallExpression',
            'tryExtractTSExtension',
            'find(supportedTSExtensionsForExtractExtension, extension => fileExtensionIs(fileName, extension))',
        ],
        [
            implementation,
            'CallExpression',
            'hasImplementationTSFileExtension',
            'some(supportedTSImplementationExtensions, extension => fileExtensionIs(fileName, extension))',
        ],
    ],
};

function location(source, node) {
    const { line, character } = source.getLineAndCharacterOfPosition(node.getStart(source));
    return source.fileName + ':' + (line + 1) + ':' + (character + 1);
}

function namedNodes(root, names, includeQuoted = false) {
    const result = [];
    function visit(node) {
        if((ts.isIdentifier(node) || (includeQuoted && ts.isStringLiteralLike(node))) && names.has(node.text))
            result.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return result;
}

function localBinding(source, name, matches) {
    assert(matches.length === 1, 'proof binding: ' + name + ' at ' + location(source, matches[1] ?? source));
    return matches[0];
}

function screenBindings(source, localNames, imports) {
    const allowed = new Set(localNames);
    for(const name of imports) {
        const candidates = [];
        for(const node of source.statements) {
            if(
                !ts.isImportDeclaration(node) ||
                !ts.isStringLiteral(node.moduleSpecifier) ||
                node.moduleSpecifier.text !== namespace ||
                node.importClause?.isTypeOnly
            )
                continue;
            const bindings = node.importClause?.namedBindings;
            if(!bindings || !ts.isNamedImports(bindings)) continue;
            for(const specifier of bindings.elements) {
                if(specifier.name.text === name && !specifier.propertyName && !specifier.isTypeOnly) {
                    candidates.push(specifier.name);
                }
            }
        }
        if(candidates.length !== 1) {
            const unexpected = candidates[1] ?? namedNodes(source, new Set([name])).find(ts.isDeclarationName);
            assert.fail('proof import: ' + name + ' at ' + location(source, unexpected ?? source));
        }
        allowed.add(candidates[0]);
    }
    for(const identifier of namedNodes(source, proofNames)) {
        if(ts.isDeclarationName(identifier) && !allowed.has(identifier)) {
            assert.fail('proof binding: ' + identifier.text + ' at ' + location(source, identifier));
        }
    }
}

function proofCalls(source, root, name, expected) {
    const calls = namedNodes(root, new Set([name])).filter(
        (node) => ts.isCallExpression(node.parent) && node.parent.expression === node,
    );
    assert(calls.length === expected, 'proof call: ' + name + ' at ' + location(source, calls[expected] ?? root));
    return calls.map((node) => node.parent);
}

function mentionContext(identifier) {
    const parent = identifier.parent;
    if(ts.isImportSpecifier(parent)) return parent;
    if(ts.isVariableDeclaration(parent) && parent.name === identifier) return parent.parent.parent;
    if(ts.isCallExpression(parent)) return parent;
    if(ts.isSpreadElement(parent) && ts.isCallExpression(parent.parent)) return parent.parent;
    return identifier;
}

function screenMentions(source) {
    const records = reviewedMentions[source.fileName];
    const owners = new Map();
    for(const name of new Set(records.map((record) => record[2]))) {
        if(name === '<module>') continue;
        owners.set(
            name,
            one(
                source.statements,
                (node) => ts.isFunctionDeclaration(node) && node.name?.text === name,
                'table mention owner: ' + name,
            ),
        );
    }
    const pending = new Set(
        records.map(([name, kind, owner, spelling]) => JSON.stringify([name, ts.SyntaxKind[kind], owner, spelling])),
    );
    for(const identifier of namedNodes(source, new Set(lists.map(([name]) => name)), true)) {
        const context = mentionContext(identifier);
        const owner = ts.findAncestor(context, ts.isFunctionLike);
        const name = owner?.name?.getText(source);
        const ownerKey = owner ? (owners.get(name) === owner ? name : '<unreviewed owner>') : '<module>';
        const record = [identifier.text, context.kind, ownerKey, text(context, source)];
        assert(
            pending.delete(JSON.stringify(record)),
            'table mention: ' + identifier.text + ' at ' + location(source, identifier),
        );
    }
    assert(pending.size === 0, 'table mention missing in ' + source.fileName + ': ' + [...pending][0]);
}

const corePins = [
    [
        'find',
        [
            'export function find<T>(array: readonly T[] | undefined, predicate: (element: T, index: number) => boolean, startIndex?: number): T | undefined {',
            '    if (array === undefined) return undefined;',
            '    for (let i = startIndex ?? 0; i < array.length; i++) {',
            '        const value = array[i]!;',
            '        if (predicate(value, i)) {',
            '            return value;',
            '        }',
            '    }',
            '    return undefined;',
            '}',
        ].join('\n'),
    ],
    [
        'some',
        [
            'export function some<T>(array: readonly T[] | undefined, predicate?: (value: T) => boolean): boolean {',
            '    if (array !== undefined) {',
            '        if (predicate !== undefined) {',
            '            for (let i = 0; i < array.length; i++) {',
            '                if (predicate(array[i]!)) {',
            '                    return true;',
            '                }',
            '            }',
            '        }',
            '        else {',
            '            return array.length > 0;',
            '        }',
            '    }',
            '    return false;',
            '}',
        ].join('\n'),
    ],
    [
        'endsWith',
        [
            'export function endsWith(str: string, suffix: string, ignoreCase?: boolean): boolean {',
            '    const expectedPos = str.length - suffix.length;',
            '    return expectedPos >= 0 && (',
            '        ignoreCase',
            '            ? equateStringsCaseInsensitive(str.slice(expectedPos), suffix)',
            '            : str.indexOf(suffix, expectedPos) === expectedPos',
            '    );',
            '}',
        ].join('\n'),
    ],
];
const copyBody = [
    'function extensionsToExtensionsArray(extensions: Extensions) {',
    '    const result: Extension[] = [];',
    '    if (extensions & Extensions.TypeScript) result.push(...supportedTSImplementationExtensions);',
    '    if (extensions & Extensions.JavaScript) result.push(...supportedJSExtensionsFlat);',
    '    if (extensions & Extensions.Declaration) result.push(...supportedDeclarationExtensions);',
    '    if (extensions & Extensions.Json) result.push(Extension.Json);',
    '    return result;',
    '}',
].join('\n');

function plan(files) {
    assert.equal(ts.version, '6.0.3');
    for(const relative of paths) {
        const input = files[relative];
        assert(input.includes('\r\n') && !/[\r\n]/.test(input.replaceAll('\r\n', '')), relative + ' line endings');
    }
    function parse(relative) {
        const source = ts.createSourceFile(relative, files[relative], ts.ScriptTarget.Latest, true);
        assert.equal(source.parseDiagnostics.length, 0, 'invalid source: ' + relative);
        return source;
    }
    const utilitySource = parse(utilities);
    const resolverSource = parse(resolver);
    const helperSource = parse(extensionHelpers);
    const tableDeclarations = lists.map(([name]) =>
        localBinding(
            utilitySource,
            name,
            utilitySource.statements.filter((node) => binding(node, name)),
        ),
    );
    const extractor = localBinding(
        utilitySource,
        'tryExtractTSExtension',
        utilitySource.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'tryExtractTSExtension',
        ),
    );
    screenBindings(
        resolverSource,
        [],
        ['fileExtensionIs', 'fileExtensionIsOneOf', implementation, declarationTable, 'tryExtractTSExtension'],
    );
    screenBindings(
        utilitySource,
        [extractor.name, ...tableDeclarations.map((statement) => statement.declarationList.declarations[0].name)],
        ['find', 'fileExtensionIs', 'fileExtensionIsOneOf'],
    );

    for(const [index, [name, expected]] of lists.entries()) {
        assert(text(tableDeclarations[index], utilitySource) === expected, name + ' statement changed');
    }
    for(const [source, pins] of [
        [helperSource, helperPins],
        [parse(coreHelpers), corePins],
        [resolverSource, [['extensionsToExtensionsArray', copyBody]]],
    ]) {
        for(const [name, expected] of pins) {
            const helper = one(
                source.statements,
                (node) => ts.isFunctionDeclaration(node) && node.body && node.name?.text === name,
                name + ' helper',
            );
            assert(text(helper, source) === expected, 'proof helper: ' + name + ' at ' + location(source, helper));
        }
    }
    const internalTags = ts.getJSDocTags(extractor).filter((tag) => tag.tagName.text === 'internal');
    assert(internalTags.length === 1, 'tryExtractTSExtension must have one @internal tag');
    const extractorText = text(extractor, utilitySource);
    assert(
        extractorText === extractBefore || extractorText === extractAfter,
        'tryExtractTSExtension declaration changed',
    );

    const owner = one(
        resolverSource.statements,
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'loadFileNameFromPackageJsonField',
        'loadFileNameFromPackageJsonField',
    );
    assert(owner.body, 'loadFileNameFromPackageJsonField body missing');
    const branch = one(
        owner.body.statements,
        (node) =>
            ts.isIfStatement(node) &&
            ts.isBlock(node.thenStatement) &&
            node.thenStatement.statements.some((statement) => binding(statement, 'ext')),
        'extension guard',
    );
    assert(text(branch.expression, resolverSource) === guard, 'extension guard changed');
    const block = branch.thenStatement.statements;
    const declaration = one(block, (node) => binding(node, 'ext'), 'extension cast');
    assert(
        block[1] === declaration && text(block[0], resolverSource) === preceding,
        'extension lookup predecessor changed',
    );
    const castText = text(declaration, resolverSource);
    assert(castText === castBefore || castText === castAfter, 'extension cast statement changed');

    const guardCalls = proofCalls(resolverSource, branch.expression, 'fileExtensionIsOneOf', 2);
    for(const [index, name] of [implementation, declarationTable].entries()) {
        const argument = guardCalls[index].arguments[1];
        assert(
            argument && ts.isIdentifier(argument) && argument.text === name,
            'proof argument: ' + name + ' at ' + location(resolverSource, argument ?? guardCalls[index]),
        );
    }
    proofCalls(resolverSource, declaration, 'tryExtractTSExtension', 1);
    proofCalls(utilitySource, extractor, 'find', 1);
    proofCalls(utilitySource, extractor, 'fileExtensionIs', 1);
    screenMentions(resolverSource);
    screenMentions(utilitySource);

    const adapted = extractorText === extractAfter;
    assert(adapted === (castText === castAfter), 'partially adapted optional strings');
    if(adapted) return files;

    const initializer = declaration.declarationList.declarations[0].initializer;
    assert(ts.isAsExpression(initializer), 'expected extension assertion');
    return {
        ...files,
        [utilities]:
            files[utilities].slice(0, extractor.type.getStart(utilitySource)) +
            'Extension | undefined' +
            files[utilities].slice(extractor.type.end),
        [resolver]: files[resolver].slice(0, initializer.expression.end) + '!' + files[resolver].slice(initializer.end),
    };
}

function adapt(tree) {
    const files = Object.fromEntries(
        paths.map((relative) => [relative, fs.readFileSync(path.join(tree, relative), 'utf8')]),
    );
    const updated = plan(files);
    for(const relative of editedPaths) {
        if(updated[relative] !== files[relative]) {
            fs.writeFileSync(path.join(tree, relative), updated[relative]);
        }
    }
    console.log(updated === files ? 'optional strings already adapted' : 'adapted optional strings: O1');
}

module.exports = { paths, plan };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    adapt(path.resolve(process.argv[2]));
}
