#!/usr/bin/env node
'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const relative = 'src/compiler/types.ts';
const declarationText = [
    'export type TypeMapper =',
    '    | { kind: TypeMapKind.Simple; source: Type; target: Type; }',
    '    | { kind: TypeMapKind.Array; sources: readonly Type[]; targets: readonly Type[] | undefined; }',
    '    | { kind: TypeMapKind.Deferred; sources: readonly Type[]; targets: (() => Type)[]; }',
    '    | { kind: TypeMapKind.Function; func: (t: Type) => Type; debugInfo?: (() => string) | undefined; }',
    '    | { kind: TypeMapKind.Composite | TypeMapKind.Merged; mapper1: TypeMapper; mapper2: TypeMapper; };',
].join('\r\n');

function adapt(tree) {
    const file = path.join(tree, relative);
    const original = fs.readFileSync(file, 'utf8');
    const source = ts.createSourceFile(file, original, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, relative);
    const declarations = source.statements.filter(
        (node) => ts.isTypeAliasDeclaration(node) && node.name.text === 'TypeMapper',
    );
    assert.equal(declarations.length, 1, 'expected one TypeMapper alias');
    const [declaration] = declarations;
    assert(
        ts.getJSDocTags(declaration).some((tag) => tag.tagName.text === 'internal'),
        'expected @internal TypeMapper',
    );
    const actual = declaration.getText(source);
    if(actual === declarationText.replaceAll('{ kind:', '{ readonly kind:')) {
        throw new Error('TypeMapper.kind is already readonly');
    }
    if(actual !== declarationText) {
        throw new Error('TypeMapper declaration drift');
    }

    assert(ts.isUnionTypeNode(declaration.type), 'expected TypeMapper union');
    const edits = [];
    for(const member of declaration.type.types) {
        assert(ts.isTypeLiteralNode(member), 'expected TypeMapper type literal');
        const kinds = member.members.filter(
            (node) => ts.isPropertySignature(node) && node.name.getText(source) === 'kind',
        );
        assert.equal(kinds.length, 1, 'expected one kind per TypeMapper member');
        const [kind] = kinds;
        edits.push(kind.getStart(source));
    }

    let changed = original;
    for(const offset of edits.toReversed()) {
        changed = changed.slice(0, offset) + 'readonly ' + changed.slice(offset);
    }
    fs.writeFileSync(file, changed);
    return { declarationEdits: edits.length };
}

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
