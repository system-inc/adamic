'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

const checkerFile = 'src/compiler/checker.ts';
const coreFile = 'src/compiler/core.ts';
const utilitiesFile = 'src/compiler/utilities.ts';
const files = [checkerFile, coreFile, utilitiesFile];
const before = 'multiMapAddValue(seenNames, typeNode.typeName.escapedText, [type, result.length - 1]);';
const typeArguments = '<__String, [Type, number]>';
const after = before.replace('multiMapAddValue', 'multiMapAddValue' + typeArguments);

function parse(file, text) {
    assert(
        !/\r(?!\n)/.test(text) && !(text.includes('\r\n') && /(?<!\r)\n/.test(text)),
        `${file}: mixed line endings or bare CR`,
    );
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${file}: parse diagnostics`);
    return source;
}

function find(root, predicate) {
    const nodes = [];
    function visit(node) {
        if(predicate(node)) nodes.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return nodes;
}

function one(nodes, label) {
    assert.equal(nodes.length, 1, `${label}: expected one node`);
    return nodes[0];
}

function named(node, name) {
    return node.name?.text === name;
}

function fn(root, name) {
    return one(
        find(root, (node) => ts.isFunctionDeclaration(node) && named(node, name) && node.body),
        name,
    );
}

function ancestor(node, predicate) {
    for(let parent = node.parent; parent; parent = parent.parent) {
        if(predicate(parent)) return parent;
    }
}

function pin(node, text, label) {
    assert.equal(node?.getText().replace(/\r\n/g, '\n'), text, `${label}: snapshot drift`);
}

function checkWriters(core, utilities) {
    pin(
        one(
            core.statements.filter((node) => ts.isTypeAliasDeclaration(node) && named(node, 'MultiMap')),
            'MultiMap',
        ),
        'export type MultiMap<K, V> = Map<K, V[]>;',
        'MultiMap',
    );
    pin(
        fn(core, 'createMultiMap'),
        ['export function createMultiMap<K, V>(): MultiMap<K, V> {', '    return new Map<K, V[]>();', '}'].join('\n'),
        'createMultiMap fresh allocation',
    );
    pin(
        fn(core, 'multiMapAddValue'),
        [
            'export function multiMapAddValue<K, V>(map: Map<K, V[]>, key: K, value: V): V[] {',
            '    let values = map.get(key);',
            '    if (values !== undefined) {',
            '        values.push(value);',
            '    }',
            '    else {',
            '        map.set(key, values = [value]);',
            '    }',
            '    return values;',
            '}',
        ].join('\n'),
        'multiMapAddValue writer paths',
    );
    pin(
        fn(utilities, 'arrayIsHomogeneous'),
        [
            'export function arrayIsHomogeneous<T>(array: readonly T[], comparer: EqualityComparer<T> = equateValues): boolean {',
            '    if (array.length < 2) return true;',
            '    const first = array[0]!;',
            '    for (let i = 1, length = array.length; i < length; i++) {',
            '        const target = array[i]!;',
            '        if (!comparer(first, target)) return false;',
            '    }',
            '    return true;',
            '}',
        ].join('\n'),
        'arrayIsHomogeneous reader path',
    );
}

function checkImports(source, references) {
    const options = { noResolve: true, noLib: true };
    const host = ts.createCompilerHost(options);
    host.getSourceFile = (file) => (file === source.fileName ? source : undefined);
    const checker = ts.createProgram([source.fileName], options, host).getTypeChecker();
    for(const reference of references) {
        const symbol = checker.getSymbolAtLocation(reference);
        const declaration = symbol?.declarations?.[0];
        const importedFrom = declaration && ancestor(declaration, ts.isImportDeclaration);
        assert(
            declaration &&
                ts.isImportSpecifier(declaration) &&
                !declaration.propertyName &&
                importedFrom?.moduleSpecifier.text === './_namespaces/ts.js',
            `${reference.getText()}: helper import drift`,
        );
    }
}

function plan(inputs) {
    assert.equal(ts.version, '6.0.3');
    const input = inputs[checkerFile];
    const source = parse(checkerFile, input);
    const core = parse(coreFile, inputs[coreFile]);
    const utilities = parse(utilitiesFile, inputs[utilitiesFile]);
    checkWriters(core, utilities);

    const outer = fn(source, 'createTypeChecker');
    const builder = fn(outer, 'createNodeBuilder');
    const owner = fn(builder, 'mapToTypeNodes');
    assert(
        outer.parent === source &&
            ancestor(builder, ts.isFunctionDeclaration) === outer &&
            ancestor(owner, ts.isFunctionDeclaration) === builder,
        'mapToTypeNodes: owner path drift',
    );
    const declaration = one(
        find(owner, (node) => ts.isVariableDeclaration(node) && named(node, 'seenNames')),
        'seenNames',
    );
    pin(
        declaration.parent.parent,
        'const seenNames = mayHaveNameCollisions ? createMultiMap<__String, [Type, number]>() : undefined;',
        'seenNames declaration',
    );
    for(const [name, text] of [
        [
            'mayHaveNameCollisions',
            'const mayHaveNameCollisions = !(context.flags & NodeBuilderFlags.UseFullyQualifiedType);',
        ],
        ['result', 'const result: TypeNode[] = [];'],
    ]) {
        const binding = one(
            find(owner, (node) => ts.isVariableDeclaration(node) && named(node, name)),
            `mapToTypeNodes.${name}`,
        );
        pin(binding.parent.parent, text, `mapToTypeNodes.${name}`);
    }

    const call = one(
        find(
            owner,
            (node) =>
                ts.isCallExpression(node) &&
                ts.isIdentifier(node.expression) &&
                node.expression.text === 'multiMapAddValue' &&
                node.arguments[0]?.getText() === 'seenNames',
        ),
        'mapToTypeNodes tuple call',
    );
    const statement = call.parent;
    assert(ts.isExpressionStatement(statement), 'mapToTypeNodes: result must be discarded');
    const text = statement.getText(source);
    assert.notEqual(text, after, 'mapToTypeNodes tuple call: already adapted');
    assert(text === before, 'mapToTypeNodes tuple call: statement drift');

    const guard = statement.parent.parent;
    assert(
        ts.isIfStatement(guard) && guard.thenStatement === statement.parent && ts.isBinaryExpression(guard.expression),
        'mapToTypeNodes: writer guard path drift',
    );
    pin(guard.expression, 'seenNames && isIdentifierTypeReference(typeNode)', 'writer guard');
    const typeGuard = guard.parent.parent;
    assert(
        ts.isIfStatement(typeGuard) && typeGuard.thenStatement === guard.parent,
        'mapToTypeNodes: typeNode guard path drift',
    );
    pin(typeGuard.expression, 'typeNode', 'typeNode guard');
    const loop = ancestor(typeGuard, ts.isForOfStatement);
    pin(loop?.initializer, 'const type', 'tuple element producer binding');
    pin(loop?.expression, 'types', 'tuple element producer iterable');
    const typeNode = one(
        loop.statement.statements.filter(
            (node) =>
                ts.isVariableStatement(node) &&
                node.declarationList.declarations.some((binding) => named(binding, 'typeNode')),
        ),
        'loop typeNode binding',
    );
    pin(typeNode, 'const typeNode = typeToTypeNodeHelper(type, context);', 'key producer');

    const reader = one(
        find(owner, (node) => ts.isCallExpression(node) && node.expression.getText() === 'seenNames.forEach'),
        'seenNames reader',
    );
    pin(
        reader,
        [
            'seenNames.forEach(types => {',
            '                        if (!arrayIsHomogeneous(types, ([a], [b]) => typesAreSameReference(a, b))) {',
            '                            for (const [type, resultIndex] of types) {',
            '                                result[resultIndex] = typeToTypeNodeHelper(type, context);',
            '                            }',
            '                        }',
            '                    })',
        ].join('\n'),
        'seenNames bucket reader',
    );
    const readerGuard = reader.parent.parent.parent;
    assert(
        ts.isIfStatement(readerGuard) &&
            readerGuard.thenStatement === reader.parent.parent &&
            ts.isIdentifier(readerGuard.expression) &&
            readerGuard.expression.text === 'seenNames',
        'seenNames: reader guard path drift',
    );
    const pinnedReferences = [
        declaration.name,
        guard.expression.left,
        call.arguments[0],
        readerGuard.expression,
        reader.expression.expression,
    ];
    const references = find(owner, (node) => ts.isIdentifier(node) && node.text === 'seenNames');
    assert(
        references.length === pinnedReferences.length &&
            references.every((node, index) => node === pinnedReferences[index]),
        'seenNames: alias or writer drift',
    );
    const factory = declaration.initializer.whenTrue;
    const comparison = one(
        find(reader, (node) => ts.isCallExpression(node) && node.expression.getText() === 'arrayIsHomogeneous'),
        'arrayIsHomogeneous',
    );
    checkImports(source, [call.expression, factory.expression, comparison.expression]);

    const end = call.expression.end;
    const output = input.slice(0, end) + typeArguments + input.slice(end);
    parse(checkerFile, output);
    return output;
}

function adapt(tree) {
    const inputs = Object.fromEntries(files.map((file) => [file, fs.readFileSync(path.join(tree, file), 'utf8')]));
    const output = plan(inputs);
    for(const file of files) {
        assert.equal(fs.readFileSync(path.join(tree, file), 'utf8'), inputs[file], `${file}: changed during planning`);
    }
    fs.writeFileSync(path.join(tree, checkerFile), output);
    return { files: 1, edits: 1, javascriptIdentical: true };
}

module.exports = { adapt, plan };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
