'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

const relative = 'src/compiler/resolutionCache.ts';
const field = 'directoryWatchesOfFailedLookups';
const watch = 'DirectoryWatchesOfFailedLookup';

function one(nodes, message) {
    assert.equal(nodes.length, 1, message);
    return nodes[0];
}

const screenedNames = new Set(['Map', 'Path', watch]);
const bindingKinds = new Set([
    ts.SyntaxKind.VariableDeclaration,
    ts.SyntaxKind.BindingElement,
    ts.SyntaxKind.Parameter,
    ts.SyntaxKind.TypeParameter,
    ts.SyntaxKind.FunctionDeclaration,
    ts.SyntaxKind.FunctionExpression,
    ts.SyntaxKind.ClassDeclaration,
    ts.SyntaxKind.ClassExpression,
    ts.SyntaxKind.InterfaceDeclaration,
    ts.SyntaxKind.TypeAliasDeclaration,
    ts.SyntaxKind.EnumDeclaration,
    ts.SyntaxKind.ModuleDeclaration,
    ts.SyntaxKind.ImportEqualsDeclaration,
]);

function screenNames(source) {
    const watchInterface = one(
        source.statements.filter(
            (node) =>
                ts.isInterfaceDeclaration(node) &&
                node.name.text === watch &&
                node.modifiers?.some((modifier) => modifier.kind === ts.SyntaxKind.ExportKeyword),
        ),
        'expected exactly one top-level exported DirectoryWatchesOfFailedLookup interface',
    );

    function visit(node) {
        // Ordinary imports bind via ImportClause, ImportSpecifier or NamespaceImport.
        if(
            bindingKinds.has(node.kind) &&
            node.name &&
            ts.isIdentifier(node.name) &&
            screenedNames.has(node.name.text)
        ) {
            assert(node === watchInterface, 'unexpected declaration of ' + node.name.text);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
}

function plan(text) {
    assert.equal(ts.version, '6.0.3', 'requires stock TypeScript 6.0.3');
    const source = ts.createSourceFile(relative, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'cannot parse resolutionCache.ts');
    screenNames(source);

    const cache = one(
        source.statements.filter((node) => ts.isInterfaceDeclaration(node) && node.name.text === 'ResolutionCache'),
        'expected exactly one top-level ResolutionCache interface',
    );
    const member = one(
        cache.members.filter((node) => node.name?.getText(source) === field),
        'expected exactly one directoryWatchesOfFailedLookups member',
    );
    assert(
        ts.isPropertySignature(member) && !member.questionToken && !member.modifiers?.length,
        'directoryWatchesOfFailedLookups member must be required and unmodified',
    );
    const type = member.type;
    assert(
        type &&
            ts.isTypeReferenceNode(type) &&
            type.typeName.getText(source) === 'Map' &&
            type.typeArguments?.length === 2 &&
            type.typeArguments[1].getText(source) === watch,
        'directoryWatchesOfFailedLookups member must be Map<string or Path, DirectoryWatchesOfFailedLookup>',
    );
    const key = type.typeArguments[0];
    const keyText = key.getText(source);
    assert(keyText === 'string' || keyText === 'Path', 'unreviewed member key');

    const create = one(
        source.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createResolutionCache',
        ),
        'expected exactly one top-level createResolutionCache function',
    );
    assert(create.body, 'expected createResolutionCache body');
    const variables = create.body.statements
        .filter(ts.isVariableStatement)
        .flatMap((node) => [...node.declarationList.declarations]);
    const local = one(
        variables.filter((node) => node.name.getText(source) === field),
        'expected exactly one directoryWatchesOfFailedLookups local',
    );
    assert(!local.type, 'directoryWatchesOfFailedLookups local must infer its Map type');
    const value = local.initializer;
    assert(
        local.parent.flags & ts.NodeFlags.Const &&
            value &&
            ts.isNewExpression(value) &&
            value.expression.getText(source) === 'Map' &&
            value.typeArguments?.length === 2 &&
            value.typeArguments[1].getText(source) === watch &&
            value.arguments?.length === 0,
        'directoryWatchesOfFailedLookups local must be a const initialized by new Map',
    );
    assert.equal(value.typeArguments[0].getText(source), 'Path', 'local Map key must be Path');

    const returned = one(
        create.body.statements.filter(ts.isReturnStatement),
        'expected exactly one direct return from createResolutionCache',
    ).expression;
    assert(returned && ts.isObjectLiteralExpression(returned), 'expected a returned object literal');
    const store = one(
        returned.properties.filter((node) => node.name?.getText(source) === field),
        'expected exactly one returned directoryWatchesOfFailedLookups shorthand',
    );
    assert(
        ts.isShorthandPropertyAssignment(store) && !store.objectAssignmentInitializer,
        'returned directoryWatchesOfFailedLookups must be a shorthand',
    );

    if(keyText === 'Path') return text;
    return text.slice(0, key.getStart(source)) + 'Path' + text.slice(key.end);
}

function adapt(tree) {
    const file = path.join(tree, relative);
    const text = fs.readFileSync(file, 'utf8');
    const output = plan(text);
    if(output === text) return { files: 0, edits: 0 };
    assert.equal(fs.readFileSync(file, 'utf8'), text, 'source changed during adaptation');
    fs.writeFileSync(file, output);
    return { files: 1, edits: 1 };
}

module.exports = { plan, relative };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
