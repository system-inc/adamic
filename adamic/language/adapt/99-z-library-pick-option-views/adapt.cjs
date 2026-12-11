'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

const edits = [
    {
        file: 'watchPublic.ts',
        owner: 'createWatchProgram',
        callee: 'createWatchFactory',
        call: 'createWatchFactory(host, compilerOptions)',
        index: 1,
        binding: 'compilerOptions',
        fields: ['extendedDiagnostics', 'diagnostics'],
    },
    {
        file: 'tsbuildPublic.ts',
        owner: 'createSolutionBuilderState',
        callee: 'createWatchFactory',
        call: 'createWatchFactory<ResolvedConfigFileName>(hostWithWatch, options)',
        index: 1,
        binding: 'options',
        fields: ['extendedDiagnostics', 'diagnostics'],
    },
    {
        file: 'emitter.ts',
        owner: 'emitJsFileOrBundle',
        callee: 'printSourceFileOrBundle',
        call: 'printSourceFileOrBundle(jsFilePath, sourceMapFilePath, transform, printer, compilerOptions)',
        index: 4,
        binding: 'compilerOptions',
        fields: ['sourceMap', 'inlineSourceMap', 'sourceRoot', 'mapRoot', 'extendedDiagnostics'],
    },
    { file: 'watch.ts', owner: 'createWatchFactory', parameter: 'options', property: 'extendedDiagnostics' },
    { file: 'watch.ts', owner: 'createWatchFactory', parameter: 'options', property: 'diagnostics' },
    { file: 'emitter.ts', owner: 'SourceMapOptions', property: 'inlineSourceMap' },
];

function one(items, label) {
    assert.equal(items.length, 1, label + ': expected exactly one match');
    return items[0];
}

function find(source, predicate) {
    const matches = [];
    function visit(node) {
        if(predicate(node)) matches.push(node);
        ts.forEachChild(node, visit);
    }
    visit(source);
    return matches;
}

function owningFunction(node) {
    for(let parent = node.parent; parent; parent = parent.parent) {
        if(ts.isFunctionLike(parent)) return parent;
    }
}

function locate(source, edit, label) {
    if(edit.call) {
        const call = one(
            find(
                source,
                (node) =>
                    ts.isCallExpression(node) &&
                    node.expression.getText(source) === edit.callee &&
                    owningFunction(node)?.name?.getText(source) === edit.owner,
            ),
            label,
        );
        const before = edit.binding;
        const after = '{ ' + edit.fields.map((field) => field + ': ' + before + '.' + field).join(', ') + ' }';
        const arg = call.arguments[edit.index];
        assert.ok(arg, label + ': missing argument');
        const start = call.getStart(source);
        const expectedAfter = edit.call.slice(0, edit.call.lastIndexOf(before)) + after + ')';
        assert.ok(
            call.getText(source) === edit.call || call.getText(source) === expectedAfter,
            label + ': call text drift',
        );
        assert.ok(arg.getStart(source) > start);
        return { node: arg, before, after };
    }
    let members;
    if(edit.parameter) {
        const owner = one(
            find(source, (node) => ts.isFunctionDeclaration(node) && node.name?.text === edit.owner && node.body),
            label,
        );
        const parameter = one(
            owner.parameters.filter((node) => node.name.getText(source) === edit.parameter),
            label,
        );
        assert.ok(parameter.type && ts.isTypeLiteralNode(parameter.type), label + ': expected parameter type literal');
        members = parameter.type.members;
    }
    else {
        const owner = one(
            find(source, (node) => ts.isInterfaceDeclaration(node) && node.name.text === edit.owner),
            label,
        );
        members = owner.members;
    }
    const node = one(
        members.filter((node) => ts.isPropertySignature(node) && node.name.getText(source) === edit.property),
        label,
    );
    return { node, before: edit.property + '?: boolean;', after: edit.property + '?: boolean | undefined;' };
}

function adapt(tree) {
    assert.equal(ts.version, '6.0.3');
    const files = new Map();
    const rows = [];
    for(const edit of edits) {
        const name = path.join(tree, 'src/compiler', edit.file);
        if(!files.has(name)) {
            const text = fs.readFileSync(name, 'utf8');
            const source = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true);
            assert.equal(source.parseDiagnostics.length, 0, name + ': parse diagnostics');
            files.set(name, { text, source, replacements: [] });
        }
        const { text, source, replacements } = files.get(name);
        const label = edit.file + ':' + edit.owner + ':' + (edit.callee || edit.property);
        const { node, before, after } = locate(source, edit, label);
        const start = node.getStart(source);
        const current = text.slice(start, node.end);
        assert.ok(current === before || current === after, label + ': text drift');
        const changed = current === before;
        if(changed) replacements.push({ start, end: node.end, after });
        rows.push({ site: label, edited: changed });
    }
    for(const [name, file] of files) {
        assert.equal(fs.readFileSync(name, 'utf8'), file.text, name + ': changed while planning');
    }
    for(const [name, { text, replacements }] of files) {
        if(!replacements.length) continue;
        let output = text;
        for(const { start, end, after } of replacements.sort((a, b) => b.start - a.start)) {
            output = output.slice(0, start) + after + output.slice(end);
        }
        fs.writeFileSync(name, output);
    }
    return rows;
}

module.exports = { adapt };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2])), null, 2));
}
