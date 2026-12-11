'use strict';

const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

const checkerFile = 'src/compiler/checker.ts';
const coreFile = 'src/compiler/core.ts';
const typesFile = 'src/compiler/types.ts';
const barrelFile = 'src/compiler/_namespaces/ts.ts';
// SHA-256 of the measured input text with CRLF normalized to LF.
const wholePins = new Map([
    ['src/compiler/tsconfig.json', '1a0e235e4bd288fae2f5d1b507d69b64b9eabe1b7bf97e85f8ad25e2750407a3'],
    ['src/tsconfig-base.json', '6bc4430c99bf6826107dbfa9c010abb5bd03bd1c7f5c2c805063008c3f9e039b'],
    ['package.json', 'f875dff6a05b632b92280bb85ba529f02e853eb12ccf3101de8ff76556ef26f2'],
    ['src/compiler/_namespaces/ts.ts', '435ed85dbf7d2aba6ca1e6d803d0c951e5aada141d0bc3cad2f30729b2562e58'],
]);
const importsPin = 'a77d7c8fa804f5c8ffe9414022aa34be9085eeb8481037393a22bef0153aadbb';
const files = [checkerFile, coreFile, typesFile, ...wholePins.keys()];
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

function moduleSpecifier(statement) {
    if(ts.isImportDeclaration(statement) || ts.isExportDeclaration(statement)) {
        return statement.moduleSpecifier?.text;
    }
    if(ts.isImportEqualsDeclaration(statement) && ts.isExternalModuleReference(statement.moduleReference)) {
        return statement.moduleReference.expression?.text;
    }
}

function requireRelativeSpecifiers(sources) {
    for(const source of sources) {
        for(const statement of source.statements) {
            const specifier = moduleSpecifier(statement);
            if(specifier !== undefined) {
                assert(
                    /^(?:\.\/|\.\.\/)/.test(specifier),
                    source.fileName + ': module specifier ' + JSON.stringify(specifier) + ' is not relative',
                );
            }
        }
    }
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
    for(const file of files) checkLineEndings(file, inputs[file]);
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
    for(const [file, expected] of wholePins) {
        assert(hash(inputs[file]) === expected, file + ' text drift');
    }
    const imports = checker.statements.filter(isImportStatement).map(text);
    assert(hash(imports.join('\n')) === importsPin, checkerFile + ' import statements text drift');
    const barrel = parse(barrelFile, inputs[barrelFile]);
    requireRelativeSpecifiers([checker, barrel]);

    one(
        barrel.statements,
        (node) => ts.isExportDeclaration(node) && text(node) === 'export * from "../core.js";',
        'core namespace export',
    );

    const imported = one(
        checker.statements,
        (node) => ts.isImportDeclaration(node) && node.moduleSpecifier.text === './_namespaces/ts.js',
        'compiler namespace import',
    );
    for(const spelling of ['mapDefined', 'type IndexInfo', 'type Declaration']) {
        one(
            imported.importClause.namedBindings.elements,
            (node) => ts.isImportSpecifier(node) && text(node) === spelling,
            spelling + ' import',
        );
    }
    return input.slice(0, start) + after + input.slice(writer.end);
}

module.exports = { plan, requireRelativeSpecifiers };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    const tree = fs.realpathSync(process.argv[2]);
    function inputPath(file) {
        const target = fs.realpathSync(path.join(tree, file));
        const relative = path.relative(tree, target);
        assert(
            relative !== '..' && !relative.startsWith('..' + path.sep) && !path.isAbsolute(relative),
            file + ' outside the input root',
        );
        return target;
    }
    const inputs = Object.fromEntries(files.map((file) => [file, fs.readFileSync(inputPath(file), 'utf8')]));
    const output = plan(inputs);
    const target = inputPath(checkerFile);
    assert.equal(fs.readFileSync(target, 'utf8'), inputs[checkerFile], 'checker.ts changed during planning');
    if(output !== inputs[checkerFile]) fs.writeFileSync(target, output);
    console.log(JSON.stringify({ file: checkerFile, edits: output === inputs[checkerFile] ? 0 : 1 }));
}
