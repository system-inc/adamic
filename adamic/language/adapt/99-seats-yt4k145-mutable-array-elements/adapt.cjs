'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

assert.equal(ts.version, '6.0.3', 'expected stock TypeScript 6.0.3');

const checker = 'src/compiler/checker.ts';
const utilities = 'src/compiler/transformers/utilities.ts';
const barrel = 'src/compiler/_namespaces/ts.ts';
const core = 'src/compiler/core.ts';
const paths = [checker, utilities];
const inputs = [...paths, barrel, core];
const propertyTest = 'isInitializedOrStaticProperty(m, requireInitializer, isStatic)';
const propertyLoop = `const properties: PropertyDeclaration[] = []; const members = node.members; for (let i = 0, len = members.length; i < len; i++) { const m = members[i]!; if (isPropertyDeclaration(m) && (!!m.initializer || !requireInitializer) && hasStaticModifier(m) === isStatic) properties.push(m); } return properties;`;

function parse(file, text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `invalid source: ${file}`);
    return source;
}

function namedFunctions(nodes, name) {
    return nodes.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name);
}

function checkFilterBinding(identifier, types, label) {
    const source = identifier.getSourceFile();
    const binding = types.getSymbolAtLocation(identifier);
    const declaration = binding?.declarations?.[0];
    const module = source.fileName.endsWith('/transformers/utilities.ts')
        ? '../_namespaces/ts.js'
        : './_namespaces/ts.js';
    assert(
        declaration &&
            ts.isImportSpecifier(declaration) &&
            (declaration.propertyName ?? declaration.name).text === 'filter' &&
            declaration.parent.parent.parent.moduleSpecifier.text === module,
        `${label}: filter binding drift`,
    );
    const target = types.getAliasedSymbol(binding);
    const declarations = target.declarations ?? [];
    assert(
        declarations.length &&
            declarations.every(
                (node) =>
                    node.getSourceFile().fileName === '/' + core &&
                    ts.isFunctionDeclaration(node) &&
                    node.name?.text === 'filter',
            ),
        `${label}: filter target drift`,
    );
    assert.equal(
        declarations.filter((node) => node.body).length,
        1,
        `${label}: expected exactly one filter implementation`,
    );
}

function checkFilter(node, target, list, parameter, body, label, types) {
    assert(node && ts.isAsExpression(node) && node.type.getText() === target, `${label}: cast type drift`);
    const call = node.expression;
    assert(
        ts.isCallExpression(call) &&
            ts.isIdentifier(call.expression) &&
            call.expression.text === 'filter' &&
            call.arguments.length === 2 &&
            call.arguments[0].getText() === list,
        `${label}: filter call drift`,
    );
    checkFilterBinding(call.expression, types, label);
    const arrow = call.arguments[1];
    assert(
        ts.isArrowFunction(arrow) &&
            arrow.parameters.length === 1 &&
            arrow.parameters[0].getText() === parameter &&
            !arrow.type &&
            !ts.isBlock(arrow.body),
        `${label}: callback shape drift`,
    );
    assert.equal(arrow.body.getText(), body, `${label}: callback body drift`);
    return arrow.body.getText();
}

function site(source, nodes, after, current = false) {
    const start = nodes[0].getStart(source);
    const end = nodes.at(-1).end;
    const lineStart = source.getPositionOfLineAndCharacter(source.getLineAndCharacterOfPosition(start).line, 0);
    const lineTail = source.text.slice(end).split(/\r?\n/, 1)[0];
    assert(
        !source.text.slice(lineStart, start).trim() &&
            !lineTail.trim() &&
            !/[\r\n]/.test(source.text.slice(start, end)),
        'statement line drift',
    );
    return { start, end, after, current };
}

function exportSites(source, types) {
    const checkers = namedFunctions(source.statements, 'createTypeChecker');
    assert.equal(checkers.length, 1, 'createTypeChecker: owner count drift');
    const owners = [];
    function visit(node) {
        if(ts.isFunctionDeclaration(node) && node.name?.text === 'mergeExportDeclarations') owners.push(node);
        ts.forEachChild(node, visit);
    }
    visit(checkers[0]);
    assert.equal(owners.length, 1, 'mergeExportDeclarations: owner count drift');
    const owner = owners[0];
    assert(
        owner.body && owner.parameters.length === 1 && owner.parameters[0].getText() === 'statements: Statement[]',
        'mergeExportDeclarations: signature drift',
    );
    const statements = owner.body.statements;
    return [
        ['exports', '!'],
        ['reexports', '!!'],
    ].map(([name, sense]) => {
        const found = statements.filter(
            (node) =>
                ts.isVariableStatement(node) &&
                node.declarationList.declarations.some((decl) => decl.name.getText() === name),
        );
        assert.equal(found.length, 1, `${name}: statement count drift`);
        const statement = found[0];
        const next = statements[statements.indexOf(statement) + 1];
        const body = `isExportDeclaration(d) && ${sense}d.moduleSpecifier && !!d.exportClause && isNamedExports(d.exportClause)`;
        const loop = (predicate) =>
            `const ${name}: ExportDeclaration[] = []; for (let i = 0, len = statements.length; i < len; i++) { const d = statements[i]!; if (${predicate}) ${name}.push(d); }`;
        const after = loop(body);
        if(next && source.text.slice(statement.getStart(source), next.end) === after) {
            return site(source, [statement, next], after, true);
        }
        const decl = statement.declarationList.declarations[0];
        assert(
            statement.declarationList.flags & ts.NodeFlags.Const &&
                statement.declarationList.declarations.length === 1 &&
                !decl.type &&
                decl.name.getText() === name,
            `${name}: declaration drift`,
        );
        const predicate = checkFilter(decl.initializer, 'ExportDeclaration[]', 'statements', 'd', body, name, types);
        return site(source, [statement], loop(predicate));
    });
}

function propertySite(source, types) {
    const owners = namedFunctions(source.statements, 'getProperties');
    assert.equal(owners.length, 3, 'getProperties: owner count drift');
    assert(!owners[0].body && !owners[1].body && owners[2].body, 'getProperties: overload shape drift');
    const helpers = namedFunctions(source.statements, 'isInitializedOrStaticProperty');
    assert(helpers.length === 1 && helpers[0].body, 'isInitializedOrStaticProperty: owner drift');
    assert.equal(helpers[0].body.statements.length, 1, 'property predicate statement count drift');
    const predicate = helpers[0].body.statements[0];
    assert(
        ts.isReturnStatement(predicate) &&
            predicate.expression?.getText().replace(/\s+/g, ' ') ===
                'isPropertyDeclaration(member) && (!!member.initializer || !requireInitializer) && hasStaticModifier(member) === isStatic',
        'property predicate body drift',
    );
    assert.deepEqual(
        helpers[0].parameters.map((parameter) => parameter.name.getText()),
        ['member', 'requireInitializer', 'isStatic'],
        'property predicate parameters drift',
    );
    const statements = owners[2].body.statements;
    const text = statements.length && source.text.slice(statements[0].getStart(source), statements.at(-1).end);
    if(statements.length === 4 && text === propertyLoop) {
        return site(source, statements, propertyLoop, true);
    }
    assert(statements.length === 1 && ts.isReturnStatement(statements[0]), 'getProperties: return statement drift');
    checkFilter(
        statements[0].expression,
        'PropertyDeclaration[]',
        'node.members',
        'm',
        propertyTest,
        'getProperties',
        types,
    );
    return site(source, statements, propertyLoop);
}

function plan(files) {
    const sources = Object.fromEntries(
        inputs.map((file) => {
            assert.equal(typeof files[file], 'string', `missing adapter input: ${file}`);
            return ['/' + file, parse('/' + file, files[file])];
        }),
    );
    const options = {
        noResolve: true,
        noLib: true,
        types: [],
        module: ts.ModuleKind.ESNext,
        moduleResolution: ts.ModuleResolutionKind.Bundler,
    };
    const host = ts.createCompilerHost(options);
    host.fileExists = (file) => Object.hasOwn(sources, file);
    host.directoryExists = (directory) =>
        directory === '/' || Object.keys(sources).some((file) => file.startsWith(directory + '/'));
    host.realpath = (file) => file;
    host.getSourceFile = (file) => sources[file];
    const types = ts.createProgram(Object.keys(sources), options, host).getTypeChecker();
    const edits = {
        [checker]: exportSites(sources['/' + checker], types),
        [utilities]: [propertySite(sources['/' + utilities], types)],
    };
    const unchanged = Object.values(edits)
        .flat()
        .filter((entry) => entry.current).length;
    assert(unchanged === 0 || unchanged === 3, 'partially adapted mutable array sites');
    if(unchanged) return { ...files };
    const result = { ...files };
    for(const file of paths) {
        for(const entry of edits[file].sort((a, b) => b.start - a.start)) {
            result[file] = result[file].slice(0, entry.start) + entry.after + result[file].slice(entry.end);
        }
    }
    return result;
}

function adapt(tree) {
    const files = Object.fromEntries(inputs.map((file) => [file, fs.readFileSync(path.join(tree, file), 'utf8')]));
    const result = plan(files);
    const changed = paths.filter((file) => files[file] !== result[file]);
    for(const file of changed) fs.writeFileSync(path.join(tree, file), result[file]);
    return { files: changed.length, edits: changed.length ? 3 : 0, javascriptChanging: true };
}

module.exports = { plan, paths };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(process.argv[2])));
}
