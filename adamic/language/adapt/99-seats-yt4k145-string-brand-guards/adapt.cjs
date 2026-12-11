'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
if(ts.version !== '6.0.3') throw new Error(`expected TypeScript 6.0.3, got ${ts.version}`);

const file = 'src/compiler/checker.ts';
const alias =
    'const alias = localName === propertyAccessRequire.parent.right.escapedText ? undefined : propertyAccessRequire.parent.right;';
const before = '((alias?.escapedText as string | undefined)?.length ?? 0)';
const after = '((value: __String | undefined) => typeof value === "string" ? value.length : 0)(alias?.escapedText)';
const comment = ' // `export { alias };`';

function plan(text) {
    // The edit keeps the file's own line ending, so a file holding both is refused.
    if(text.includes('\r\n') && /(?<!\r)\n/.test(text)) throw new Error(`${file}: mixed line endings`);
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    const matches = [];
    function walk(node, owner) {
        if(ts.isFunctionLike(node)) {
            owner = ts.isFunctionDeclaration(node) ? node.name?.text : undefined;
        }
        if(
            owner === 'serializeSymbolWorker' &&
            ts.isExpressionStatement(node) &&
            ts.isBinaryExpression(node.expression) &&
            node.expression.left.getText(source) === 'context.approximateLength' &&
            ts.isBlock(node.parent)
        ) {
            const previous = node.parent.statements[node.parent.statements.indexOf(node) - 1];
            if(
                previous &&
                ts.isVariableStatement(previous) &&
                previous.declarationList.declarations.some(
                    (declaration) => ts.isIdentifier(declaration.name) && declaration.name.text === 'alias',
                )
            ) {
                matches.push({ node, previous });
            }
        }
        ts.forEachChild(node, (child) => walk(child, owner));
    }
    walk(source);
    if(matches.length !== 1) {
        throw new Error(`expected one alias length statement in serializeSymbolWorker, found ${matches.length}`);
    }
    const { node, previous } = matches[0];
    if(previous.getText(source) !== alias) throw new Error('unexpected alias declaration');
    const lineEnd = text.indexOf('\n', node.end);
    const trailing = text.slice(node.end, lineEnd === -1 ? text.length : lineEnd).replace(/\r$/, '');
    if(trailing !== comment) throw new Error('unexpected alias length comment');
    const prefix = 'context.approximateLength += 12 + ';
    if(node.getText(source) === prefix + after + ';') return text;
    if(node.getText(source) !== prefix + before + ';') {
        throw new Error('unexpected alias length statement');
    }
    const operand = node.expression.right.right;
    return text.slice(0, operand.getStart(source)) + after + text.slice(operand.end);
}

function adapt(tree) {
    const input = path.join(tree, file);
    const text = fs.readFileSync(input, 'utf8');
    const next = plan(text);
    if(next !== text) fs.writeFileSync(input, next);
    return { file, edits: next === text ? 0 : 1, javascriptChanging: true };
}

if(require.main === module) {
    if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');
    console.log(JSON.stringify(adapt(process.argv[2])));
}
module.exports = { file, plan, adapt };
