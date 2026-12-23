'use strict';

const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { checkBindings, readInputs } = require('../99-seats-fam2-dense-names/barrel-bindings.cjs');

const checkerFile = 'src/compiler/checker.ts';
const coreFile = 'src/compiler/core.ts';
const typesFile = 'src/compiler/types.ts';
// SHA-256 of checker.ts's import statements, with CRLF normalized to LF.
const importsPin = 'a77d7c8fa804f5c8ffe9414022aa34be9085eeb8481037393a22bef0153aadbb';
const bindings = [
    { name: 'mapDefined', file: coreFile, specifier: '../core.js' },
    { name: 'IndexInfo', file: typesFile, specifier: '../types.js' },
    { name: 'Declaration', file: typesFile, specifier: '../types.js' },
];
const before = 'copy.declarations = mapDefined(infos, i => i.declaration);';
const after = 'copy.declarations = mapDefined<IndexInfo, Declaration>(infos, i => i.declaration);';
const ownerPin = [
    'function getApplicableIndexSymbol(type: Type, keyType: Type) {',
    '        const infos = getApplicableIndexInfos(type, keyType);',
    '        if (infos.length && (type as ObjectType).members) {',
    '            const symbol = getIndexSymbolFromSymbolTable(resolveStructuredTypeMembers(type as ObjectType).members);',
    '            if (infos === getIndexInfosOfType(type)) {',
    '                return symbol;',
    '            }',
    '            else if (symbol) {',
    '                const symbolLinks = getSymbolLinks(symbol);',
    '                const declarationList = mapDefined(infos, i => i.declaration);',
    '                const nodeListId = map(declarationList, getNodeId).join(",");',
    '                if (!symbolLinks.filteredIndexSymbolCache) {',
    '                    symbolLinks.filteredIndexSymbolCache = new Map();',
    '                }',
    '                if (symbolLinks.filteredIndexSymbolCache.has(nodeListId)) {',
    '                    return symbolLinks.filteredIndexSymbolCache.get(nodeListId)!;',
    '                }',
    '                else {',
    '                    const copy = createSymbol(SymbolFlags.Signature, InternalSymbolName.Index);',
    '                    <declarations writer>',
    '                    if (type.aliasSymbol) {',
    '                        copy.parent = type.aliasSymbol;',
    '                    }',
    '                    else if (type.symbol) {',
    '                        copy.parent = type.symbol;',
    '                    }',
    '                    else {',
    '                        const declaration = copy.declarations[0];',
    '                        if (declaration === undefined) return undefined;',
    '                        copy.parent = getSymbolAtLocation(declaration.parent);',
    '                    }',
    '                    symbolLinks.filteredIndexSymbolCache.set(nodeListId, copy);',
    '                    return copy;',
    '                }',
    '            }',
    '        }',
    '    }',
].join('\n');
const producerPin = [
    'export function mapDefined<T, U>(array: readonly T[] | undefined, mapFn: (x: T, i: number) => U | undefined): U[] {',
    '    const result: U[] = [];',
    '    if (array !== undefined) {',
    '        for (let i = 0; i < array.length; i++) {',
    '            const mapped = mapFn(array[i]!, i);',
    '            if (mapped !== undefined) {',
    '                result.push(mapped);',
    '            }',
    '        }',
    '    }',
    '    return result;',
    '}',
].join('\n');
const slotPin = ['declarations?: Declaration[] | undefined;'].join('\n');
const inputPin = ['declaration?: IndexSignatureDeclaration | undefined;'].join('\n');

function find(root, test) {
    const found = [];
    function visit(node) {
        if(test(node)) found.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return found;
}

function one(nodes, test, name) {
    const matches = nodes.filter(test);
    assert(matches.length === 1, name + ' count drift');
    return matches[0];
}

function named(nodes, kind, name) {
    return one(nodes, (node) => kind(node) && node.name?.getText() === name, name);
}

function checkLineEndings(file, input) {
    const eol = input.includes('\r\n') ? '\r\n' : '\n';
    assert(!/[\r\n]/.test(input.replaceAll(eol, '')), file + ' mixed line endings or bare CR');
}

function parse(file, input) {
    const source = ts.createSourceFile(file, input, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file + ' invalid source');
    return source;
}

function normalize(input) {
    return input.replaceAll('\r\n', '\n');
}

function text(node) {
    return normalize(node.getText());
}

function hash(input) {
    return createHash('sha256').update(normalize(input)).digest('hex');
}

function isImportStatement(statement) {
    return ts.isImportDeclaration(statement) || ts.isImportEqualsDeclaration(statement);
}

function requireUnshadowedModuleBindings(checker) {
    function checkDeclaration(declaration) {
        const name = declaration.name;
        if(!name) return;
        if(ts.isBindingPattern(name)) {
            for(const element of name.elements) {
                if(ts.isBindingElement(element)) checkDeclaration(element);
            }
        }
        else if(ts.isIdentifier(name) && ['mapDefined', 'IndexInfo', 'Declaration'].includes(name.text)) {
            assert.fail(
                checkerFile + ': top-level ' + ts.SyntaxKind[declaration.kind] + ' declaration of ' + name.text,
            );
        }
    }

    // var in a top-level block or loop still binds in the module.
    function visitHoistedDeclarations(node) {
        if(ts.isFunctionLike(node) || ts.isClassLike(node) || ts.isModuleDeclaration(node)) return;
        if(ts.isVariableDeclarationList(node)) {
            if(!(node.flags & ts.NodeFlags.BlockScoped)) node.declarations.forEach(checkDeclaration);
            return;
        }
        ts.forEachChild(node, visitHoistedDeclarations);
    }

    for(const statement of checker.statements) {
        if(isImportStatement(statement) || ts.isNamespaceExportDeclaration(statement)) continue;
        if(ts.isVariableStatement(statement)) {
            statement.declarationList.declarations.forEach(checkDeclaration);
        }
        else if(ts.isDeclarationStatement(statement)) {
            checkDeclaration(statement);
        }
        else {
            visitHoistedDeclarations(statement);
        }
    }
}

function plan(inputs) {
    assert.equal(ts.version, '6.0.3');
    for(const file of [checkerFile, coreFile, typesFile]) checkLineEndings(file, inputs[file]);
    const [checker, core, types] = [checkerFile, coreFile, typesFile].map((file) => parse(file, inputs[file]));
    const producer = named(core.statements, ts.isFunctionDeclaration, 'mapDefined');
    assert.equal(text(producer), producerPin, 'mapDefined writer drift');
    const symbol = named(types.statements, ts.isInterfaceDeclaration, 'Symbol');
    const index = named(types.statements, ts.isInterfaceDeclaration, 'IndexInfo');
    assert.equal(
        text(named(symbol.members, ts.isPropertySignature, 'declarations')),
        slotPin,
        'Symbol.declarations contract drift',
    );
    assert.equal(
        text(named(index.members, ts.isPropertySignature, 'declaration')),
        inputPin,
        'IndexInfo.declaration contract drift',
    );
    requireUnshadowedModuleBindings(checker);
    const scope = named(checker.statements, ts.isFunctionDeclaration, 'createTypeChecker');
    const shadow = find(
        scope,
        (node) =>
            ts.isIdentifier(node) &&
            ['mapDefined', 'IndexInfo', 'Declaration'].includes(node.text) &&
            ts.isDeclarationName(node),
    );
    assert.equal(shadow.length, 0, 'declaration producer binding shadow');
    const owner = named(scope.body.statements, ts.isFunctionDeclaration, 'getApplicableIndexSymbol');
    const writer = one(
        find(owner.body, ts.isExpressionStatement),
        (node) => {
            const expr = node.expression;
            return (
                ts.isBinaryExpression(expr) &&
                expr.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
                ts.isPropertyAccessExpression(expr.left) &&
                ts.isIdentifier(expr.left.expression) &&
                expr.left.expression.text === 'copy' &&
                expr.left.name.text === 'declarations'
            );
        },
        'copy.declarations writer',
    );
    assert(ts.isCallExpression(writer.expression.right), 'copy.declarations writer call drift');
    const spelling = text(writer);
    assert(spelling !== after, 'copy.declarations already adapted');
    assert(spelling === before, 'copy.declarations writer text drift');
    const input = inputs[checkerFile];
    const start = writer.getStart(checker);
    const surroundings =
        input.slice(owner.getStart(checker), start) + '<declarations writer>' + input.slice(writer.end, owner.end);
    assert.equal(surroundings.replaceAll('\r\n', '\n'), ownerPin, 'copy.declarations writer path drift');
    checkBindings(inputs, bindings);
    const imports = checker.statements.filter(isImportStatement).map(text);
    assert(hash(imports.join('\n')) === importsPin, checkerFile + ' import statements text drift');
    return input.slice(0, start) + after + input.slice(writer.end);
}

module.exports = { plan };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    const tree = fs.realpathSync(process.argv[2]);
    const inputs = readInputs(tree);
    const output = plan(inputs);
    for(const [file, input] of Object.entries(inputs)) {
        assert.equal(fs.readFileSync(path.join(tree, file), 'utf8'), input, file + ' changed during planning');
    }
    if(output !== inputs[checkerFile]) fs.writeFileSync(path.join(tree, checkerFile), output);
    console.log(JSON.stringify({ file: checkerFile, edits: output === inputs[checkerFile] ? 0 : 1 }));
}
