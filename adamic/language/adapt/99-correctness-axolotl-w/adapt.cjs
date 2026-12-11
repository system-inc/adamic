'use strict';
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const assert = require('node:assert/strict');
const ts = require('typescript');
const owners = [
    {
        file: 'core.ts',
        owner: 'sortAndDeduplicate',
        beforeDeclarations: 3,
        afterDeclarations: 3,
        before: 'export function sortAndDeduplicate(array: readonly string[]): SortedReadonlyArray<string>;\n/** @internal */\nexport function sortAndDeduplicate<T>(array: readonly T[], comparer: Comparer<T>, equalityComparer?: EqualityComparer<T>): SortedReadonlyArray<T>;\n/** @internal */\nexport function sortAndDeduplicate<T>(array: readonly T[], comparer?: Comparer<T>, equalityComparer?: EqualityComparer<T>): SortedReadonlyArray<T> {\n    return deduplicateSorted(toSorted(array, comparer), equalityComparer ?? comparer ?? compareStringsCaseSensitive as any as Comparer<T>);\n}',
        after: 'export function sortAndDeduplicate(array: readonly string[]): SortedReadonlyArray<string>;\n/** @internal */\nexport function sortAndDeduplicate<T>(array: readonly T[], comparer: Comparer<T>, equalityComparer?: EqualityComparer<T>): SortedReadonlyArray<T>;\n/** @internal */\nexport function sortAndDeduplicate<T>(array: readonly T[], comparer?: Comparer<T>, equalityComparer?: EqualityComparer<T>): SortedReadonlyArray<T> {\n    return deduplicateSorted(toSorted(array, comparer), equalityComparer ?? comparer ?? compareStringsCaseSensitive as unknown as Comparer<T>);\n}',
        ownerBeforeSha256: '45373eaefc021a1998d753029fce730dde218176d2badf4bfdde3875b4540621',
        ownerAfterSha256: '00c8022b4b896a0c72d66e88a52af362c32e5e3d655ed8b61801f22ca41865fa',
        siteEdits: 1,
    },
];
const digest = (text) => crypto.createHash('sha256').update(text).digest('hex');
function parse(file, text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${file}: parse error`);
    return source;
}
function locate(file, text) {
    const source = parse(file, text),
        states = [],
        edits = [];
    for(const pin of owners.filter((owner) => owner.file === file)) {
        const found = source.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === pin.owner,
        );
        assert(
            [pin.beforeDeclarations, pin.afterDeclarations].includes(found.length),
            `${pin.owner}: owner count drift`,
        );
        let total = 0;
        function visit(node) {
            if(ts.isFunctionDeclaration(node) && node.name?.text === pin.owner) total++;
            ts.forEachChild(node, visit);
        }
        visit(source);
        assert.equal(total, found.length, pin.owner + ': nested owner');
        const start = found[0].getStart(source),
            end = found.at(-1).end;
        const spelling = text.slice(start, end),
            hash = digest(spelling);
        assert(
            [pin.ownerBeforeSha256, pin.ownerAfterSha256].includes(hash),
            `${pin.owner}: changed or half-adapted owner`,
        );
        const adapted = hash === pin.ownerAfterSha256;
        assert.equal(spelling, adapted ? pin.after : pin.before, `${pin.owner}: exact text drift`);
        states.push(adapted);
        if(!adapted) edits.push({ start, end, after: pin.after });
    }
    assert(states.length && states.every((state) => state === states[0]), `${file}: half-adapted file`);
    return { adapted: states[0], edits };
}
function transpile(text, removeComments = false) {
    return ts.transpileModule(text, {
        compilerOptions: { target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.ESNext, removeComments },
    }).outputText;
}
function adapt(tree) {
    assert.equal(ts.version, '6.0.3');
    const plans = [...new Set(owners.map((owner) => owner.file))].map((file) => {
        const name = path.join(tree, 'src/compiler', file),
            raw = fs.readFileSync(name, 'utf8');
        const text = raw.replace(/\r\n/g, '\n'),
            state = locate(file, text);
        let after = text;
        for(const edit of state.edits.sort((a, b) => b.start - a.start))
            after = after.slice(0, edit.start) + edit.after + after.slice(edit.end);
        assert(locate(file, after).adapted, `${file}: invalid planned result`);
        if(file === 'core.ts')
            for(const removeComments of [false, true])
                assert.equal(
                    transpile(after, removeComments),
                    transpile(text, removeComments),
                    'core.ts JavaScript changed',
                );
        if(raw.includes('\r\n')) after = after.replace(/\n/g, '\r\n');
        return { name, raw, after, ...state };
    });
    assert(
        plans.every((plan) => plan.adapted === plans[0].adapted),
        'half-adapted tree',
    );
    for(const plan of plans)
        assert.equal(fs.readFileSync(plan.name, 'utf8'), plan.raw, 'source changed while planning');
    if(!plans[0].adapted) for(const plan of plans) fs.writeFileSync(plan.name, plan.after);
    return {
        files: plans[0].adapted ? 0 : plans.length,
        edits: plans.reduce((sum, plan) => sum + plan.edits.length, 0),
        javascriptChanging: false,
    };
}
module.exports = { adapt, owners, parse, transpile, digest };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2])), null, 2));
}
