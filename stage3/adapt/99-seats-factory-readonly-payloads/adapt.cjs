#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

if(ts.version !== '6.0.3') throw new Error(`expected stock TypeScript 6.0.3, got ${ts.version}`);
if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');
const compiler = path.join(path.resolve(process.argv[2]), 'src/compiler');

function read(file) {
    const name = path.join(compiler, file);
    const text = fs.readFileSync(name, 'utf8');
    const source = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error(`cannot parse ${file}`);
    return { name, text, source, edits: [] };
}

function one(nodes, label) {
    if(nodes.length !== 1) throw new Error(`expected one ${label}, found ${nodes.length}`);
    return nodes[0];
}

function readonlyMember(file, member, stock, label, prefix) {
    const actual = member.getText(file.source);
    if(actual !== stock) throw new Error(`unexpected ${label}: ${actual}`);
    file.edits.push({ at: member.getStart(file.source), prefix });
}

// The property is writable even though its array elements are already readonly.
const builder = read('builder.ts');
for(const variant of ['MultiFile', 'Bundle']) {
    const name = `Incremental${variant}EmitBuildInfo`;
    const owner = one(
        builder.source.statements.filter((node) => ts.isInterfaceDeclaration(node) && node.name.text === name),
        name,
    );
    const label = `${name}.fileInfos`;
    const member = one(
        owner.members.filter(
            (node) => ts.isPropertySignature(node) && ts.isIdentifier(node.name) && node.name.text === 'fileInfos',
        ),
        label,
    );
    readonlyMember(builder, member, `fileInfos: readonly ${name}FileInfo[];`, label, 'readonly ');
}

const types = read('types.ts');
const pragma = one(
    types.source.statements.filter((node) => ts.isTypeAliasDeclaration(node) && node.name.text === 'PragmaPseudoMap'),
    'PragmaPseudoMap',
);
const stockPragma =
    'export type PragmaPseudoMap = { [K in keyof ConcretePragmaSpecs]: { arguments: PragmaArgumentType<K>; range: CommentRange; }; };';
if(
    pragma.getText(types.source) !== stockPragma ||
    !ts.isMappedTypeNode(pragma.type) ||
    !pragma.type.type ||
    !ts.isTypeLiteralNode(pragma.type.type)
) {
    throw new Error(`unexpected PragmaPseudoMap declaration: ${pragma.getText(types.source)}`);
}
const argumentsMember = one(
    pragma.type.type.members.filter(
        (node) => ts.isPropertySignature(node) && ts.isIdentifier(node.name) && node.name.text === 'arguments',
    ),
    'PragmaPseudoMap.arguments',
);
readonlyMember(types, argumentsMember, 'arguments: PragmaArgumentType<K>;', 'PragmaPseudoMap.arguments', 'readonly ');

// Validate every input before writing either file.
for(const file of [builder, types]) {
    if(fs.readFileSync(file.name, 'utf8') !== file.text)
        throw new Error(`source changed during adaptation: ${file.name}`);
}
for(const file of [builder, types]) {
    let output = file.text;
    for(const { at, prefix } of file.edits.sort((a, b) => b.at - a.at)) {
        output = output.slice(0, at) + prefix + output.slice(at);
    }
    fs.writeFileSync(file.name, output);
}
console.log(JSON.stringify({ files: 2, edits: 3, javascriptChanging: false }));
