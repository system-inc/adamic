'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

if(ts.version !== '6.0.3') throw new Error(`expected TypeScript 6.0.3, got ${ts.version}`);
const file = 'src/compiler/checker.ts';
const head = 'Unhandled class member kind! ';

function find(root, predicate) {
    const nodes = [];
    function visit(node) {
        if(predicate(node)) nodes.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return nodes;
}

function one(nodes, label) {
    if(nodes.length !== 1) throw new Error(`expected one ${label}, found ${nodes.length}`);
    return nodes[0];
}

function declaration(node, name) {
    return ts.isFunctionDeclaration(node) && node.name?.text === name;
}

function property(node, receiver, key) {
    return (
        ts.isPropertyAccessExpression(node) &&
        !node.questionDotToken &&
        ts.isIdentifier(node.expression) &&
        node.expression.text === receiver &&
        node.name.text === key
    );
}

function locate(source) {
    const checker = one(
        source.statements.filter((node) => declaration(node, 'createTypeChecker')),
        'top-level createTypeChecker',
    );
    const builder = one(
        find(checker, (node) => declaration(node, 'createNodeBuilder')),
        'createNodeBuilder',
    );
    const table = one(
        find(builder, (node) => declaration(node, 'symbolTableToDeclarationStatements')),
        'symbolTableToDeclarationStatements',
    );
    const declarations = find(table, (node) => declaration(node, 'makeSerializePropertySymbol'));
    if(declarations.length !== 3)
        throw new Error(`expected three makeSerializePropertySymbol declarations, found ${declarations.length}`);
    const implementation = one(
        declarations.filter((node) => node.body),
        'makeSerializePropertySymbol implementation',
    );
    const serializer = one(
        find(implementation, (node) => ts.isFunctionExpression(node) && node.name?.text === 'serializePropertySymbol'),
        'serializePropertySymbol',
    );
    if(
        serializer.parameters.map((node) => node.getText(source)).join(', ') !==
        'p: Symbol, isStatic: boolean, baseType: Type | undefined'
    ) {
        throw new Error('unexpected serializePropertySymbol parameters');
    }
    const statement = one(
        serializer.body.statements.filter(
            (node) =>
                ts.isReturnStatement(node) &&
                node.expression &&
                ts.isCallExpression(node.expression) &&
                property(node.expression.expression, 'Debug', 'fail'),
        ),
        'serializePropertySymbol Debug.fail return',
    );
    const call = statement.expression;
    if(call.arguments.length !== 1 || !ts.isTemplateExpression(call.arguments[0])) {
        throw new Error('expected one Debug.fail template argument');
    }
    const template = call.arguments[0];
    if(template.head.text !== head) throw new Error('unexpected Debug.fail template head');
    if(template.templateSpans.length !== 1 || template.templateSpans[0].literal.text !== '') {
        throw new Error('expected one Debug.fail substitution and an empty template tail');
    }
    return { statement, expression: template.templateSpans[0].expression };
}

function rewrite(text) {
    // The edit stays inside one line, so a uniform file keeps its own ending; a file holding both is refused.
    if(text.includes('\r\n') && /(?<!\r)\n/.test(text)) throw new Error(`${file}: mixed line endings`);
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error(`cannot parse ${file}`);
    const { statement, expression } = locate(source);
    const { line, character } = source.getLineAndCharacterOfPosition(expression.getStart(source));
    const where = `${file}:${line + 1}:${character + 1}`;
    if(property(expression, 'p', 'flags') && expression.getText(source) === 'p.flags') {
        if(statement.getText(source) !== 'return Debug.fail(`Unhandled class member kind! ${p.flags}`);') {
            throw new Error('unexpected adapted Debug.fail statement');
        }
        return { text, where };
    }
    if(
        !ts.isBinaryExpression(expression) ||
        expression.operatorToken.kind !== ts.SyntaxKind.BarBarToken ||
        !property(expression.right, 'p', 'flags')
    ) {
        throw new Error('expected p.flags fallback');
    }
    const read = expression.left;
    const cast =
        ts.isPropertyAccessExpression(read) &&
        !read.questionDotToken &&
        read.name.text === '__debugFlags' &&
        ts.isParenthesizedExpression(read.expression) &&
        read.expression.expression;
    if(
        !cast ||
        !ts.isAsExpression(cast) ||
        !ts.isIdentifier(cast.expression) ||
        cast.expression.text !== 'p' ||
        cast.type.kind !== ts.SyntaxKind.AnyKeyword
    ) {
        throw new Error('expected p as any debug operand');
    }
    // Pin spelling and punctuation as well as the expression's node kinds.
    const expected = 'return Debug.fail(`' + templateHead(statement) + '${(p as any).__debugFlags || p.flags}`);';
    if(statement.getText(source) !== expected) throw new Error('unexpected Debug.fail statement text');
    const rewritten = text.slice(0, expression.getStart(source)) + 'p.flags' + text.slice(expression.end);
    return { text: rewritten, where };
}

function templateHead(statement) {
    return statement.expression.arguments[0].head.getText().slice(1, -2);
}

function plan(text) {
    return rewrite(text).text;
}

module.exports = { file, plan };
if(require.main === module) {
    if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs TREE');
    const name = path.join(path.resolve(process.argv[2]), file);
    const before = fs.readFileSync(name, 'utf8');
    const result = rewrite(before);
    const edited = result.text !== before;
    if(edited) {
        if(fs.readFileSync(name, 'utf8') !== before) throw new Error(`source changed while planning: ${file}`);
        fs.writeFileSync(name, result.text);
    }
    console.log(
        JSON.stringify({
            slot: 'serializePropertySymbol Debug.fail',
            status: edited ? 'edited' : 'already adapted',
            where: result.where,
            public: false,
            reason: 'local to createTypeChecker',
        }),
    );
}
