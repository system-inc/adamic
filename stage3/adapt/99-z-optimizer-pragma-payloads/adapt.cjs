"use strict";

const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const ts = require("typescript");
const pins = require("./pins.json");

const names = ["reference", "amd-dependency", "amd-module", "ts-check", "ts-nocheck", "jsx", "jsxfrag", "jsximportsource", "jsxruntime"];
const jsxReaders = [
    "parseIsolatedEntityName(chosenPragma.arguments.factory, languageVersion)",
    "parseIsolatedEntityName(chosenPragma.arguments.factory, languageVersion)",
    "parseIsolatedEntityName(jsxFragPragma.arguments.factory, languageVersion)",
];
const readerOwners = ["getJsxNamespace", "getLocalJsxNamespace", "getJsxFragmentFactoryEntity"];
const checkedReader = text => {
    const payload = text.slice("parseIsolatedEntityName(".length, text.indexOf(","));
    return `${payload} === undefined ? undefined : ${text}`;
};
const hash = text => crypto.createHash("sha256").update(text).digest("hex");

function parse(file, text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file);
    return source;
}

function one(nodes, name) {
    const matches = nodes.filter(node => node.name?.text === name);
    assert.equal(matches.length, 1, name);
    return matches[0];
}

function inspect(parser, types, checker) {
    const functions = parser.statements.filter(ts.isFunctionDeclaration);
    const variables = source => source.statements.filter(ts.isVariableStatement)
        .flatMap(statement => [...statement.declarationList.declarations]);
    const table = one(variables(types), "commentPragmas");
    assert(ts.isAsExpression(table.initializer) && ts.isObjectLiteralExpression(table.initializer.expression));
    assert.deepEqual(table.initializer.expression.properties.map(property => property.name?.text), names, "pragma name set drift");
    const first = one(functions, "extractPragmas");
    const oldHelper = functions.find(node => node.name?.text === "getNamedPragmaArguments");
    const last = oldHelper ?? one(functions, "getJsxPragmaArguments");
    const builders = parser.text.slice(first.getStart(parser), last.end);
    const alias = one(types.statements.filter(ts.isTypeAliasDeclaration), "PragmaArgumentType");
    const readers = [];
    function visit(node) {
        if (ts.isCallExpression(node) && node.expression.getText(checker) === "parseIsolatedEntityName" &&
            node.arguments[0]?.getText(checker).replace(/!$/, "").endsWith(".arguments.factory")) {
            const expression = ts.isConditionalExpression(node.parent) && node.parent.whenFalse === node
                ? node.parent
                : node;
            readers.push(expression);
        }
        ts.forEachChild(node, visit);
    }
    visit(checker);
    assert.deepEqual(readers.map(reader => {
        let owner = reader.parent;
        while (owner && !ts.isFunctionDeclaration(owner)) owner = owner.parent;
        return owner?.name?.text;
    }), readerOwners, "unreviewed JSX reader owners");
    const anchors = {
        membership: hash(one(functions, "isCommentPragmaName").getText(parser)),
        table: hash(table.getText(types)),
        specs: hash(one(types.statements.filter(ts.isInterfaceDeclaration), "ConcretePragmaSpecs").getText(types)),
        kinds: hash(one(types.statements.filter(ts.isEnumDeclaration), "PragmaKindFlags").getText(types)),
        matcher: hash(one(functions, "getNamedArgRegEx").getText(parser)),
        xmlRoute: hash(one(variables(parser), "tripleSlashXMLCommentStartRegEx").getText(parser)),
        singleLineRoute: hash(one(variables(parser), "singleLinePragmaRegEx").getText(parser)),
        grouping: hash(one(functions, "processCommentPragmas").getText(parser)),
    };
    return { first, last, builders, alias, readers, anchors };
}

function adapt(tree) {
    assert.equal(ts.version, "6.0.3");
    const files = ["parser.ts", "types.ts", "checker.ts"].map(name => path.join(tree, "src/compiler", name));
    const input = files.map(file => fs.readFileSync(file, "utf8"));
    const [parser, types, checker] = files.map((file, i) => parse(file, input[i]));
    const { first, last, builders, alias, readers, anchors } = inspect(parser, types, checker);
    assert.deepEqual(anchors, pins.anchors, "unreviewed pragma table, matcher, membership or routing");
    const newline = source => source.text.includes("\r\n") ? "\r\n" : "\n";
    const replacement = fs.readFileSync(path.join(__dirname, "builders.txt"), "utf8").trimEnd().replaceAll("\n", newline(parser));
    const aliasText = alias.getText(types);
    const optionalFactory = 'KPrag extends "jsx" | "jsxfrag" | "jsximportsource" | "jsxruntime" ? { factory?: string; }' + newline(types) + "    : ";
    const expectedAfterAlias = hash(aliasText) === pins.afterAlias;
    const readerTexts = readers.map(reader => reader.getText(checker));
    if (builders === replacement) {
        assert(expectedAfterAlias, "unreviewed adapted argument type");
        assert.deepEqual(readerTexts, jsxReaders.map(checkedReader), "unreviewed adapted JSX readers");
        return { files: 0 };
    }
    assert.equal(hash(builders), pins.builders, "unreviewed pragma builders");
    assert.equal(hash(aliasText), pins.alias, "unreviewed pragma argument type");
    assert.deepEqual(readerTexts, jsxReaders, "unreviewed JSX readers");
    const updatedAlias = aliasText.replace("= ConcretePragmaSpecs", "= " + optionalFactory + "ConcretePragmaSpecs")
        .replace(": never;", ": {};");
    assert.equal(hash(updatedAlias), pins.afterAlias, "unexpected argument type output");

    function replace(source, start, end, text) {
        return source.slice(0, start) + text + source.slice(end);
    }
    const output = [
        replace(input[0], first.getStart(parser), last.end, replacement),
        replace(input[1], alias.getStart(types), alias.end, updatedAlias),
        readers.reduceRight((text, node) => replace(text, node.getStart(checker), node.end,
            checkedReader(node.getText(checker))), input[2]),
    ];
    files.forEach((file, i) => {
        parse(file, output[i]);
        assert.equal(fs.readFileSync(file, "utf8"), input[i], "input changed before write");
    });
    files.forEach((file, i) => fs.writeFileSync(file, output[i]));
    return { files: 3 };
}

module.exports = { adapt };
if (require.main === module) {
    assert.equal(process.argv.length, 3, "usage: node adapt.cjs TREE");
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
