"use strict";

const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const ts = require("typescript");

const [, , tree, before, after] = process.argv;
assert(tree && before && after, "usage: node check-api-baselines.cjs TREE BEFORE_EMIT AFTER_EMIT");
assert.equal(ts.version, "6.0.3");

const baseline = "tests/baselines/reference/api/typescript.d.ts";
const reference = fs.readFileSync(path.join(tree, baseline), "utf8");
const snapshot = "refs/stage3/99-z-optimizer-pragma-payloads-before";
const previous = execFileSync("git", ["-C", tree, "show", snapshot + ":" + baseline], {
    encoding: "utf8", maxBuffer: 2 * 1024 * 1024,
});
assert(reference === previous, "public baseline differs from the pre-adapter snapshot");
assert.doesNotMatch(reference, /\b(?:PragmaArgumentType|PragmaPseudoMap(?:Entry)?|ConcretePragmaSpecs)\b/);

function declarations(directory, prefix = "") {
    return fs.readdirSync(path.join(directory, prefix), { withFileTypes: true }).flatMap(entry => {
        const name = path.join(prefix, entry.name);
        if (entry.isDirectory()) return declarations(directory, name);
        return name.endsWith(".d.ts") ? [name] : [];
    }).sort();
}

function withoutInternalPragmaAlias(text) {
    const source = ts.createSourceFile("types.d.ts", text, ts.ScriptTarget.Latest, true);
    const aliases = source.statements.filter(node => ts.isTypeAliasDeclaration(node) && node.name.text === "PragmaArgumentType");
    assert.equal(aliases.length, 1, "one internal pragma alias");
    const [alias] = aliases;
    return [text.slice(0, alias.getStart(source)) + text.slice(alias.end), alias.getText(source)];
}

const files = declarations(before);
assert.deepEqual(declarations(after), files);
let changed = 0;
for (const file of files) {
    const existing = fs.readFileSync(path.join(before, file), "utf8");
    const adapted = fs.readFileSync(path.join(after, file), "utf8");
    if (file === path.join("compiler", "types.d.ts")) {
        const [oldRest, oldAlias] = withoutInternalPragmaAlias(existing);
        const [newRest, newAlias] = withoutInternalPragmaAlias(adapted);
        assert.equal(newRest, oldRest, file);
        assert.notEqual(newAlias, oldAlias, "the internal alias change must reach declaration emit");
        changed++;
    } else {
        assert.equal(adapted, existing, file);
    }
}
assert.equal(changed, 1);
console.log(`Public baseline unchanged; ${files.length} emitted declaration files compared; only PragmaArgumentType changed`);
