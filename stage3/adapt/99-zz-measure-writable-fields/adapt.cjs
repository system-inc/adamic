#!/usr/bin/env node
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const ts = require("typescript");

const fields = [
    ["PropertySignature", "initializer"],
    ["MissingDeclaration", "modifiers"],
    ["ClassStaticBlockDeclaration", "modifiers"],
    ["NamespaceExportDeclaration", "modifiers"],
    ["IndexSignatureDeclaration", "modifiers"],
    ["ConstructorDeclaration", "type"],
    ["ConstructorDeclaration", "typeParameters"],
    ["GetAccessorDeclaration", "typeParameters"],
    ["SetAccessorDeclaration", "typeParameters"],
    ["SetAccessorDeclaration", "type"],
    ["MethodDeclaration", "exclamationToken"],
    ["ParameterDeclaration", "type"],
    ["PropertyDeclaration", "type"],
    ["StringLiteral", "singleQuote"],
    ["ImportTypeAssertionContainer", "assertClause"],
];

if (process.argv.length !== 3) {
    throw new Error("usage: node adapt.cjs ADAPTED_TYPESCRIPT_TREE");
}

const relative = "src/compiler/types.ts";
const file = path.join(process.argv[2], relative);
const original = fs.readFileSync(file, "utf8");
const source = ts.createSourceFile(file, original, ts.ScriptTarget.Latest, true);
if (source.parseDiagnostics.length) {
    throw new Error(`cannot parse ${relative}`);
}

const edits = [];
for (const [owner, field] of fields) {
    const interfaces = source.statements.filter(node => ts.isInterfaceDeclaration(node) && node.name.text === owner);
    const name = `${owner}.${field}`;
    if (interfaces.length !== 1) {
        throw new Error(`expected one interface ${owner}`);
    }
    const members = interfaces[0].members.filter(node =>
        ts.isPropertySignature(node) && ts.isIdentifier(node.name) && node.name.text === field);
    if (members.length !== 1) {
        throw new Error(`expected one direct declaration of ${name}`);
    }
    const member = members[0];
    const readonly = member.modifiers?.find(node => node.kind === ts.SyntaxKind.ReadonlyKeyword);
    const line = source.getLineAndCharacterOfPosition(member.name.getStart(source)).line + 1;
    console.log(`${relative}:${line} ${name}`);
    if (readonly) {
        const whitespace = /^[ \t]*/.exec(original.slice(readonly.end))[0];
        edits.push([readonly.getStart(source), readonly.end + whitespace.length]);
    }
}

if (edits.length !== 0 && edits.length !== fields.length) {
    throw new Error(`expected all ${fields.length} fields readonly or all writable, found ${edits.length} readonly`);
}

let updated = original;
for (const [start, end] of edits.sort((left, right) => right[0] - left[0])) {
    updated = updated.slice(0, start) + updated.slice(end);
}
if (updated !== original) {
    fs.writeFileSync(file, updated);
}
console.log(`99-zz-measure-writable-fields: removed ${edits.length} readonly modifiers`);
