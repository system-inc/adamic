#!/usr/bin/env node
'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
if(ts.version !== '6.0.3') throw new Error(`expected stock TypeScript 6.0.3, got ${ts.version}`);

const relative = 'src/compiler/scanner.ts';
const keywordType = 'MapLike<KeywordSyntaxKind>';
const mapType = 'Map<string, SyntaxKind>';

function plan(text) {
    // The rendered initializer takes the file's one ending, so a file holding both is refused.
    if(text.includes('\r\n') && /(?<!\r)\n/.test(text)) throw new Error(`${relative}: mixed line endings`);
    const source = ts.createSourceFile(relative, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'scanner.ts must parse');
    const statements = source.statements.filter(ts.isVariableStatement);
    const read = (node) => node.getText(source);
    const newline = text.includes('\r\n') ? '\r\n' : '\n';

    function declaration(name, type) {
        const matches = statements
            .flatMap((s) => [...s.declarationList.declarations])
            .filter((d) => ts.isIdentifier(d.name) && d.name.text === name);
        assert.equal(matches.length, 1, `expected exactly one ${name}`);
        const [node] = matches;
        assert.ok(node.parent.flags & ts.NodeFlags.Const, `expected const ${name}`);
        assert.equal(node.parent.declarations.length, 1, `expected a statement for ${name}`);
        assert.equal(node.type && read(node.type), type, `changed type of ${name}`);
        assert.ok(node.initializer, `missing initializer for ${name}`);
        return node.initializer;
    }

    function member(node, label) {
        assert.ok(
            ts.isPropertyAccessExpression(node) &&
                !node.questionDotToken &&
                ts.isIdentifier(node.expression) &&
                node.expression.text === 'SyntaxKind' &&
                ts.isIdentifier(node.name),
            `${label} must have a SyntaxKind member value`,
        );
        return read(node);
    }

    function keyInOrder(key) {
        // Standalone __proto__ changes the object prototype. Integer indices
        // enumerate ahead of the other properties regardless of written order.
        assert.ok(
            key !== '__proto__' && !(String(Number(key) >>> 0) === key && key !== '4294967295'),
            `unsupported object key order or storage: ${JSON.stringify(key)}`,
        );
        return key;
    }

    function keywordPair(property) {
        assert.ok(ts.isPropertyAssignment(property), 'expected plain keyword property');
        const { name, initializer } = property;
        if(ts.isComputedPropertyName(name)) {
            assert.ok(
                read(property) === '["" + "constructor"]: SyntaxKind.ConstructorKeyword',
                'unsupported computed keyword key or value',
            );
            return ['constructor', 'SyntaxKind.ConstructorKeyword'];
        }
        assert.ok(ts.isIdentifier(name), 'expected keyword identifier');
        return [keyInOrder(name.text), member(initializer, 'keyword property')];
    }

    const keywordLiteral = declaration('textToKeywordObj', keywordType);
    assert.ok(ts.isObjectLiteralExpression(keywordLiteral), 'expected literal textToKeywordObj');
    const keywords = keywordLiteral.properties.map(keywordPair);
    assert.equal(
        keywordLiteral.properties.filter((p) => ts.isComputedPropertyName(p.name)).length,
        1,
        'expected exactly one computed constructor keyword',
    );
    assert.equal(
        read(declaration('textToKeyword')),
        'new Map<string, KeywordSyntaxKind>(Object.entries(textToKeywordObj))',
        'changed initializer for textToKeyword',
    );

    const token = declaration('textToToken');
    assert.ok(
        ts.isNewExpression(token) && read(token.expression) === 'Map' && token.arguments?.length === 1,
        'expected one-argument Map initializer for textToToken',
    );
    const [argument] = token.arguments;
    const lines = (pairs) => pairs.map(([key, value]) => `    [${JSON.stringify(key)}, ${value}],`);
    const render = (pairs) => [`new ${mapType}([`, ...lines(pairs), '])'].join(newline);

    if(ts.isArrayLiteralExpression(argument)) {
        assert.deepEqual(token.typeArguments?.map(read), ['string', 'SyntaxKind'], 'changed textToToken Map types');
        const pairs = argument.elements.map((pair) => {
            assert.ok(
                ts.isArrayLiteralExpression(pair) && pair.elements.length === 2 && ts.isStringLiteral(pair.elements[0]),
                'expected a literal textToToken pair',
            );
            return [keyInOrder(pair.elements[0].text), member(pair.elements[1], 'textToToken pair')];
        });
        assert.deepEqual(
            pairs.slice(0, keywords.length),
            keywords,
            'adapted textToToken does not match textToKeywordObj',
        );
        assert.equal(read(token), render(pairs), 'changed adapted textToToken initializer');
        return text;
    }

    assert.ok(
        !token.typeArguments &&
            ts.isCallExpression(argument) &&
            !argument.questionDotToken &&
            !argument.typeArguments &&
            read(argument.expression) === 'Object.entries' &&
            argument.arguments.length === 1,
        'expected new Map(Object.entries(...)) for textToToken',
    );
    const [object] = argument.arguments;
    assert.ok(ts.isObjectLiteralExpression(object), 'expected literal textToToken entries');
    const [spread, ...properties] = object.properties;
    assert.ok(
        spread && ts.isSpreadAssignment(spread) && read(spread.expression) === 'textToKeywordObj',
        'expected initial textToKeywordObj spread',
    );
    const punctuation = properties.map((property) => {
        assert.ok(
            ts.isPropertyAssignment(property) && ts.isStringLiteral(property.name),
            'expected a literal punctuation property',
        );
        return [keyInOrder(property.name.text), member(property.initializer, 'punctuation property')];
    });
    // Map inserts a key at its first position and keeps the last value for it,
    // as Object.entries does after the object spread overwrites a property.
    const replacement = render([...keywords, ...punctuation]);
    return text.slice(0, token.getStart(source)) + replacement + text.slice(token.end);
}

module.exports = { plan };

if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');
    const file = path.join(process.argv[2], relative);
    const before = fs.readFileSync(file, 'utf8');
    const after = plan(before);
    if(before !== after) fs.writeFileSync(file, after);
    console.log(JSON.stringify({ file: relative, edits: Number(before !== after) }));
}
