'use strict';

// Scratch stub for #6xwsjdh's probe, never submitted: declares the two evolving
// empty arrays in runWithoutResolvedSignatureCaching with their element types,
// so the census shows what stops next in createTypeChecker.

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const edits = [
    ['const cachedResolvedSignatures = [];', 'const cachedResolvedSignatures: (readonly [NodeLinksShape, Signature | undefined])[] = [];'],
    ['const cachedTypes = [];', 'const cachedTypes: (readonly [SymbolLinksShape, Type | undefined])[] = [];'],
];

function adapt(tree) {
    const file = path.join(tree, 'src/compiler/checker.ts');
    let text = fs.readFileSync(file, 'utf8');
    for (const [before, after] of edits) {
        assert.equal(text.split(before).length, 2, `expected one ${before}`);
        text = text.replace(before, after);
    }
    fs.writeFileSync(file, text);
    return { files: 1, edits: edits.length };
}

module.exports = { adapt };
if (require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
