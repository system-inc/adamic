"use strict";

const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const stock = require("typescript");
const { adapt } = require("./adapt.cjs");

const [, , tree, parserJS] = process.argv;
assert(tree && parserJS, "usage: node test.cjs ADAPTED_TREE EMITTED_PARSER_JS");
assert.equal(stock.version, "6.0.3");
const adapted = require(path.resolve(parserJS));
const files = ["parser.ts", "types.ts", "checker.ts"].map(name => "src/compiler/" + name);
const ref = "refs/stage3/99-z-optimizer-pragma-payloads";
const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "pragma-payload-test-"));
const snapshot = side => files.map(file => execFileSync("git", ["-C", tree, "show", ref + "-" + side + ":" + file], { encoding: "utf8", maxBuffer: 8 * 1024 * 1024 }));
const before = snapshot("before");
const after = snapshot("after");
const read = () => files.map(file => fs.readFileSync(path.join(scratch, file), "utf8"));
function write(texts) {
    files.forEach((file, i) => fs.writeFileSync(path.join(scratch, file), texts[i]));
}

try {
    fs.mkdirSync(path.join(scratch, "src/compiler"), { recursive: true });
    write(before);
    assert.deepEqual(adapt(scratch), { files: 3 });
    assert.deepEqual(read(), after);
    assert.deepEqual(adapt(scratch), { files: 0 });
    assert.deepEqual(read(), after);
    for (const [file, oldText, newText, diagnosed] of [
        [0, "const tripleSlash =", "const tripleSlash  =", /unreviewed pragma builders/],
        [0, "if (!isCommentPragmaName(name))", "if (isCommentPragmaName(name))", /unreviewed pragma builders/],
        [0, "Object.prototype.hasOwnProperty.call(commentPragmas, name)", "name in commentPragmas", /unreviewed pragma table/],
        [1, '"ts-nocheck": {', '"unknown-pragma": {', /pragma name set drift/],
        [1, '{ name: "preserve", optional: true }', '{ name: "preserve" }', /unreviewed pragma table/],
        [2, "jsxFragPragma.arguments.factory,", "jsxFragPragma.arguments.factory!,", /unreviewed JSX readers/],
    ]) {
        const drift = [...before];
        assert(drift[file].includes(oldText), oldText);
        drift[file] = drift[file].replace(oldText, newText);
        write(drift);
        assert.throws(() => adapt(scratch), diagnosed);
        assert.deepEqual(read(), drift, "rejected input changed");
    }
} finally {
    fs.rmSync(scratch, { recursive: true, force: true });
}

const kinds = [
    ["reference", '/// <reference preserve="true" path="p" lib="l" types="t" resolution-mode="import" no-default-lib="false" />'],
    ["amd-dependency", '/// <amd-dependency name="dep" path="m" />'],
    ["amd-module", '/// <amd-module name="mod" />'],
    ["ts-check", "// @ts-check"],
    ["ts-nocheck", "// @ts-nocheck"],
    ["jsx", "/* @jsx h ignored */"],
    ["jsxfrag", "/* @jsxfrag Fragment */"],
    ["jsximportsource", "/* @jsximportsource pkg */"],
    ["jsxruntime", "/* @jsxruntime automatic */"],
];
const sources = [
    ...kinds.flatMap(([name, comment]) => [[name, comment, [name]], [name + " duplicate", comment + "\n" + comment, [name], 2, name === "amd-module" ? 2458 : undefined]]),
    ["unterminated jsx", "/* @jsx", ["jsx"], 1, 1010],
    ["unterminated jsxfrag", "/* @jsxfrag", ["jsxfrag"], 1, 1010],
    ["unterminated jsximportsource", "/* @jsximportsource", ["jsximportsource"], 1, 1010],
    ["unterminated jsxruntime", "/* @jsxruntime", ["jsxruntime"], 1, 1010],
    ["closed multiline", "/* @jsx\n*/", ["jsx"]],
    ["whitespace capture", "/* @jsx \n", [], 1, 1010],
    ["lib only", '/// <reference lib="es2020" />', ["reference"]],
    ["omitted AMD name", '/// <amd-dependency path="dep" />', ["amd-dependency"]],
    ["empty double-quoted values", '/// <reference path="" />\n/// <amd-module name="" />', ["reference", "amd-module"]],
    ["missing required", '/// <amd-dependency name="x" />', []],
    ["kind and case", '// @jsx ignored\n/* @ts-nocheck ignored */\n/// <AmD-MoDuLe name="ok" />', ["amd-module"]],
    ["encounter order", kinds.map(([, comment]) => comment).join("\n"), kinds.map(([name]) => name)],
];
function readPragmas(api, text) {
    const file = api.createSourceFile("fixture.tsx", text, stock.ScriptTarget.Latest, false, stock.ScriptKind.TSX);
    const entries = [...file.pragmas];
    return {
        names: entries.map(([name]) => name),
        counts: entries.map(([, entries]) => Array.isArray(entries) ? entries.length : 1),
        diagnostics: file.parseDiagnostics.map(diagnostic => diagnostic.code),
        json: JSON.stringify(entries),
        keys: JSON.stringify(entries.map(([, entries]) => (Array.isArray(entries) ? entries : [entries])
            .map(entry => Object.keys(entry.arguments)))),
    };
}
for (const [label, text, names, count = 1, diagnostic] of sources) {
    const expected = readPragmas(stock, text);
    assert.deepEqual(expected.diagnostics, diagnostic ? [diagnostic] : [], label);
    assert.deepEqual(expected.names, names, label);
    assert.deepEqual(expected.counts, names.map(() => count), label);
    assert.deepEqual(readPragmas(adapted, text), expected, label);
}
console.log("Clean apply, replay, six drift refusals, and " + sources.length + " stock pragma comparisons passed");
