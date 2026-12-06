'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

if(ts.version !== '6.0.3') throw new Error('expected TypeScript 6.0.3');

const file = 'src/compiler/parser.ts';
const scannerFile = 'src/compiler/scanner.ts';
const scannerPins = {
    getTokenFullStart: 'getTokenFullStart: () => fullStartPos',
    hasPrecedingLineBreak: 'hasPrecedingLineBreak: () => (tokenFlags & TokenFlags.PrecedingLineBreak) !== 0',
};
const pins = [
    {
        id: 'P1-function',
        kind: 263,
        before: 'function parsePrefixUnaryExpression() {\r\n        const pos = getNodePos();\r\n        return finishNode(factory.createPrefixUnaryExpression(token() as PrefixUnaryOperator, nextTokenAnd(parseSimpleUnaryExpression)), pos);\r\n    }',
        after: 'function parsePrefixUnaryExpression(operator: PrefixUnaryOperator) {\r\n        const pos = getNodePos();\r\n        return finishNode(factory.createPrefixUnaryExpression(operator, nextTokenAnd(parseSimpleUnaryExpression)), pos);\r\n    }',
        afterKind: 263,
        owner: 'parsePrefixUnaryExpression',
    },
    {
        id: 'P1-switch',
        kind: 256,
        before: 'switch (token()) {\r\n            case SyntaxKind.PlusToken:\r\n            case SyntaxKind.MinusToken:\r\n            case SyntaxKind.TildeToken:\r\n            case SyntaxKind.ExclamationToken:\r\n                return parsePrefixUnaryExpression();\r\n            case SyntaxKind.DeleteKeyword:\r\n                return parseDeleteExpression();\r\n            case SyntaxKind.TypeOfKeyword:\r\n                return parseTypeOfExpression();\r\n            case SyntaxKind.VoidKeyword:\r\n                return parseVoidExpression();\r\n            case SyntaxKind.LessThanToken:\r\n                // Just like in parseUpdateExpression, we need to avoid parsing type assertions when\r\n                // in JSX and we see an expression like "+ <foo> bar".\r\n                if (languageVariant === LanguageVariant.JSX) {\r\n                    return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true, /*topInvalidNodePosition*/ undefined, /*openingTag*/ undefined, /*mustBeUnary*/ true);\r\n                }\r\n                // This is modified UnaryExpression grammar in TypeScript\r\n                //  UnaryExpression (modified):\r\n                //      < type > UnaryExpression\r\n                return parseTypeAssertion();\r\n            case SyntaxKind.AwaitKeyword:\r\n                if (isAwaitExpression()) {\r\n                    return parseAwaitExpression();\r\n                }\r\n                // falls through\r\n            default:\r\n                return parseUpdateExpression();\r\n        }',
        after: 'const unaryKind = token();\r\n        switch (unaryKind) {\r\n            case SyntaxKind.PlusToken:\r\n            case SyntaxKind.MinusToken:\r\n            case SyntaxKind.TildeToken:\r\n            case SyntaxKind.ExclamationToken:\r\n                return parsePrefixUnaryExpression(unaryKind);\r\n            case SyntaxKind.DeleteKeyword:\r\n                return parseDeleteExpression();\r\n            case SyntaxKind.TypeOfKeyword:\r\n                return parseTypeOfExpression();\r\n            case SyntaxKind.VoidKeyword:\r\n                return parseVoidExpression();\r\n            case SyntaxKind.LessThanToken:\r\n                // Just like in parseUpdateExpression, we need to avoid parsing type assertions when\r\n                // in JSX and we see an expression like "+ <foo> bar".\r\n                if (languageVariant === LanguageVariant.JSX) {\r\n                    return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true, /*topInvalidNodePosition*/ undefined, /*openingTag*/ undefined, /*mustBeUnary*/ true);\r\n                }\r\n                // This is modified UnaryExpression grammar in TypeScript\r\n                //  UnaryExpression (modified):\r\n                //      < type > UnaryExpression\r\n                return parseTypeAssertion();\r\n            case SyntaxKind.AwaitKeyword:\r\n                if (isAwaitExpression()) {\r\n                    return parseAwaitExpression();\r\n                }\r\n                // falls through\r\n            default:\r\n                return parseUpdateExpression();\r\n        }',
        afterKind: 244,
        followKind: 256,
        owner: 'parseSimpleUnaryExpression',
    },
    {
        id: 'P1-json',
        kind: 297,
        before: 'case SyntaxKind.MinusToken:\r\n                        if (lookAhead(() => nextToken() === SyntaxKind.NumericLiteral && nextToken() !== SyntaxKind.ColonToken)) {\r\n                            expression = parsePrefixUnaryExpression() as JsonMinusNumericLiteral;\r\n                        }\r\n                        else {\r\n                            expression = parseObjectLiteralExpression();\r\n                        }\r\n                        break;',
        after: 'case SyntaxKind.MinusToken:\r\n                        if (lookAhead(() => nextToken() === SyntaxKind.NumericLiteral && nextToken() !== SyntaxKind.ColonToken)) {\r\n                            expression = parsePrefixUnaryExpression(SyntaxKind.MinusToken) as JsonMinusNumericLiteral;\r\n                        }\r\n                        else {\r\n                            expression = parseObjectLiteralExpression();\r\n                        }\r\n                        break;',
        afterKind: 297,
        owner: 'parseJsonText',
    },
    {
        id: 'P2',
        kind: 246,
        before: 'if (token() === SyntaxKind.PlusPlusToken || token() === SyntaxKind.MinusMinusToken) {\r\n            const pos = getNodePos();\r\n            return finishNode(factory.createPrefixUnaryExpression(token() as PrefixUnaryOperator, nextTokenAnd(parseLeftHandSideExpressionOrHigher)), pos);\r\n        }\r\n        else if (languageVariant === LanguageVariant.JSX && token() === SyntaxKind.LessThanToken && lookAhead(nextTokenIsIdentifierOrKeywordOrGreaterThan)) {\r\n            // JSXElement is part of primaryExpression\r\n            return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true);\r\n        }',
        after: 'const prefixKind = token();\r\n        if (prefixKind === SyntaxKind.PlusPlusToken || prefixKind === SyntaxKind.MinusMinusToken) {\r\n            const pos = getNodePos();\r\n            return finishNode(factory.createPrefixUnaryExpression(prefixKind, nextTokenAnd(parseLeftHandSideExpressionOrHigher)), pos);\r\n        }\r\n        else if (languageVariant === LanguageVariant.JSX && token() === SyntaxKind.LessThanToken && lookAhead(nextTokenIsIdentifierOrKeywordOrGreaterThan)) {\r\n            // JSXElement is part of primaryExpression\r\n            return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true);\r\n        }',
        afterKind: 244,
        followKind: 246,
        owner: 'parseUpdateExpression',
    },
    {
        id: 'P3',
        kind: 246,
        before: 'if ((token() === SyntaxKind.PlusPlusToken || token() === SyntaxKind.MinusMinusToken) && !scanner.hasPrecedingLineBreak()) {\r\n            const operator = token() as PostfixUnaryOperator;\r\n            nextToken();\r\n            return finishNode(factory.createPostfixUnaryExpression(expression, operator), expression.pos);\r\n        }',
        after: 'const postfixKind = token();\r\n        if ((postfixKind === SyntaxKind.PlusPlusToken || postfixKind === SyntaxKind.MinusMinusToken) && !scanner.hasPrecedingLineBreak()) {\r\n            const operator = postfixKind;\r\n            nextToken();\r\n            return finishNode(factory.createPostfixUnaryExpression(expression, operator), expression.pos);\r\n        }',
        afterKind: 244,
        followKind: 246,
        owner: 'parseUpdateExpression',
    },
    {
        id: 'P5',
        kind: 244,
        before: 'let tok = token() as JSDocSyntaxKind | SyntaxKind.JSDocCommentTextToken;',
        after: 'let tok: SyntaxKind = token();',
        afterKind: 244,
        owner: 'parseTagComments',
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

const unaryName = 'parsePrefixUnaryExpression';

function isUnaryName(node) {
    return ts.isIdentifier(node) && node.text === unaryName;
}

function isUnaryCall(node) {
    return ts.isCallExpression(node) && isUnaryName(node.expression);
}

function unaryReferenceRole(node, parserBody, source) {
    const parent = node.parent;
    if(ts.isFunctionDeclaration(parent) && parent.name === node && parent.parent === parserBody) {
        return 'P1-function';
    }
    if(!isUnaryCall(parent) || parent.expression !== node) return undefined;

    const use = parent.parent;
    if(ts.isReturnStatement(use) && use.expression === parent && ts.isCaseClause(use.parent)) {
        const clause = use.parent;
        const switchNode = clause.parent.parent;
        const owner = switchNode.parent.parent;
        if(
            clause.expression.getText(source) === 'SyntaxKind.ExclamationToken' &&
            ts.isSwitchStatement(switchNode) &&
            owner &&
            ts.isFunctionDeclaration(owner) &&
            switchNode.parent === owner.body &&
            owner.parent === parserBody &&
            owner.name?.text === 'parseSimpleUnaryExpression'
        ) {
            return 'P1-switch';
        }
    }
    if(ts.isAsExpression(use) && use.expression === parent && use.type.getText(source) === 'JsonMinusNumericLiteral') {
        const assignment = use.parent;
        if(
            !ts.isBinaryExpression(assignment) ||
            assignment.right !== use ||
            assignment.operatorToken.kind !== ts.SyntaxKind.EqualsToken ||
            assignment.left.getText(source) !== 'expression' ||
            !ts.isExpressionStatement(assignment.parent)
        )
            return undefined;
        const block = assignment.parent.parent;
        const condition = block.parent;
        if(
            !ts.isBlock(block) ||
            !ts.isIfStatement(condition) ||
            condition.thenStatement !== block ||
            !ts.isCaseClause(condition.parent) ||
            condition.parent.expression.getText(source) !== 'SyntaxKind.MinusToken'
        )
            return undefined;
        for(let owner = condition.parent; owner; owner = owner.parent) {
            if(!ts.isFunctionLike(owner)) continue;
            if(ts.isFunctionDeclaration(owner) && owner.parent === parserBody && owner.name?.text === 'parseJsonText')
                return 'P1-json';
            break;
        }
    }
}

function screenUnaryReferences(source, parserBody) {
    // The edit pins below also check the exact text of these three sites.
    const roles = new Set();
    for(const node of find(source, isUnaryName)) {
        const role = unaryReferenceRole(node, parserBody, source);
        if(!role || roles.has(role)) {
            const { line, character } = source.getLineAndCharacterOfPosition(node.getStart(source));
            throw new Error(`P1: unexpected ${unaryName} reference at ${file}:${line + 1}:${character + 1}`);
        }
        roles.add(role);
    }
    if(roles.size !== 3) throw new Error('P1: expected the unary declaration and two pinned callees');
}

const proofBindings = new Set([
    'token',
    'currentToken',
    'getNodePos',
    'nextToken',
    'lookAhead',
    'speculationHelper',
    'scanner',
]);

function declaresProofBinding(node) {
    return ts.isDeclaration(node) && node.name && ts.isIdentifier(node.name) && proofBindings.has(node.name.text);
}

function isNamespaceBinding(node, body) {
    while(ts.isBindingElement(node)) node = node.parent.parent;
    if(!ts.isVariableDeclaration(node)) return node.parent === body;

    const list = node.parent;
    if(ts.isVariableStatement(list.parent) && list.parent.parent === body) return true;
    if(list.flags & ts.NodeFlags.BlockScoped) return false;

    // A var in a nested block can still declare a name in the namespace.
    for(let scope = list.parent; scope !== body; scope = scope.parent) {
        if(ts.isFunctionLike(scope) || ts.isModuleBlock(scope) || ts.isClassStaticBlockDeclaration(scope)) {
            return false;
        }
    }
    return true;
}

function screenParserBindings(source, parser) {
    if(!parser.body || !ts.isModuleBlock(parser.body)) throw new Error('P1: expected the Parser namespace body');
    for(const name of ['parseSimpleUnaryExpression', 'parseUpdateExpression', 'parseJsonText']) {
        const root = owner(parser, name);
        if(root.parent !== parser.body) throw new Error(`${name}: expected a direct Parser function`);
        const [shadow] = find(root, declaresProofBinding);
        if(shadow) {
            const pos = source.getLineAndCharacterOfPosition(shadow.name.getStart(source));
            throw new Error(
                `P1/P2/P3: shadowed ${shadow.name.text} in ${name} at ${file}:${pos.line + 1}:${pos.character + 1}`,
            );
        }
    }

    const declarations = find(parser.body, declaresProofBinding).filter((node) =>
        isNamespaceBinding(node, parser.body),
    );
    for(const name of proofBindings) {
        const declaration = one(
            declarations.filter((node) => node.name.text === name),
            `Parser binding ${name}`,
        );
        if(name === 'currentToken' || name === 'scanner') {
            const expected =
                name === 'currentToken'
                    ? 'var currentToken: SyntaxKind;'
                    : 'var scanner = createScanner(ScriptTarget.Latest, /*skipTrivia*/ true);';
            if(
                !ts.isVariableDeclaration(declaration) ||
                !ts.isVariableStatement(declaration.parent.parent) ||
                declaration.parent.parent.parent !== parser.body ||
                declaration.parent.parent.getText(source) !== expected
            ) {
                throw new Error(`${name}: unexpected Parser declaration text`);
            }
        }
        else if(!ts.isFunctionDeclaration(declaration) || !declaration.body) {
            throw new Error(`${name}: expected a Parser function declaration`);
        }
    }
}

const wholeFunctionPins = {
    parseSimpleUnaryExpression: {
        before: [
            'function parseSimpleUnaryExpression(): UnaryExpression {',
            '        switch (token()) {',
            '            case SyntaxKind.PlusToken:',
            '            case SyntaxKind.MinusToken:',
            '            case SyntaxKind.TildeToken:',
            '            case SyntaxKind.ExclamationToken:',
            '                return parsePrefixUnaryExpression();',
            '            case SyntaxKind.DeleteKeyword:',
            '                return parseDeleteExpression();',
            '            case SyntaxKind.TypeOfKeyword:',
            '                return parseTypeOfExpression();',
            '            case SyntaxKind.VoidKeyword:',
            '                return parseVoidExpression();',
            '            case SyntaxKind.LessThanToken:',
            '                // Just like in parseUpdateExpression, we need to avoid parsing type assertions when',
            '                // in JSX and we see an expression like "+ <foo> bar".',
            '                if (languageVariant === LanguageVariant.JSX) {',
            '                    return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true, /*topInvalidNodePosition*/ undefined, /*openingTag*/ undefined, /*mustBeUnary*/ true);',
            '                }',
            '                // This is modified UnaryExpression grammar in TypeScript',
            '                //  UnaryExpression (modified):',
            '                //      < type > UnaryExpression',
            '                return parseTypeAssertion();',
            '            case SyntaxKind.AwaitKeyword:',
            '                if (isAwaitExpression()) {',
            '                    return parseAwaitExpression();',
            '                }',
            '                // falls through',
            '            default:',
            '                return parseUpdateExpression();',
            '        }',
            '    }',
        ].join('\r\n'),
        after: [
            'function parseSimpleUnaryExpression(): UnaryExpression {',
            '        const unaryKind = token();',
            '        switch (unaryKind) {',
            '            case SyntaxKind.PlusToken:',
            '            case SyntaxKind.MinusToken:',
            '            case SyntaxKind.TildeToken:',
            '            case SyntaxKind.ExclamationToken:',
            '                return parsePrefixUnaryExpression(unaryKind);',
            '            case SyntaxKind.DeleteKeyword:',
            '                return parseDeleteExpression();',
            '            case SyntaxKind.TypeOfKeyword:',
            '                return parseTypeOfExpression();',
            '            case SyntaxKind.VoidKeyword:',
            '                return parseVoidExpression();',
            '            case SyntaxKind.LessThanToken:',
            '                // Just like in parseUpdateExpression, we need to avoid parsing type assertions when',
            '                // in JSX and we see an expression like "+ <foo> bar".',
            '                if (languageVariant === LanguageVariant.JSX) {',
            '                    return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true, /*topInvalidNodePosition*/ undefined, /*openingTag*/ undefined, /*mustBeUnary*/ true);',
            '                }',
            '                // This is modified UnaryExpression grammar in TypeScript',
            '                //  UnaryExpression (modified):',
            '                //      < type > UnaryExpression',
            '                return parseTypeAssertion();',
            '            case SyntaxKind.AwaitKeyword:',
            '                if (isAwaitExpression()) {',
            '                    return parseAwaitExpression();',
            '                }',
            '                // falls through',
            '            default:',
            '                return parseUpdateExpression();',
            '        }',
            '    }',
        ].join('\r\n'),
    },
    parseUpdateExpression: {
        before: [
            'function parseUpdateExpression(): UpdateExpression {',
            '        if (token() === SyntaxKind.PlusPlusToken || token() === SyntaxKind.MinusMinusToken) {',
            '            const pos = getNodePos();',
            '            return finishNode(factory.createPrefixUnaryExpression(token() as PrefixUnaryOperator, nextTokenAnd(parseLeftHandSideExpressionOrHigher)), pos);',
            '        }',
            '        else if (languageVariant === LanguageVariant.JSX && token() === SyntaxKind.LessThanToken && lookAhead(nextTokenIsIdentifierOrKeywordOrGreaterThan)) {',
            '            // JSXElement is part of primaryExpression',
            '            return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true);',
            '        }',
            '',
            '        const expression = parseLeftHandSideExpressionOrHigher();',
            '',
            '        Debug.assert(isLeftHandSideExpression(expression));',
            '        if ((token() === SyntaxKind.PlusPlusToken || token() === SyntaxKind.MinusMinusToken) && !scanner.hasPrecedingLineBreak()) {',
            '            const operator = token() as PostfixUnaryOperator;',
            '            nextToken();',
            '            return finishNode(factory.createPostfixUnaryExpression(expression, operator), expression.pos);',
            '        }',
            '',
            '        return expression;',
            '    }',
        ].join('\r\n'),
        after: [
            'function parseUpdateExpression(): UpdateExpression {',
            '        const prefixKind = token();',
            '        if (prefixKind === SyntaxKind.PlusPlusToken || prefixKind === SyntaxKind.MinusMinusToken) {',
            '            const pos = getNodePos();',
            '            return finishNode(factory.createPrefixUnaryExpression(prefixKind, nextTokenAnd(parseLeftHandSideExpressionOrHigher)), pos);',
            '        }',
            '        else if (languageVariant === LanguageVariant.JSX && token() === SyntaxKind.LessThanToken && lookAhead(nextTokenIsIdentifierOrKeywordOrGreaterThan)) {',
            '            // JSXElement is part of primaryExpression',
            '            return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true);',
            '        }',
            '',
            '        const expression = parseLeftHandSideExpressionOrHigher();',
            '',
            '        Debug.assert(isLeftHandSideExpression(expression));',
            '        const postfixKind = token();',
            '        if ((postfixKind === SyntaxKind.PlusPlusToken || postfixKind === SyntaxKind.MinusMinusToken) && !scanner.hasPrecedingLineBreak()) {',
            '            const operator = postfixKind;',
            '            nextToken();',
            '            return finishNode(factory.createPostfixUnaryExpression(expression, operator), expression.pos);',
            '        }',
            '',
            '        return expression;',
            '    }',
        ].join('\r\n'),
    },
    parseJsonText: {
        before: [
            'export function parseJsonText(fileName: string, sourceText: string, languageVersion: ScriptTarget = ScriptTarget.ES2015, syntaxCursor?: IncrementalParser.SyntaxCursor, setParentNodes = false): JsonSourceFile {',
            '        initializeState(fileName, sourceText, languageVersion, syntaxCursor, ScriptKind.JSON, JSDocParsingMode.ParseAll);',
            '        sourceFlags = contextFlags;',
            '',
            '        // Prime the scanner.',
            '        nextToken();',
            '        const pos = getNodePos();',
            '        let statements, endOfFileToken;',
            '        if (token() === SyntaxKind.EndOfFileToken) {',
            '            statements = createNodeArray([], pos, pos);',
            '            endOfFileToken = parseTokenNode<EndOfFileToken>();',
            '        }',
            '        else {',
            '            // Loop and synthesize an ArrayLiteralExpression if there are more than',
            '            // one top-level expressions to ensure all input text is consumed.',
            '            let expressions: Expression[] | Expression | undefined;',
            '            while (token() !== SyntaxKind.EndOfFileToken) {',
            '                let expression;',
            '                switch (token()) {',
            '                    case SyntaxKind.OpenBracketToken:',
            '                        expression = parseArrayLiteralExpression();',
            '                        break;',
            '                    case SyntaxKind.TrueKeyword:',
            '                    case SyntaxKind.FalseKeyword:',
            '                    case SyntaxKind.NullKeyword:',
            '                        expression = parseTokenNode<BooleanLiteral | NullLiteral>();',
            '                        break;',
            '                    case SyntaxKind.MinusToken:',
            '                        if (lookAhead(() => nextToken() === SyntaxKind.NumericLiteral && nextToken() !== SyntaxKind.ColonToken)) {',
            '                            expression = parsePrefixUnaryExpression() as JsonMinusNumericLiteral;',
            '                        }',
            '                        else {',
            '                            expression = parseObjectLiteralExpression();',
            '                        }',
            '                        break;',
            '                    case SyntaxKind.NumericLiteral:',
            '                    case SyntaxKind.StringLiteral:',
            '                        if (lookAhead(() => nextToken() !== SyntaxKind.ColonToken)) {',
            '                            expression = parseLiteralNode() as StringLiteral | NumericLiteral;',
            '                            break;',
            '                        }',
            '                        // falls through',
            '                    default:',
            '                        expression = parseObjectLiteralExpression();',
            '                        break;',
            '                }',
            '',
            '                // Error recovery: collect multiple top-level expressions',
            '                if (expressions && isArray(expressions)) {',
            '                    expressions.push(expression);',
            '                }',
            '                else if (expressions) {',
            '                    expressions = [expressions, expression];',
            '                }',
            '                else {',
            '                    expressions = expression;',
            '                    if (token() !== SyntaxKind.EndOfFileToken) {',
            '                        parseErrorAtCurrentToken(Diagnostics.Unexpected_token);',
            '                    }',
            '                }',
            '            }',
            '',
            '            const expression = isArray(expressions) ? finishNode(factory.createArrayLiteralExpression(expressions), pos) : Debug.checkDefined(expressions);',
            '            const statement = factory.createExpressionStatement(expression) as JsonObjectExpressionStatement;',
            '            finishNode(statement, pos);',
            '            statements = createNodeArray([statement], pos);',
            '            endOfFileToken = parseExpectedToken(SyntaxKind.EndOfFileToken, Diagnostics.Unexpected_token) as EndOfFileToken;',
            '        }',
            '',
            '        // Set source file so that errors will be reported with this file name',
            '        const sourceFile = createSourceFile(fileName, ScriptTarget.ES2015, ScriptKind.JSON, /*isDeclarationFile*/ false, statements, endOfFileToken, sourceFlags, noop);',
            '',
            '        if (setParentNodes) {',
            '            fixupParentReferences(sourceFile);',
            '        }',
            '',
            '        sourceFile.nodeCount = nodeCount;',
            '        sourceFile.identifierCount = identifierCount;',
            '        sourceFile.identifiers = identifiers;',
            '        sourceFile.parseDiagnostics = attachFileToDiagnostics(parseDiagnostics, sourceFile);',
            '        if (jsDocDiagnostics) {',
            '            sourceFile.jsDocDiagnostics = attachFileToDiagnostics(jsDocDiagnostics, sourceFile);',
            '        }',
            '',
            '        const result = sourceFile as JsonSourceFile;',
            '        clearState();',
            '        return result;',
            '    }',
        ].join('\r\n'),
        after: [
            'export function parseJsonText(fileName: string, sourceText: string, languageVersion: ScriptTarget = ScriptTarget.ES2015, syntaxCursor?: IncrementalParser.SyntaxCursor, setParentNodes = false): JsonSourceFile {',
            '        initializeState(fileName, sourceText, languageVersion, syntaxCursor, ScriptKind.JSON, JSDocParsingMode.ParseAll);',
            '        sourceFlags = contextFlags;',
            '',
            '        // Prime the scanner.',
            '        nextToken();',
            '        const pos = getNodePos();',
            '        let statements, endOfFileToken;',
            '        if (token() === SyntaxKind.EndOfFileToken) {',
            '            statements = createNodeArray([], pos, pos);',
            '            endOfFileToken = parseTokenNode<EndOfFileToken>();',
            '        }',
            '        else {',
            '            // Loop and synthesize an ArrayLiteralExpression if there are more than',
            '            // one top-level expressions to ensure all input text is consumed.',
            '            let expressions: Expression[] | Expression | undefined;',
            '            while (token() !== SyntaxKind.EndOfFileToken) {',
            '                let expression;',
            '                switch (token()) {',
            '                    case SyntaxKind.OpenBracketToken:',
            '                        expression = parseArrayLiteralExpression();',
            '                        break;',
            '                    case SyntaxKind.TrueKeyword:',
            '                    case SyntaxKind.FalseKeyword:',
            '                    case SyntaxKind.NullKeyword:',
            '                        expression = parseTokenNode<BooleanLiteral | NullLiteral>();',
            '                        break;',
            '                    case SyntaxKind.MinusToken:',
            '                        if (lookAhead(() => nextToken() === SyntaxKind.NumericLiteral && nextToken() !== SyntaxKind.ColonToken)) {',
            '                            expression = parsePrefixUnaryExpression(SyntaxKind.MinusToken) as JsonMinusNumericLiteral;',
            '                        }',
            '                        else {',
            '                            expression = parseObjectLiteralExpression();',
            '                        }',
            '                        break;',
            '                    case SyntaxKind.NumericLiteral:',
            '                    case SyntaxKind.StringLiteral:',
            '                        if (lookAhead(() => nextToken() !== SyntaxKind.ColonToken)) {',
            '                            expression = parseLiteralNode() as StringLiteral | NumericLiteral;',
            '                            break;',
            '                        }',
            '                        // falls through',
            '                    default:',
            '                        expression = parseObjectLiteralExpression();',
            '                        break;',
            '                }',
            '',
            '                // Error recovery: collect multiple top-level expressions',
            '                if (expressions && isArray(expressions)) {',
            '                    expressions.push(expression);',
            '                }',
            '                else if (expressions) {',
            '                    expressions = [expressions, expression];',
            '                }',
            '                else {',
            '                    expressions = expression;',
            '                    if (token() !== SyntaxKind.EndOfFileToken) {',
            '                        parseErrorAtCurrentToken(Diagnostics.Unexpected_token);',
            '                    }',
            '                }',
            '            }',
            '',
            '            const expression = isArray(expressions) ? finishNode(factory.createArrayLiteralExpression(expressions), pos) : Debug.checkDefined(expressions);',
            '            const statement = factory.createExpressionStatement(expression) as JsonObjectExpressionStatement;',
            '            finishNode(statement, pos);',
            '            statements = createNodeArray([statement], pos);',
            '            endOfFileToken = parseExpectedToken(SyntaxKind.EndOfFileToken, Diagnostics.Unexpected_token) as EndOfFileToken;',
            '        }',
            '',
            '        // Set source file so that errors will be reported with this file name',
            '        const sourceFile = createSourceFile(fileName, ScriptTarget.ES2015, ScriptKind.JSON, /*isDeclarationFile*/ false, statements, endOfFileToken, sourceFlags, noop);',
            '',
            '        if (setParentNodes) {',
            '            fixupParentReferences(sourceFile);',
            '        }',
            '',
            '        sourceFile.nodeCount = nodeCount;',
            '        sourceFile.identifierCount = identifierCount;',
            '        sourceFile.identifiers = identifiers;',
            '        sourceFile.parseDiagnostics = attachFileToDiagnostics(parseDiagnostics, sourceFile);',
            '        if (jsDocDiagnostics) {',
            '            sourceFile.jsDocDiagnostics = attachFileToDiagnostics(jsDocDiagnostics, sourceFile);',
            '        }',
            '',
            '        const result = sourceFile as JsonSourceFile;',
            '        clearState();',
            '        return result;',
            '    }',
        ].join('\r\n'),
    },
};

function checkWholeFunctions(source, parserBody) {
    for(const [name, { before, after }] of Object.entries(wholeFunctionPins)) {
        const declaration = one(
            parserBody.statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name),
            `whole function pin for ${name}`,
        );
        const actual = declaration.getText(source);
        if(actual !== before && actual !== after) {
            throw new Error(`whole function pin for ${name}: unexpected text`);
        }
    }
}

function checkLineEndings(text, relative) {
    // The pins use CRLF text, so a bare LF outside them could otherwise pass.
    if(text.includes('\r\n') && /(?<!\r)\n/.test(text)) throw new Error(`${relative}: mixed line endings`);
}

function checkScannerPins(text) {
    const source = ts.createSourceFile(scannerFile, text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error(`${scannerFile}: input must parse`);
    const factory = one(
        source.statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createScanner'),
        'createScanner',
    );
    const statements = factory.body?.statements ?? [];
    const returned = one(statements.filter(ts.isReturnStatement), 'createScanner return').expression;
    if(!returned || !ts.isIdentifier(returned)) throw new Error('createScanner: expected a returned scanner binding');
    const declaration = one(
        statements
            .filter(ts.isVariableStatement)
            .flatMap((statement) => [...statement.declarationList.declarations])
            .filter((node) => ts.isIdentifier(node.name) && node.name.text === returned.text),
        'createScanner returned scanner binding',
    );
    const object = declaration.initializer;
    if(!object || !ts.isObjectLiteralExpression(object))
        throw new Error('createScanner: expected a scanner object literal');

    for(const [name, expected] of Object.entries(scannerPins)) {
        const label = `${scannerFile}: scanner property pin for ${name}`;
        const property = one(
            object.properties.filter((node) => node.name && ts.getPropertyNameForPropertyNameNode(node.name) === name),
            label,
        );
        if(!ts.isPropertyAssignment(property) || property.getText(source) !== expected) {
            throw new Error(`${label}: unexpected text`);
        }
    }
}

function plan(text, scannerText) {
    checkLineEndings(text, file);
    checkLineEndings(scannerText, scannerFile);
    checkScannerPins(scannerText);
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error(`${file}: input must parse`);
    const parser = one(
        find(source, (node) => ts.isModuleDeclaration(node) && node.name.getText(source) === 'Parser'),
        'Parser',
    );
    screenParserBindings(source, parser);
    const guards = [
        [
            'nextToken',
            'function nextToken(): SyntaxKind {\r\n        // if the keyword had an escape\r\n        if (isKeyword(currentToken) && (scanner.hasUnicodeEscape() || scanner.hasExtendedUnicodeEscape())) {\r\n            // issue a parse error for the escape\r\n            parseErrorAt(scanner.getTokenStart(), scanner.getTokenEnd(), Diagnostics.Keywords_cannot_contain_escape_characters);\r\n        }\r\n        return nextTokenWithoutCheck();\r\n    }',
        ],
        ['getNodePos', 'function getNodePos(): number {\r\n        return scanner.getTokenFullStart();\r\n    }'],
        ['token', 'function token(): SyntaxKind {\r\n        return currentToken;\r\n    }'],
        [
            'nextTokenJSDoc',
            'function nextTokenJSDoc(): JSDocSyntaxKind {\r\n        return currentToken = scanner.scanJsDocToken();\r\n    }',
        ],
        [
            'nextJSDocCommentTextToken',
            'function nextJSDocCommentTextToken(inBackticks: boolean): JSDocSyntaxKind | SyntaxKind.JSDocCommentTextToken {\r\n        return currentToken = scanner.scanJSDocCommentTextToken(inBackticks);\r\n    }',
        ],
        [
            'speculationHelper',
            "function speculationHelper<T>(callback: () => T, speculationKind: SpeculationKind): T {\r\n        // Keep track of the state we'll need to rollback to if lookahead fails (or if the\r\n        // caller asked us to always reset our state).\r\n        const saveToken = currentToken;\r\n        const saveParseDiagnosticsLength = parseDiagnostics.length;\r\n        const saveParseErrorBeforeNextFinishedNode = parseErrorBeforeNextFinishedNode;\r\n\r\n        // Note: it is not actually necessary to save/restore the context flags here.  That's\r\n        // because the saving/restoring of these flags happens naturally through the recursive\r\n        // descent nature of our parser.  However, we still store this here just so we can\r\n        // assert that invariant holds.\r\n        const saveContextFlags = contextFlags;\r\n\r\n        // If we're only looking ahead, then tell the scanner to only lookahead as well.\r\n        // Otherwise, if we're actually speculatively parsing, then tell the scanner to do the\r\n        // same.\r\n        const result = speculationKind !== SpeculationKind.TryParse\r\n            ? scanner.lookAhead(callback)\r\n            : scanner.tryScan(callback);\r\n\r\n        Debug.assert(saveContextFlags === contextFlags);\r\n\r\n        // If our callback returned something 'falsy' or we're just looking ahead,\r\n        // then unconditionally restore us to where we were.\r\n        if (!result || speculationKind !== SpeculationKind.TryParse) {\r\n            currentToken = saveToken;\r\n            if (speculationKind !== SpeculationKind.Reparse) {\r\n                parseDiagnostics.length = saveParseDiagnosticsLength;\r\n            }\r\n            parseErrorBeforeNextFinishedNode = saveParseErrorBeforeNextFinishedNode;\r\n        }\r\n\r\n        return result;\r\n    }",
        ],
        [
            'lookAhead',
            'function lookAhead<T>(callback: () => T): T {\r\n        return speculationHelper(callback, SpeculationKind.Lookahead);\r\n    }',
        ],
    ];
    for(const [name, expected] of guards) {
        if(owner(parser, name).getText(source) !== expected) throw new Error(name + ': unexpected text');
    }
    if(!parser.body || !ts.isModuleBlock(parser.body)) throw new Error('P1: expected the Parser namespace body');
    screenUnaryReferences(source, parser.body);
    const unaryCalls = find(parser, isUnaryCall);
    if(unaryCalls.length !== 2) throw new Error('P1: expected two unary callers');
    const tagComments = owner(parser, 'parseTagComments');
    const writes = find(
        tagComments,
        (node) =>
            ts.isBinaryExpression(node) &&
            node.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
            node.left.getText(source) === 'tok',
    );
    for(const expected of [
        'tok = nextJSDocCommentTextToken(state === JSDocState.SavingBackticks)',
        'tok = nextTokenJSDoc()',
    ]) {
        one(
            writes.filter((node) => node.getText(source) === expected),
            expected,
        );
    }
    if(writes.length !== 2) throw new Error('P5: unexpected additional token assignment');
    checkWholeFunctions(source, parser.body);
    const edits = pins.map((pin) => {
        const root = owner(parser, pin.owner);
        const candidates = find(root, (node) => node.kind === pin.kind || node.kind === pin.afterKind);
        const matches = [];
        for(const node of candidates) {
            const start = node.getStart(source);
            const actual = node.getText(source);
            if(node.kind === pin.kind && actual === pin.before) {
                matches.push({ start, end: node.end, pin, adapted: false });
            }
            if(pin.followKind !== undefined && node.kind === pin.afterKind) {
                const siblings = node.parent.statements;
                const next = siblings?.[siblings.indexOf(node) + 1];
                if(next?.kind === pin.followKind && text.slice(start, next.end) === pin.after) {
                    matches.push({ start, end: next.end, pin, adapted: true });
                }
            }
            else if(node.kind === pin.afterKind && actual === pin.after) {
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

module.exports = { file, scannerFile, plan };

if(require.main === module) {
    if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');
    const input = path.join(process.argv[2], file);
    const text = fs.readFileSync(input, 'utf8');
    const scannerText = fs.readFileSync(path.join(process.argv[2], scannerFile), 'utf8');
    const output = plan(text, scannerText);
    if(output === text) {
        console.log(JSON.stringify({ files: 0, edits: 0 }));
    }
    else {
        if(fs.readFileSync(input, 'utf8') !== text) throw new Error(`${file}: changed during planning`);
        fs.writeFileSync(input, output);
        console.log(JSON.stringify({ files: 1, edits: pins.length, javascriptChanging: true }));
    }
}
