#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

if(ts.version !== '6.0.3') throw new Error(`expected TypeScript 6.0.3, got ${ts.version}`);
if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');

const slots = [
    ['CommandLineOptionBase', 'defaultValueDescription?: string | number | boolean | DiagnosticMessage | undefined;'],
    ['CommandLineOptionOfStringType', 'defaultValueDescription?: string | undefined | DiagnosticMessage;'],
    ['CommandLineOptionOfNumberType', 'defaultValueDescription: number | undefined | DiagnosticMessage;'],
    ['CommandLineOptionOfBooleanType', 'defaultValueDescription: boolean | undefined | DiagnosticMessage;'],
    ['CommandLineOptionOfCustomType', 'defaultValueDescription: number | string | undefined | DiagnosticMessage;'],
];

function one(nodes, label) {
    if(nodes.length !== 1) throw new Error(`expected one ${label}, got ${nodes.length}`);
    return nodes[0];
}

const file = path.join(process.argv[2], 'src/compiler/types.ts');
const text = fs.readFileSync(file, 'utf8');
const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
if(source.parseDiagnostics.length) throw new Error('cannot parse types.ts');
const interfaces = source.statements.filter(ts.isInterfaceDeclaration);
const edits = [];
for(const [name, expected] of slots) {
    const label = `${name}.defaultValueDescription`;
    const owner = one(
        interfaces.filter((node) => node.name.text === name),
        name,
    );
    if(!ts.getJSDocTags(owner).some((tag) => tag.tagName.text === 'internal')) {
        throw new Error(`${name} must be @internal`);
    }
    const property = one(
        owner.members.filter((node) => node.name?.getText(source) === 'defaultValueDescription'),
        label,
    );
    const actual = property.getText(source);
    if(actual === `readonly ${expected}`) throw new Error(`${label} already adapted`);
    if(!ts.isPropertySignature(property) || actual !== expected) {
        throw new Error(`${label} declaration drift: ${actual}`);
    }
    edits.push(property.getStart(source));
}

if(fs.readFileSync(file, 'utf8') !== text) throw new Error(`source changed during adaptation: ${file}`);
let adapted = text;
for(const offset of edits.sort((a, b) => b - a)) {
    adapted = adapted.slice(0, offset) + 'readonly ' + adapted.slice(offset);
}
fs.writeFileSync(file, adapted);
console.log(JSON.stringify({ files: 1, declarationEdits: edits.length }));
