'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const checker = 'src/compiler/checker.ts';
const utilities = 'src/compiler/utilities.ts';
const files = [checker, utilities];
const originalCall = 'const lateSymbols = createSymbolTable() as Map<__String, TransientSymbol>;';
const typedCall = 'const lateSymbols = createSymbolTable<TransientSymbol>();';
const signature = 'export function createSymbolTable(symbols?: readonly Symbol[]): SymbolTable';
const generic =
    'export function createSymbolTable<S extends Symbol = Symbol>(symbols?: readonly NoInfer<S>[]): Map<__String, S>';
const originalMap = 'new Map<__String, Symbol>()';
const typedMap = 'new Map<__String, S>()';
const originalProducer = [
    signature + ' {',
    '    const result = ' + originalMap + ';',
    '    if (symbols) {',
    '        for (const symbol of symbols) {',
    '            result.set(symbol.escapedName, symbol);',
    '        }',
    '    }',
    '    return result;',
    '}',
].join('\n');
const typedProducer = originalProducer.replace(signature, generic).replace(originalMap, typedMap);

function parse(file, input) {
    const source = ts.createSourceFile(file, input, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${file}: parse diagnostics`);
    return source;
}

function find(root, predicate, descend = () => true) {
    const found = [];
    function visit(node) {
        if(predicate(node)) found.push(node);
        if(descend(node)) ts.forEachChild(node, visit);
    }
    visit(root);
    return found;
}

function one(found, label) {
    assert.equal(found.length, 1, `${label}: expected one node`);
    return found[0];
}

function namedFunction(node, name) {
    return ts.isFunctionDeclaration(node) && node.name?.text === name && node.body;
}

function replaceNode(source, node, replacement) {
    return source.text.slice(0, node.getStart(source)) + replacement + source.text.slice(node.end);
}

function planProducer(source) {
    const producer = one(
        source.statements.filter((node) => namedFunction(node, 'createSymbolTable')),
        'createSymbolTable',
    );
    assert(
        ts.getJSDocTags(producer).some((tag) => tag.tagName.text === 'internal'),
        'createSymbolTable: expected @internal',
    );
    const text = producer.getText(source);
    const canonical = text.replace(/\r\n/g, '\n');
    assert.notEqual(canonical, typedProducer, 'createSymbolTable: already adapted');
    const returns = find(producer.body, ts.isReturnStatement, (node) => !ts.isFunctionLike(node));
    assert(
        returns.length === 1 && returns[0].getText(source) === 'return result;',
        'createSymbolTable: return paths drift',
    );
    assert.equal(canonical, originalProducer, 'createSymbolTable: producer snapshot drift');
    return replaceNode(source, producer, text.replace(signature, generic).replace(originalMap, typedMap));
}

function planCall(source) {
    const owner = one(
        source.statements.filter((node) => namedFunction(node, 'createTypeChecker')),
        'createTypeChecker',
    );
    const worker = one(
        owner.body.statements.filter((node) => namedFunction(node, 'getResolvedMembersOrExportsOfSymbol')),
        'getResolvedMembersOrExportsOfSymbol',
    );
    const site = one(
        find(
            worker.body,
            (node) => ts.isVariableDeclaration(node) && node.name.getText(source) === 'lateSymbols',
            (node) => !ts.isFunctionLike(node),
        ),
        'lateSymbols',
    );
    const statement = site.parent.parent;
    assert(ts.isVariableStatement(statement), 'lateSymbols: expected variable statement');
    const actual = statement.getText(source);
    assert.notEqual(actual, typedCall, 'lateSymbols: already adapted');
    assert(actual === originalCall, 'lateSymbols: statement drift');
    const combine = one(
        find(
            worker.body,
            (node) => ts.isVariableDeclaration(node) && node.name.getText(source) === 'resolved',
            (node) => !ts.isFunctionLike(node),
        ),
        'resolved',
    );
    assert.equal(
        combine.parent.parent.getText(source),
        'let resolved = combineSymbolTables(earlySymbols, lateSymbols);',
        'lateSymbols: family 2 call drift',
    );
    return replaceNode(source, statement, typedCall);
}

function plan(inputs) {
    assert.equal(ts.version, '6.0.3');
    const output = {
        [checker]: planCall(parse(checker, inputs[checker])),
        [utilities]: planProducer(parse(utilities, inputs[utilities])),
    };
    for(const file of files) parse(file, output[file]);
    return output;
}

function adapt(tree) {
    const locations = files.map((file) => [file, path.join(tree, file)]);
    const inputs = Object.fromEntries(locations.map(([file, location]) => [file, fs.readFileSync(location, 'utf8')]));
    const outputs = plan(inputs);
    for(const [file, location] of locations) {
        assert.equal(fs.readFileSync(location, 'utf8'), inputs[file], `${file}: changed during planning`);
    }
    for(const [file, location] of locations) {
        if(outputs[file] !== inputs[file]) fs.writeFileSync(location, outputs[file]);
    }
    return { files: 2, sites: 1, edits: 3 };
}

module.exports = { adapt, plan };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
