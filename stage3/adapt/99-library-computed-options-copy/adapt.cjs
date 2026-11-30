#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

function refuse(message) {
    throw new Error(`computed-options copy: ${message}`);
}

if (ts.version !== '6.0.3') refuse(`expected stock TypeScript 6.0.3, got ${ts.version}`);
if (process.argv.length !== 3) refuse('usage: node adapt.cjs <tree>');

const relative = 'src/compiler/utilities.ts';
const file = path.resolve(process.argv[2], relative);
const text = fs.readFileSync(file, 'utf8');
const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
if (source.parseDiagnostics.length) refuse(`cannot parse ${relative}`);

function topLevelVariable(name) {
    const matches = source.statements.filter(ts.isVariableStatement)
        .flatMap(statement => [...statement.declarationList.declarations])
        .filter(declaration => ts.isIdentifier(declaration.name) && declaration.name.text === name);
    if (matches.length !== 1) {
        refuse(`expected one top-level ${name} in ${relative}, found ${matches.length}`);
    }
    return matches[0];
}

const declaration = topLevelVariable('computedOptions');
const statement = declaration.parent.parent;
const table = topLevelVariable('_computedOptions').initializer;
if (!table || !ts.isCallExpression(table) || !ts.isIdentifier(table.expression)
    || table.expression.text !== 'createComputedCompilerOptions' || table.arguments.length !== 1
    || !ts.isObjectLiteralExpression(table.arguments[0])) {
    refuse('expected _computedOptions to pass one object literal to createComputedCompilerOptions');
}

const keys = table.arguments[0].properties.map(property => {
    if (!ts.isPropertyAssignment(property) || !ts.isIdentifier(property.name)) {
        refuse('expected _computedOptions entries with identifier keys');
    }
    return property.name.text;
});
const expectedKeys = [
    'allowImportingTsExtensions', 'target', 'module', 'moduleResolution', 'moduleDetection',
    'isolatedModules', 'esModuleInterop', 'allowSyntheticDefaultImports', 'resolvePackageJsonExports',
    'resolvePackageJsonImports', 'resolveJsonModule', 'declaration', 'preserveConstEnums', 'incremental',
    'declarationMap', 'allowJs', 'useDefineForClassFields', 'noImplicitAny', 'noImplicitThis',
    'strictNullChecks', 'strictFunctionTypes', 'strictBindCallApply', 'strictPropertyInitialization',
    'strictBuiltinIteratorReturn', 'alwaysStrict', 'useUnknownInCatchVariables',
];
if (keys.length !== expectedKeys.length || keys.some((key, index) => key !== expectedKeys[index])) {
    refuse(`unexpected _computedOptions keys: ${JSON.stringify(keys)}`);
}

const declarationPrefix = 'export const computedOptions: Record<string, { dependencies: readonly string[]; computeValue: (options: CompilerOptions) => CompilerOptionsValue; }> = ';
const original = declarationPrefix + '_computedOptions;';
const newline = text.includes('\r\n') ? '\r\n' : '\n';
const copy = ['{', ...keys.map(key => `    ${key}: { dependencies: _computedOptions.${key}.dependencies, computeValue: _computedOptions.${key}.computeValue },`), '}'].join(newline);
const editedPrefix = 'export const computedOptions: Record<string, { readonly dependencies: readonly string[]; readonly computeValue: (options: CompilerOptions) => CompilerOptionsValue; }> = ';
const statementText = statement.getText(source);
const edited = statementText === original;
if (!edited && statementText !== editedPrefix + copy + ';') {
    refuse('computedOptions statement differs from the pinned declaration and copy');
}
if (edited) {
    if (fs.readFileSync(file, 'utf8') !== text) refuse(`source changed during adaptation: ${relative}`);
    fs.writeFileSync(file, text.slice(0, statement.getStart(source)) + editedPrefix + copy + ';' + text.slice(statement.end));
}

const at = source.getLineAndCharacterOfPosition(declaration.getStart(source));
console.log(JSON.stringify({
    typescript: ts.version,
    task: '#w743639',
    javascriptChanging: true,
    keys: keys.length,
    edits: [{ owner: 'source file', name: 'computedOptions',
        where: `${relative}:${at.line + 1}:${at.character + 1}`, edited }],
}, null, 2));
