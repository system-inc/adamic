const assert = require('assert/strict'),
    fs = require('fs');
const s = '/workspace/scratch/core-finish';
const product = require(s + '/measure/built/local/typescript.js');
const rows = [];
const castBefore = globalThis.__castFailureSnapshot();
assert.throws(
    () =>
        product.cast({}, function rejectCast() {
            return false;
        }),
    Error,
);
assert.equal(globalThis.__castFailureSnapshot(), castBefore + 1);
for(const [kind, value] of [
    ['named', function namedControl() {}],
    ['arrow', () => {}],
    ['bound', function boundOriginal() {}.bind(null)],
    ['nonfunction', null],
]) {
    const before = globalThis.__gfnPairSnapshot().length;
    const result = product.Debug.getFunctionName(value);
    const after = globalThis.__gfnPairSnapshot();
    assert.equal(after.length, before + 1);
    assert(after.at(-1).equal);
    rows.push({ kind, result, record: after.at(-1) });
}
const fallback = function fallbackName() {};
delete fallback.name;
product.Debug.getFunctionName(fallback);
assert(globalThis.__gfnPairSnapshot().at(-1).equal);
// An unchanged proxy must resolve the same private observed helper.
const proxy = require(s + '/measure/built/local/tsserverlibrary.js');
assert.equal(proxy.Debug.getFunctionName, product.Debug.getFunctionName);
const before = globalThis.__gfnPairSnapshot().length;
proxy.Debug.getFunctionName(function proxyControl() {});
assert.equal(globalThis.__gfnPairSnapshot().length, before + 1);
fs.writeFileSync(
    s + '/raw/pair-positive-control.json',
    JSON.stringify(
        {
            passed: true,
            sourceAndCandidateAgree: true,
            proxyReachesObservedHelper: true,
            castFailureCounterControl: 1,
            edgeControls: rows,
            deletedNameFallback: globalThis.__gfnPairSnapshot().find((r) => r.original === 'fallbackName'),
        },
        null,
        2,
    ) + '\n',
);
console.log('pair counter and proxy control fire; named, bound, arrow, nonfunction and deleted-name cases agree');
