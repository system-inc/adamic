#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
if(ts.version !== '6.0.3') throw new Error(`expected stock TypeScript 6.0.3, got ${ts.version}`);

const relative = 'src/compiler/checker.ts';
const rows = [
    [
        'SourceFile/statements[40]=FunctionDeclaration:createTypeChecker/body=Block/statements[504]=FunctionDeclaration:formatUnionTypes/body=Block/statements[1]=VariableStatement',
        'let flags = 0 as TypeFlags;',
        'let flags: TypeFlags = 0 as number;',
    ],
    [
        'SourceFile/statements[40]=FunctionDeclaration:createTypeChecker/body=Block/statements[913]=FunctionDeclaration:createTupleTargetType/body=Block/statements[4]=VariableStatement',
        'let combinedFlags = 0 as ElementFlags;',
        'let combinedFlags: ElementFlags = 0 as number;',
    ],
    [
        'SourceFile/statements[40]=FunctionDeclaration:createTypeChecker/body=Block/statements[937]=FunctionDeclaration:getUnionTypeWorker/body=Block/statements[1]=VariableStatement',
        'const includes = addTypesToUnion(typeSet, 0 as TypeFlags, types);',
        'const includes = addTypesToUnion(typeSet, 0 as number, types);',
    ],
    [
        'SourceFile/statements[40]=FunctionDeclaration:createTypeChecker/body=Block/statements[950]=FunctionDeclaration:getIntersectionType/body=Block/statements[1]=VariableStatement',
        'const includes = addTypesToIntersection(typeMembershipMap, 0 as TypeFlags, types);',
        'const includes = addTypesToIntersection(typeMembershipMap, 0 as number, types);',
    ],
    [
        'SourceFile/statements[40]=FunctionDeclaration:createTypeChecker/body=Block/statements[1190]=FunctionDeclaration:getCombinedTypeFlags/body=Block/statements[0]=ReturnStatement',
        'return reduceLeft(types, (flags, t) => flags | (t.flags & TypeFlags.Union ? getCombinedTypeFlags((t as UnionType).types) : t.flags), 0 as TypeFlags);',
        'return reduceLeft(types, (flags: TypeFlags, t) => flags | (t.flags & TypeFlags.Union ? getCombinedTypeFlags((t as UnionType).types) : t.flags), 0 as number);',
    ],
    [
        'SourceFile/statements[40]=FunctionDeclaration:createTypeChecker/body=Block/statements[1301]=FunctionDeclaration:inferTypes/body=Block/statements[22]=FunctionDeclaration:inferToTemplateLiteralType/body=Block/statements[2]=IfStatement/thenStatement=Block/statements[0]=ForStatement/statement=Block/statements[2]=IfStatement/thenStatement=Block/statements[2]=IfStatement/thenStatement=Block/statements[1]=VariableStatement',
        'let allTypeFlags: TypeFlags = reduceLeft(constraintTypes, (flags, t) => flags | t.flags, 0 as TypeFlags);',
        'let allTypeFlags: TypeFlags = reduceLeft(constraintTypes, (flags: TypeFlags, t) => flags | t.flags, 0 as number);',
    ],
    [
        'SourceFile/statements[40]=FunctionDeclaration:createTypeChecker/body=Block/statements[2252]=FunctionDeclaration:checkExternalEmitHelpers/body=Block/statements[0]=IfStatement/thenStatement=Block/statements[1]=IfStatement/thenStatement=Block/statements[1]=IfStatement/thenStatement=Block/statements[1]=ExpressionStatement',
        'links.requestedExternalEmitHelpers ??= 0 as ExternalEmitHelpers;',
        'links.requestedExternalEmitHelpers ??= 0 as number;',
    ],
];

function declaration(statement, name, flag) {
    if(!ts.isVariableStatement(statement) || !(statement.declarationList.flags & flag)) return;
    const declarations = statement.declarationList.declarations;
    if(declarations.length !== 1 || declarations[0].name.getText() !== name) return;
    return declarations[0];
}

function call(expression, name) {
    return (
        expression &&
        ts.isCallExpression(expression) &&
        ts.isIdentifier(expression.expression) &&
        expression.expression.text === name &&
        expression.arguments.length === 3
    );
}

function shape(index, statement) {
    if(index < 2) {
        const binding = declaration(statement, index === 0 ? 'flags' : 'combinedFlags', ts.NodeFlags.Let);
        if(binding) return { assertion: binding.initializer, binding };
    }
    else if(index < 4) {
        const expression = declaration(statement, 'includes', ts.NodeFlags.Const)?.initializer;
        if(call(expression, index === 2 ? 'addTypesToUnion' : 'addTypesToIntersection')) {
            return { assertion: expression.arguments[1] };
        }
    }
    else if(index < 6) {
        const expression =
            index === 4
                ? ts.isReturnStatement(statement)
                    ? statement.expression
                    : undefined
                : declaration(statement, 'allTypeFlags', ts.NodeFlags.Let)?.initializer;
        if(call(expression, 'reduceLeft') && !expression.typeArguments) {
            const callback = expression.arguments[1];
            if(!ts.isArrowFunction(callback) || callback.parameters.length !== 2) return;
            const parameter = callback.parameters[0];
            if(!ts.isIdentifier(parameter.name) || parameter.name.text !== 'flags') return;
            return { assertion: expression.arguments[2], parameter };
        }
    }
    else if(ts.isExpressionStatement(statement)) {
        const expression = statement.expression;
        if(
            ts.isBinaryExpression(expression) &&
            expression.operatorToken.kind === ts.SyntaxKind.QuestionQuestionEqualsToken &&
            ts.isPropertyAccessExpression(expression.left) &&
            expression.left.getText() === 'links.requestedExternalEmitHelpers'
        ) {
            return { assertion: expression.right };
        }
    }
}

function nodeTag(node, source) {
    const kind = ts.isVariableStatement(node) ? 'VariableStatement' : ts.SyntaxKind[node.kind];
    return node.name ? kind + ':' + node.name.getText(source) : kind;
}

function childNodes(parent, edge) {
    const match = /^(\w+)(?:\[(\d+)\])?$/.exec(edge);
    const [, role, index] = match;
    const property = parent[role];
    const children = [];
    ts.forEachChild(
        parent,
        (child) => {
            if(index === undefined && child === property) children.push(child);
        },
        (list) => {
            if(index !== undefined && list === property && list[index]) children.push(list[index]);
        },
    );
    return children;
}

function resolveAnchor(source, index) {
    const [root, ...steps] = rows[index][0].split('/');
    let node = source;
    if(nodeTag(node, source) !== root) throw new Error(`row ${index + 1}: missing anchor at ${root}`);
    for(const step of steps) {
        const [edge, tag] = step.split('=');
        const candidates = childNodes(node, edge).filter((child) => nodeTag(child, source) === tag);
        if(candidates.length !== 1) {
            const problem = candidates.length ? 'ambiguous' : 'missing';
            throw new Error(`row ${index + 1}: ${problem} anchor at ${step} (found ${candidates.length})`);
        }
        [node] = candidates;
    }
    return node;
}

function plan(text) {
    const source = ts.createSourceFile(relative, text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error('checker.ts failed to parse');
    const anchors = rows.map((_, index) => resolveAnchor(source, index));
    const sites = anchors.map((statement, index) => {
        const [, before, after] = rows[index];
        const spelling = statement.getText(source);
        if(spelling === before) return { ...shape(index, statement), adapted: false };
        if(spelling === after) return { adapted: true };
        throw new Error(`row ${index + 1}: unexpected statement spelling: ${spelling}`);
    });
    if(sites.every((site) => site.adapted)) return text;
    if(sites.some((site) => site.adapted)) throw new Error('mixed original and adapted statements');

    const edits = [];
    for(const { assertion, binding, parameter } of sites) {
        edits.push([assertion.type.getStart(source), assertion.type.end, 'number']);
        if(binding) edits.push([binding.name.end, binding.name.end, ': ' + assertion.type.getText(source)]);
        if(parameter) edits.push([parameter.name.end, parameter.name.end, ': TypeFlags']);
    }
    for(const [start, end, replacement] of edits.sort(([a], [b]) => b - a)) {
        text = text.slice(0, start) + replacement + text.slice(end);
    }
    return text;
}

if(require.main === module) {
    if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');
    const file = path.join(process.argv[2], relative);
    const before = fs.readFileSync(file, 'utf8');
    const after = plan(before);
    if(before !== after) fs.writeFileSync(file, after);
}
module.exports = { plan, relative, resolveAnchor };
