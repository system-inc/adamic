'use strict';
const fs = require('node:fs'),
    path = require('node:path'),
    assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const { nodeFor } = require('../../../../internal/host_configuration/configuration.cjs');
const results = process.argv[2];
assert(results, 'usage: node verify-14.cjs <new-results>');
fs.mkdirSync(results, { recursive: false });
const repo = path.resolve(__dirname, '../../../../..');
const filename = '14_getCurrentDirectory.ts';
const file = path.join(__dirname, filename);
const rows = JSON.parse(fs.readFileSync(path.join(__dirname, 'status.json'), 'utf8'));
const index = rows.findIndex((r) => r.file === filename);
const nodeBinary = nodeFor(rows[index], index + 1);
const golden = rows[index].node;
function run(target, name) {
    const p = spawnSync(
        nodeBinary,
        ['--disable-warning=ExperimentalWarning', path.join(repo, 'go/tests/oracle/node/node.mjs'), target],
        { cwd: repo },
    );
    assert.ifError(p.error);
    fs.writeFileSync(path.join(results, name + '.stdout'), p.stdout);
    fs.writeFileSync(path.join(results, name + '.stderr'), p.stderr);
    return { stdout: p.stdout.toString(), stderr: p.stderr.toString(), exit: p.status };
}
const after = nodeBinary ? run(file, 'after') : { nodeReferenceSkipped: true };
if(nodeBinary) assert.deepEqual(after, golden);
const source = fs.readFileSync(file, 'utf8');
assert.ok(source.includes('callback: (() => T) | undefined'));
assert.ok(source.includes('// Adaptations: 48-memoize (A applied)'));
assert.equal(source.split('callback = undefined;').length, 2);
assert.ok(!source.includes('callback = undefined!;'));
const mutantFile = path.join(results, 'uncached.ts');
fs.writeFileSync(mutantFile, source.replace('callback = undefined;', '// mutant retains the pending callback'));
const mutant = nodeBinary ? run(mutantFile, 'uncached-mutant') : { nodeReferenceSkipped: true };
if(nodeBinary) {
    assert.equal(mutant.stdout, 'true\nfalse\n');
    assert.equal(mutant.exit, 0);
    assert.equal(mutant.stderr, '');
    assert.throws(() => assert.deepEqual(mutant, golden), { code: 'ERR_ASSERTION' });
}
const report = {
    file: filename,
    node: process.version,
    after,
    goldenUnchanged: Boolean(nodeBinary),
    adaptation: '48-memoize',
    applied: true,
    mutant: {
        change: 'omit callback clearing, so cwd is recomputed after chdir',
        observation: mutant,
        caught: Boolean(nodeBinary),
        catcher: 'exact Node stdout comparison',
    },
    native: 'Not rerun for this extraction; standalone unchanged A and B still refuse at their callable conditions on the updated area and scratch capture compilers. Adaptation 48 A is applied independently of native support; status.json is historical.',
};
fs.writeFileSync(path.join(results, 'proof.json'), JSON.stringify(report, null, 2) + '\n');
console.log(JSON.stringify(report));
