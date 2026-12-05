'use strict';
const fs = require('node:fs'),
    path = require('node:path'),
    assert = require('node:assert/strict'),
    crypto = require('node:crypto'),
    ts = require('typescript'),
    pin = require('./pin.json');
const hash = (s) => crypto.createHash('sha256').update(s).digest('hex');
function inspect(text) {
    const sf = ts.createSourceFile('core.ts', text, ts.ScriptTarget.Latest, true);
    assert.equal(sf.parseDiagnostics.length, 0, 'core.ts parse error');
    const functions = (name) => sf.statements.filter((n) => ts.isFunctionDeclaration(n) && n.name?.text === name),
        remove = functions('multiMapRemove');
    if(!remove.length) {
        const helperNodes = ['multiMapAddValue', 'multiMapRemoveValue'].map((n) => {
            const found = functions(n);
            assert.equal(found.length, 1, 'final helper inventory');
            return found[0];
        });
        assert.equal(
            helperNodes.map((n) => text.slice(n.getFullStart(), n.end).trim()).join('\n\n'),
            pin.helpers,
            'final helper drift',
        );
        const aliases = sf.statements.filter((n) => ts.isTypeAliasDeclaration(n) && n.name.text === 'MultiMap');
        assert.equal(aliases.length, 1, 'missing final MultiMap alias');
        assert.equal(aliases[0].getText(sf), 'export type MultiMap<K, V> = Map<K, V[]>;', 'final alias drift');
        assert.equal(functions('multiMapAdd').length, 0, 'half-adapted legacy helpers');
        return { adapted: true, edits: [] };
    }
    assert.equal(remove.length, 1, 'multiMapRemove inventory');
    const queues = functions('createQueue');
    assert.equal(queues.length, 1, 'createQueue insertion boundary');
    const start = remove[0].getStart(sf),
        end = queues[0].getStart(sf),
        spelling = text.slice(start, end),
        adapted = spelling === pin.after;
    assert(spelling === pin.before || adapted, 'multiMapRemove insertion point drift or half-adapted helpers');
    assert.equal(hash(spelling), adapted ? pin.afterSha256 : pin.beforeSha256, 'insertion digest');
    return { adapted, edits: adapted ? [] : [{ start, end, after: pin.after }] };
}
function adapt(tree) {
    assert.equal(ts.version, '6.0.3');
    const name = path.join(tree, 'src/compiler/core.ts'),
        raw = fs.readFileSync(name, 'utf8'),
        text = raw.replace(/\r\n/g, '\n'),
        state = inspect(text);
    if(state.adapted) return { files: 0, edits: 0, javascriptChanging: true };
    const e = state.edits[0];
    let after = text.slice(0, e.start) + e.after + text.slice(e.end);
    assert(inspect(after).adapted, 'invalid planned insertion');
    if(raw.includes('\r\n')) after = after.replace(/\n/g, '\r\n');
    assert.equal(fs.readFileSync(name, 'utf8'), raw, 'source changed while planning');
    fs.writeFileSync(name, after);
    return { files: 1, edits: 1, javascriptChanging: true };
}
module.exports = { adapt, inspect, pin };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2])), null, 2));
}
