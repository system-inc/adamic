#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

if(ts.version !== '6.0.3') throw new Error(`expected TypeScript 6.0.3, got ${ts.version}`);
if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');
const tree = path.resolve(process.argv[2]);

const optionSlots = [
    [
        'CommandLineOptionBase',
        '"string" | "number" | "boolean" | "object" | "list" | "listOrElement" | ReadonlyMap<string, number | string>',
    ],
    ['CommandLineOptionOfStringType', '"string"'],
    ['CommandLineOptionOfNumberType', '"number"'],
    ['CommandLineOptionOfBooleanType', '"boolean"'],
    ['CommandLineOptionOfCustomType', 'ReadonlyMap<string, number | string>'],
    ['TsConfigOnlyOption', '"object"'],
    ['CommandLineOptionOfListType', '"list" | "listOrElement"'],
];

const factoryName = 'createUnionOrIntersectionTypeNode';
const factoryHeader =
    'function createUnionOrIntersectionTypeNode(kind: SyntaxKind.UnionType | SyntaxKind.IntersectionType, types: readonly TypeNode[], parenthesize: (nodes: readonly TypeNode[]) => readonly TypeNode[])';
const factoryBody = [
    '{',
    '        const node = createBaseNode<UnionTypeNode | IntersectionTypeNode>(kind);',
    '        node.types = factory.createNodeArray(parenthesize(types));',
    '        node.transformFlags = TransformFlags.ContainsTypeScript;',
    '        return node;',
    '    }',
].join('\n');
const factoryReturn = ': UnionTypeNode | IntersectionTypeNode';

function parse(relative) {
    const file = path.join(tree, 'src/compiler', relative);
    const text = fs.readFileSync(file, 'utf8');
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error(`cannot parse ${relative}`);
    return { file, text, source, edits: [] };
}

function one(nodes, label) {
    if(nodes.length !== 1) throw new Error(`expected one ${label}, got ${nodes.length}`);
    return nodes[0];
}

const types = parse('types.ts');
const interfaces = types.source.statements.filter(ts.isInterfaceDeclaration);
for(const [name, type] of optionSlots) {
    const label = `${name}.type`;
    const owner = one(
        interfaces.filter((node) => node.name.text === name),
        name,
    );
    if(!ts.getJSDocTags(owner).some((tag) => tag.tagName.text === 'internal')) {
        throw new Error(`${name} must be @internal`);
    }
    const property = one(
        owner.members.filter((node) => node.name?.getText(types.source) === 'type'),
        label,
    );
    const expected = `type: ${type};`;
    const actual = property.getText(types.source);
    if(actual === `readonly ${expected}`) throw new Error(`${label} already adapted`);
    if(!ts.isPropertySignature(property) || actual !== expected) {
        throw new Error(`${label} declaration drift: ${actual}`);
    }
    types.edits.push({ offset: property.getStart(types.source), text: 'readonly ' });
}

const factory = parse('factory/nodeFactory.ts');
const createNodeFactory = one(
    factory.source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createNodeFactory',
    ),
    'createNodeFactory',
);
const worker = one(
    (createNodeFactory.body?.statements ?? []).filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === factoryName,
    ),
    factoryName,
);
const workerText = worker.getText(factory.source).replaceAll('\r\n', '\n');
if(workerText === factoryHeader + factoryReturn + ' ' + factoryBody) {
    throw new Error(`${factoryName} already adapted`);
}
if(!worker.body || workerText !== factoryHeader + ' ' + factoryBody) {
    throw new Error(`${factoryName} declaration drift`);
}
const close = one(
    worker.getChildren(factory.source).filter((node) => node.kind === ts.SyntaxKind.CloseParenToken),
    `${factoryName} closing parenthesis`,
);
factory.edits.push({ offset: close.end, text: factoryReturn });

for(const { file, text } of [types, factory]) {
    if(fs.readFileSync(file, 'utf8') !== text) throw new Error(`source changed during adaptation: ${file}`);
}
for(const { file, text, edits } of [types, factory]) {
    let adapted = text;
    for(const edit of edits.sort((a, b) => b.offset - a.offset)) {
        adapted = adapted.slice(0, edit.offset) + edit.text + adapted.slice(edit.offset);
    }
    if(adapted !== text) fs.writeFileSync(file, adapted);
}
console.log(JSON.stringify({ files: 2, declarationEdits: types.edits.length + factory.edits.length }));
