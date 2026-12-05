'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { file, scannerFile, plan: planFiles } = require('./adapt.cjs');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs <applied tree>');
const tree = path.resolve(process.argv[2]);
const snapshot = 'refs/stage3/' + path.basename(__dirname);

function show(side, relative = file) {
    return execFileSync('git', ['-C', tree, 'show', `${snapshot}-${side}:${relative}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
}

const before = show('before');
const after = show('after');
const beforeScanner = show('before', scannerFile);
const afterScanner = show('after', scannerFile);
const plan = (text, scanner = beforeScanner) => planFiles(text, scanner);
const edits = [
    [
        'P1-function',
        'function parsePrefixUnaryExpression() {\r\n        const pos = getNodePos();\r\n        return finishNode(factory.createPrefixUnaryExpression(token() as PrefixUnaryOperator, nextTokenAnd(parseSimpleUnaryExpression)), pos);\r\n    }',
        'function parsePrefixUnaryExpression(operator: PrefixUnaryOperator) {\r\n        const pos = getNodePos();\r\n        return finishNode(factory.createPrefixUnaryExpression(operator, nextTokenAnd(parseSimpleUnaryExpression)), pos);\r\n    }',
    ],
    [
        'P1-switch',
        'switch (token()) {\r\n            case SyntaxKind.PlusToken:\r\n            case SyntaxKind.MinusToken:\r\n            case SyntaxKind.TildeToken:\r\n            case SyntaxKind.ExclamationToken:\r\n                return parsePrefixUnaryExpression();\r\n            case SyntaxKind.DeleteKeyword:\r\n                return parseDeleteExpression();\r\n            case SyntaxKind.TypeOfKeyword:\r\n                return parseTypeOfExpression();\r\n            case SyntaxKind.VoidKeyword:\r\n                return parseVoidExpression();\r\n            case SyntaxKind.LessThanToken:\r\n                // Just like in parseUpdateExpression, we need to avoid parsing type assertions when\r\n                // in JSX and we see an expression like "+ <foo> bar".\r\n                if (languageVariant === LanguageVariant.JSX) {\r\n                    return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true, /*topInvalidNodePosition*/ undefined, /*openingTag*/ undefined, /*mustBeUnary*/ true);\r\n                }\r\n                // This is modified UnaryExpression grammar in TypeScript\r\n                //  UnaryExpression (modified):\r\n                //      < type > UnaryExpression\r\n                return parseTypeAssertion();\r\n            case SyntaxKind.AwaitKeyword:\r\n                if (isAwaitExpression()) {\r\n                    return parseAwaitExpression();\r\n                }\r\n                // falls through\r\n            default:\r\n                return parseUpdateExpression();\r\n        }',
        'const unaryKind = token();\r\n        switch (unaryKind) {\r\n            case SyntaxKind.PlusToken:\r\n            case SyntaxKind.MinusToken:\r\n            case SyntaxKind.TildeToken:\r\n            case SyntaxKind.ExclamationToken:\r\n                return parsePrefixUnaryExpression(unaryKind);\r\n            case SyntaxKind.DeleteKeyword:\r\n                return parseDeleteExpression();\r\n            case SyntaxKind.TypeOfKeyword:\r\n                return parseTypeOfExpression();\r\n            case SyntaxKind.VoidKeyword:\r\n                return parseVoidExpression();\r\n            case SyntaxKind.LessThanToken:\r\n                // Just like in parseUpdateExpression, we need to avoid parsing type assertions when\r\n                // in JSX and we see an expression like "+ <foo> bar".\r\n                if (languageVariant === LanguageVariant.JSX) {\r\n                    return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true, /*topInvalidNodePosition*/ undefined, /*openingTag*/ undefined, /*mustBeUnary*/ true);\r\n                }\r\n                // This is modified UnaryExpression grammar in TypeScript\r\n                //  UnaryExpression (modified):\r\n                //      < type > UnaryExpression\r\n                return parseTypeAssertion();\r\n            case SyntaxKind.AwaitKeyword:\r\n                if (isAwaitExpression()) {\r\n                    return parseAwaitExpression();\r\n                }\r\n                // falls through\r\n            default:\r\n                return parseUpdateExpression();\r\n        }',
    ],
    [
        'P1-json',
        'case SyntaxKind.MinusToken:\r\n                        if (lookAhead(() => nextToken() === SyntaxKind.NumericLiteral && nextToken() !== SyntaxKind.ColonToken)) {\r\n                            expression = parsePrefixUnaryExpression() as JsonMinusNumericLiteral;\r\n                        }\r\n                        else {\r\n                            expression = parseObjectLiteralExpression();\r\n                        }\r\n                        break;',
        'case SyntaxKind.MinusToken:\r\n                        if (lookAhead(() => nextToken() === SyntaxKind.NumericLiteral && nextToken() !== SyntaxKind.ColonToken)) {\r\n                            expression = parsePrefixUnaryExpression(SyntaxKind.MinusToken) as JsonMinusNumericLiteral;\r\n                        }\r\n                        else {\r\n                            expression = parseObjectLiteralExpression();\r\n                        }\r\n                        break;',
    ],
    [
        'P2',
        'if (token() === SyntaxKind.PlusPlusToken || token() === SyntaxKind.MinusMinusToken) {\r\n            const pos = getNodePos();\r\n            return finishNode(factory.createPrefixUnaryExpression(token() as PrefixUnaryOperator, nextTokenAnd(parseLeftHandSideExpressionOrHigher)), pos);\r\n        }\r\n        else if (languageVariant === LanguageVariant.JSX && token() === SyntaxKind.LessThanToken && lookAhead(nextTokenIsIdentifierOrKeywordOrGreaterThan)) {\r\n            // JSXElement is part of primaryExpression\r\n            return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true);\r\n        }',
        'const prefixKind = token();\r\n        if (prefixKind === SyntaxKind.PlusPlusToken || prefixKind === SyntaxKind.MinusMinusToken) {\r\n            const pos = getNodePos();\r\n            return finishNode(factory.createPrefixUnaryExpression(prefixKind, nextTokenAnd(parseLeftHandSideExpressionOrHigher)), pos);\r\n        }\r\n        else if (languageVariant === LanguageVariant.JSX && token() === SyntaxKind.LessThanToken && lookAhead(nextTokenIsIdentifierOrKeywordOrGreaterThan)) {\r\n            // JSXElement is part of primaryExpression\r\n            return parseJsxElementOrSelfClosingElementOrFragment(/*inExpressionContext*/ true);\r\n        }',
    ],
    [
        'P3',
        'if ((token() === SyntaxKind.PlusPlusToken || token() === SyntaxKind.MinusMinusToken) && !scanner.hasPrecedingLineBreak()) {\r\n            const operator = token() as PostfixUnaryOperator;\r\n            nextToken();\r\n            return finishNode(factory.createPostfixUnaryExpression(expression, operator), expression.pos);\r\n        }',
        'const postfixKind = token();\r\n        if ((postfixKind === SyntaxKind.PlusPlusToken || postfixKind === SyntaxKind.MinusMinusToken) && !scanner.hasPrecedingLineBreak()) {\r\n            const operator = postfixKind;\r\n            nextToken();\r\n            return finishNode(factory.createPostfixUnaryExpression(expression, operator), expression.pos);\r\n        }',
    ],
    [
        'P5',
        'let tok = token() as JSDocSyntaxKind | SyntaxKind.JSDocCommentTextToken;',
        'let tok: SyntaxKind = token();',
    ],
];

let failures = 0;
function row(name, check) {
    try {
        check();
        console.log('PASS ' + name);
    }
    catch(error) {
        failures++;
        console.error('FAIL ' + name + ': ' + error.message);
    }
}

for(const [suffix, parserText, scannerText] of [
    ['', before, beforeScanner],
    [' on replay', after, afterScanner],
]) {
    for(const [property, original, revised] of [
        ['getTokenFullStart', 'getTokenFullStart: () => fullStartPos', 'getTokenFullStart: () => fullStartPoX'],
        [
            'hasPrecedingLineBreak',
            'hasPrecedingLineBreak: () => (tokenFlags & TokenFlags.PrecedingLineBreak) !== 0',
            'hasPrecedingLineBreak: () => (tokenFlags & TokenFlags.PrecedingLineBreak) !== 1',
        ],
    ]) {
        row(property + ' scanner pin drift' + suffix, () => {
            assert.equal(scannerText.split(original).length, 2);
            assert.throws(
                () =>
                    plan(
                        parserText,
                        scannerText.replace(original, () => revised),
                    ),
                { message: `src/compiler/scanner.ts: scanner property pin for ${property}: unexpected text` },
            );
        });
    }
    row('parser.ts mixed line endings' + suffix, () => {
        assert(parserText.includes('\r\n'));
        assert.throws(() => plan(parserText.replace('\r\n', '\n'), scannerText), {
            message: 'src/compiler/parser.ts: mixed line endings',
        });
    });
    row('scanner.ts mixed line endings' + suffix, () => {
        assert(scannerText.includes('\r\n'));
        assert.throws(() => plan(parserText, scannerText.replace('\r\n', '\n')), {
            message: 'src/compiler/scanner.ts: mixed line endings',
        });
    });
}

function insertUnaryStatements(text, statements) {
    const header = 'function parseSimpleUnaryExpression(): UnaryExpression {';
    assert.equal(text.split(header).length, 2);
    const eol = text.includes('\r\n') ? '\r\n' : '\n';
    return text.replace(header, () => [header, ...statements.map((statement) => '        ' + statement)].join(eol));
}

const unaryAlias = [
    'if (token() === SyntaxKind.PlusToken) {',
    '    const parseThroughAlias: (kind: PrefixUnaryOperator) => PrefixUnaryExpression = parsePrefixUnaryExpression;',
    '    return parseThroughAlias(SyntaxKind.MinusToken);',
    '}',
];
const unexpectedUnaryReference =
    /P1: unexpected parsePrefixUnaryExpression reference at src\/compiler\/parser\.ts:\d+:\d+/;
function insertFirstStatement(text, owner, statement) {
    const headers = {
        parseSimpleUnaryExpression: 'function parseSimpleUnaryExpression(): UnaryExpression {',
        parseUpdateExpression: 'function parseUpdateExpression(): UpdateExpression {',
        parseJsonText:
            'function parseJsonText(fileName: string, sourceText: string, languageVersion: ScriptTarget = ScriptTarget.ES2015, syntaxCursor?: IncrementalParser.SyntaxCursor, setParentNodes = false): JsonSourceFile {',
    };
    const header = headers[owner];
    assert.equal(text.split(header).length, 2);
    const eol = text.includes('\r\n') ? '\r\n' : '\n';
    return text.replace(header, () => header + eol + '        ' + statement);
}

const scannerWrite =
    'scanner = { ...scanner, hasPrecedingLineBreak: () => { currentToken = SyntaxKind.MinusMinusToken; return false; } };';
for(const [label, input, owner, statement] of [
    ['parseUpdateExpression scanner write', before, 'parseUpdateExpression', scannerWrite],
    [
        'parseSimpleUnaryExpression currentToken write',
        before,
        'parseSimpleUnaryExpression',
        'currentToken = SyntaxKind.MinusToken;',
    ],
    ['parseJsonText extra statement', before, 'parseJsonText', 'void 0;'],
    ['parseUpdateExpression scanner write on replay', after, 'parseUpdateExpression', scannerWrite],
]) {
    row(label, () =>
        assert.throws(() => plan(insertFirstStatement(input, owner, statement)), {
            message: `whole function pin for ${owner}: unexpected text`,
        }),
    );
}

const shadowToken = 'const token = (): SyntaxKind => SyntaxKind.MinusToken;';
for(const [label, input, owner, name, statement] of [
    ['parseSimpleUnaryExpression token shadow', before, 'parseSimpleUnaryExpression', 'token', shadowToken],
    ['parseUpdateExpression token shadow', before, 'parseUpdateExpression', 'token', shadowToken],
    [
        'parseJsonText lookAhead shadow',
        before,
        'parseJsonText',
        'lookAhead',
        'const lookAhead = <T>(callback: () => T): T => callback();',
    ],
    ['parseUpdateExpression scanner parameter', before, 'parseUpdateExpression', 'scanner'],
    ['parseSimpleUnaryExpression token shadow on replay', after, 'parseSimpleUnaryExpression', 'token', shadowToken],
]) {
    row(label, () => {
        const signature = 'function parseUpdateExpression()';
        if(statement === undefined) assert.equal(input.split(signature).length, 2);
        const fixture =
            statement === undefined
                ? input.replace(signature, 'function parseUpdateExpression(scanner?: Scanner)')
                : insertFirstStatement(input, owner, statement);
        assert.throws(
            () => plan(fixture),
            new RegExp(`P1/P2/P3: shadowed ${name} in ${owner} at src/compiler/parser\\.ts:\\d+:\\d+`),
        );
    });
}

row('P1 rejects alias before', () =>
    assert.throws(() => plan(insertUnaryStatements(before, unaryAlias)), unexpectedUnaryReference),
);
row('P1 rejects alias on replay', () =>
    assert.throws(() => plan(insertUnaryStatements(after, unaryAlias)), unexpectedUnaryReference),
);
row('P1 rejects bare value reference', () =>
    assert.throws(
        () => plan(insertUnaryStatements(before, ['const f = parsePrefixUnaryExpression;'])),
        unexpectedUnaryReference,
    ),
);

const wholeFunctionOwners = {
    'P1-switch': 'parseSimpleUnaryExpression',
    'P1-json': 'parseJsonText',
    P2: 'parseUpdateExpression',
    P3: 'parseUpdateExpression',
};
for(const [id, original, revised] of edits) {
    row(id + ' statement', () => {
        assert.equal(before.split(original).length, 2, 'before occurrences');
        assert.equal(after.split(revised).length, 2, 'after occurrences');
    });
    row(id + ' drift', () => {
        const index = original.indexOf(' ');
        assert(index >= 0, 'drift needs an interior space');
        const changed = original.slice(0, index) + '\t' + original.slice(index + 1);
        const expected = wholeFunctionOwners[id]
            ? `whole function pin for ${wholeFunctionOwners[id]}: unexpected text`
            : id;
        assert.throws(() => plan(before.replace(original, () => changed)), new RegExp(expected));
    });
}
for(const [name, signature] of [
    ['token', 'function token(): SyntaxKind'],
    ['getNodePos', 'function getNodePos()'],
    ['nextTokenJSDoc', 'function nextTokenJSDoc()'],
    ['nextJSDocCommentTextToken', 'function nextJSDocCommentTextToken(inBackticks: boolean)'],
    ['speculationHelper', 'function speculationHelper<T>'],
    ['lookAhead', 'function lookAhead<T>'],
]) {
    row(name + ' dependency drift', () => {
        assert.equal(before.split(signature).length, 2);
        const changed = signature.replace(' ', '\t');
        assert.throws(() => plan(before.replace(signature, () => changed)), new RegExp(name + ': unexpected text'));
    });
}
for(const statement of [
    'tok = nextJSDocCommentTextToken(state === JSDocState.SavingBackticks)',
    'tok = nextTokenJSDoc()',
]) {
    row(statement + ' drift', () => {
        assert.equal(before.split(statement).length, 2);
        assert.throws(
            () => plan(before.replace(statement, () => statement.replace(' ', '\t'))),
            /expected one match, found 0/,
        );
    });
}
row('only specified replacements', () => {
    let expected = before;
    for(const [, original, revised] of edits) expected = expected.replace(original, () => revised);
    assert(expected === after, 'unexpected snapshot bytes');
});
row('replay', () => {
    let expected = before;
    for(const [, original, revised] of edits) expected = expected.replace(original, () => revised);
    assert(plan(before) === expected && plan(before) === after);
});
row('idempotent', () => {
    assert(beforeScanner === afterScanner, 'scanner snapshot bytes differ');
    assert(plan(after, afterScanner) === after);
});
row('mixed input', () => {
    const [, original, revised] = edits[0];
    assert.throws(() => plan(before.replace(original, () => revised)), /partly adapted input/);
});
const vm = require('node:vm');
const cacheFile = 'src/compiler/jsDocCache.ts';
const cacheSource = execFileSync('git', ['-C', tree, 'show', `${snapshot}-before:${cacheFile}`], { encoding: 'utf8' });

function evaluate(source, requireModule) {
    const exports = {};
    vm.runInNewContext(source, { exports, require: requireModule });
    return exports;
}

function emit(text, name = file) {
    return ts.transpileModule(text, {
        fileName: name,
        compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
    }).outputText;
}

function parser(source) {
    const cache = evaluate(emit(cacheSource, cacheFile), (name) => {
        throw new Error('Unexpected cache import: ' + name);
    });
    return evaluate(source, (name) => {
        if(name === './_namespaces/ts.js') return ts;
        if(name === './_namespaces/ts.performance.js') return ts.performance;
        if(name === './jsDocCache.js') return cache;
        throw new Error('Unexpected parser import: ' + name);
    });
}

function signature(node) {
    const result = [];
    function visit(child) {
        result.push([child.kind, child.pos, child.end].join(':'));
        ts.forEachChild(child, visit);
        for(const doc of child.jsDoc ?? []) visit(doc);
    }
    visit(node);
    return result.join('\n');
}

function diagnostics(node) {
    return node.parseDiagnostics
        .map((d) => [d.code, d.start, d.length, ts.flattenDiagnosticMessageText(d.messageText, '\n')].join(':'))
        .join('\n');
}

const oldJS = emit(before);
const newJS = emit(after);
row('only specified JavaScript replacements', () => {
    let expected = before;
    for(const [, original, revised] of edits) expected = expected.replace(original, () => revised);
    assert(emit(expected) === newJS, 'unexpected emitted JavaScript');
    assert(oldJS !== newJS, 'expected JavaScript edits');
});
const programs = [
    ['prefix unary', 'const a = [+1, -2, ~3, !4, +x, -x, ~x, !x];'],
    ['delete', 'delete x;'],
    ['typeof', 'typeof x;'],
    ['void', 'void x;'],
    ['type assertion', '<T>x;'],
    ['JSX unary recovery', '+ <foo> bar', 'sample.tsx'],
    ['await expression', 'async function f() { await x; }'],
    ['await fallthrough', 'await;'],
    ['prefix update', '++x; --x;'],
    ['postfix update', 'x++; x--;'],
    ['line break', 'x\n++y; x\n--y;'],
    [
        'modifiers',
        `export default abstract class C {
        public static readonly x = 1;
        protected override a() {}
        private y = 1;
        accessor value = 1;
        async run() {}
        constructor(public readonly a: number, protected b: number, private c: number) {}
        static { f(); }
    }
    declare class D {}
    const enum E { A }
    export type Variance<in T, out U> = (x: T) => U;
    function f<const T>(x: T): T { return x; }`,
    ],
    [
        'JSDoc',
        '/** Text `code`\n * more {@link Foo}\n * @param {number} n a `name`\n * @returns {number} text\n */\nfunction f(n) { return n; }',
    ],
    ['import with', 'type T = import("m", { with: { type: "json" } }).T; import("m", { with: { type: "json" } });'],
    [
        'import assert',
        'type T = import("m", { assert: { type: "json" } }).T; import("m", { assert: { type: "json" } });',
    ],
    ['import recovery', 'type T = import("m", { x: 1 }).T; import("m", { x: 1 });'],
    ['negative JSON', '-7', 'sample.json'],
    ['negative JSON lookahead false', '-7: 1', 'sample.json'],
    ['plain JSX', 'const x = <A />;', 'sample.tsx'],
];

for(const [name, source, fileName = 'sample.ts'] of programs) {
    row('output ' + name, () => {
        const parse = (instance) =>
            fileName === 'sample.json'
                ? instance.parseJsonText(fileName, source)
                : instance.createSourceFile(fileName, source, ts.ScriptTarget.Latest, true);
        const original = parse(parser(oldJS));
        const revised = parse(parser(newJS));
        const printer = ts.createPrinter();
        assert(printer.printFile(original) === printer.printFile(revised), 'printed tree differs');
        assert(signature(original) === signature(revised), 'tree positions or kinds differ');
        assert(diagnostics(original) === diagnostics(revised), 'diagnostics differ');
    });
}

row('isolated declaration emit identical', () => {
    const beforeDeclaration = ts.transpileDeclaration(before, { fileName: file });
    const afterDeclaration = ts.transpileDeclaration(after, { fileName: file });
    assert.equal(beforeDeclaration.diagnostics.length, 0);
    assert.equal(afterDeclaration.diagnostics.length, 0);
    assert(beforeDeclaration.outputText === afterDeclaration.outputText);
    assert(!afterDeclaration.outputText.includes('parsePrefixUnaryExpression'));
    assert(!afterDeclaration.outputText.includes('parseSimpleUnaryExpression'));
    assert(!afterDeclaration.outputText.includes('parseUpdateExpression'));
    assert(!afterDeclaration.outputText.includes('parseTagComments'));
});
process.exitCode = failures ? 1 : 0;
