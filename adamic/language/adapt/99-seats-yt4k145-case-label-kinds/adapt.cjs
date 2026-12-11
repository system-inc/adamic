'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

if(ts.version !== '6.0.3') throw new Error('expected TypeScript 6.0.3');

const file = 'src/compiler/checker.ts';
const pins = [
    {
        id: 'C-param',
        kind: 170,
        before: 'node: TypeNode',
        after: 'node: TypeNode | import("./types.js").NullLiteral | ThisExpression | Identifier | QualifiedName | PropertyAccessExpression',
        afterKind: 170,
    },
    {
        id: 'C1',
        kind: 235,
        before: 'SyntaxKind.NullKeyword as TypeNodeSyntaxKind',
        after: 'SyntaxKind.NullKeyword',
        afterKind: 212,
    },
    {
        id: 'C2',
        kind: 235,
        before: 'SyntaxKind.ThisKeyword as TypeNodeSyntaxKind',
        after: 'SyntaxKind.ThisKeyword',
        afterKind: 212,
    },
    {
        id: 'C3',
        kind: 235,
        before: 'SyntaxKind.Identifier as TypeNodeSyntaxKind',
        after: 'SyntaxKind.Identifier',
        afterKind: 212,
    },
    {
        id: 'C4',
        kind: 235,
        before: 'SyntaxKind.QualifiedName as TypeNodeSyntaxKind',
        after: 'SyntaxKind.QualifiedName',
        afterKind: 212,
    },
    {
        id: 'C5',
        kind: 235,
        before: 'SyntaxKind.PropertyAccessExpression as TypeNodeSyntaxKind',
        after: 'SyntaxKind.PropertyAccessExpression',
        afterKind: 212,
    },
];

function find(root, predicate) {
    const found = [];
    function visit(node) {
        if(predicate(node)) found.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return found;
}

function one(nodes, label) {
    if(nodes.length !== 1) throw new Error(`${label}: expected one match, found ${nodes.length}`);
    return nodes[0];
}

function owner(source, name) {
    return one(
        find(source, (node) => ts.isFunctionDeclaration(node) && node.name?.text === name && node.body),
        name,
    );
}

function plan(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error(`${file}: input must parse`);
    const checker = owner(source, 'createTypeChecker');
    const worker = owner(checker, 'getTypeFromTypeNodeWorker');
    if(worker.parameters.length !== 1) throw new Error('C-param: expected one parameter');
    const kindSwitch = one(
        find(worker.body, (node) => ts.isSwitchStatement(node) && node.expression.getText(source) === 'node.kind'),
        'kind switch',
    );
    const edits = pins.map((pin) => {
        const candidates =
            pin.id === 'C-param'
                ? [...worker.parameters]
                : kindSwitch.caseBlock.clauses.filter(ts.isCaseClause).map((clause) => clause.expression);
        const matches = [];
        for(const node of candidates) {
            const start = node.getStart(source);
            const actual = node.getText(source);
            if(node.kind === pin.kind && actual === pin.before) {
                matches.push({ start, end: node.end, pin, adapted: false });
            }
            if(node.kind === pin.afterKind && actual === pin.after) {
                matches.push({ start, end: node.end, pin, adapted: true });
            }
        }
        return one(matches, pin.id);
    });
    if(edits.every((edit) => edit.adapted)) return text;
    if(edits.some((edit) => edit.adapted)) throw new Error('partly adapted input');
    let output = text;
    for(const { start, end, pin } of edits.sort((left, right) => right.start - left.start)) {
        output = output.slice(0, start) + pin.after + output.slice(end);
    }
    return output;
}

module.exports = { file, plan };

if(require.main === module) {
    if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');
    const input = path.join(process.argv[2], file);
    const text = fs.readFileSync(input, 'utf8');
    const output = plan(text);
    if(output === text) {
        console.log(JSON.stringify({ files: 0, edits: 0 }));
    }
    else {
        if(fs.readFileSync(input, 'utf8') !== text) throw new Error(`${file}: changed during planning`);
        fs.writeFileSync(input, output);
        console.log(JSON.stringify({ files: 1, edits: pins.length, javascriptChanging: false }));
    }
}
